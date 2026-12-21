package router

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"litenvr/internal/config"
	"litenvr/internal/services"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// fakeOIDC is a minimal OpenID provider: discovery, keys (RS256) and the exchange of a code for an ID token.
type fakeOIDC struct {
	srv       *httptest.Server
	Key       *rsa.PrivateKey
	email     string
	verified  bool
	nonce     string // nonce that goes into the ID token (the test copies the one from the redirect)
	challenge string // code_challenge received at sign-in
}

func newFakeOIDC(t *testing.T) *fakeOIDC {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeOIDC{Key: key, email: "alice@example.com", verified: true}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/auth", "token_endpoint": f.srv.URL + "/token",
			"jwks_uri": f.srv.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		e := big.NewInt(int64(key.E)).Bytes()
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(e),
		}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		clientID, _, hasBasic := r.BasicAuth() // the OAuth client sends the credentials by Basic or in the body
		if !hasBasic {
			clientID = r.Form.Get("client_id")
		}
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if r.Form.Get("code_verifier") == "" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": f.idToken(clientID)})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOIDC) idToken(aud string) string {
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	head := enc(map[string]string{"alg": "RS256", "kid": "k1", "typ": "JWT"})
	body := enc(map[string]any{
		"iss": f.srv.URL, "aud": aud, "sub": "123", "email": f.email, "email_verified": f.verified,
		"nonce": f.nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	})
	sum := sha256.Sum256([]byte(head + "." + body))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, f.Key, crypto.SHA256, sum[:])
	return head + "." + body + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func googleServer(t *testing.T, f *fakeOIDC) (http.Handler, *config.Config) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{Auth: &config.AuthConfig{User: "admin", Password: "secret", SessionKey: string(testKey), Google: &config.GoogleConfig{
		ClientID: "client-id", ClientSecret: "client-secret", Issuer: f.srv.URL,
		RedirectURL: "https://nvr.test/login/oauth2/code/google", AllowedEmails: []string{"alice@example.com"},
	}}}
	return newServer(cfg, nil, nil, tokenStore(t)), cfg
}

type loginResult struct {
	state, nonce string
	cookie       *http.Cookie
	location     *url.URL
}

func startLogin(t *testing.T, h http.Handler, f *fakeOIDC) loginResult {
	t.Helper()
	rec := do(h, http.MethodGet, "/auth/google/login", nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("login got %d: %s", rec.Code, rec.Body.String())
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	var oauthCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == services.OauthCookieName {
			oauthCookie = c
		}
	}
	q := loc.Query()
	f.challenge, f.nonce = q.Get("code_challenge"), q.Get("nonce")
	return loginResult{state: q.Get("state"), nonce: q.Get("nonce"), cookie: oauthCookie, location: loc}
}

func callback(h http.Handler, state string, cookie *http.Cookie) *httptest.ResponseRecorder {
	return do(h, http.MethodGet, "/login/oauth2/code/google?code=abc&state="+url.QueryEscape(state), func(r *http.Request) {
		if cookie != nil {
			r.AddCookie(cookie)
		}
	})
}

func TestGoogleLoginRedirects(t *testing.T) {
	f := newFakeOIDC(t)
	h, _ := googleServer(t, f)
	l := startLogin(t, h, f)
	q := l.location.Query()
	if !strings.HasPrefix(l.location.String(), f.srv.URL+"/auth") || q.Get("client_id") != "client-id" ||
		q.Get("redirect_uri") != "https://nvr.test/login/oauth2/code/google" || q.Get("code_challenge_method") != "S256" ||
		q.Get("code_challenge") == "" || l.state == "" || l.nonce == "" || !strings.Contains(q.Get("scope"), "openid") ||
		!strings.Contains(q.Get("scope"), "email") {
		t.Fatalf("unexpected authorization URL: %s", l.location)
	}
	if l.cookie == nil || !l.cookie.HttpOnly || l.cookie.MaxAge <= 0 || l.cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("bad oauth cookie: %+v", l.cookie)
	}
}

func TestGoogleCallbackSuccess(t *testing.T) {
	f := newFakeOIDC(t)
	h, _ := googleServer(t, f)
	l := startLogin(t, h, f)

	rec := callback(h, l.state, l.cookie)
	c := cookieFrom(rec)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" || c == nil {
		t.Fatalf("callback: %d loc=%q cookie=%v body=%s", rec.Code, rec.Header().Get("Location"), c, rec.Body.String())
	}
	var me map[string]string
	meRec := do(h, http.MethodGet, "/api/auth/me", withCookie(c.Value))
	json.Unmarshal(meRec.Body.Bytes(), &me)
	if meRec.Code != http.StatusOK || me["method"] != "google" || me["email"] != "alice@example.com" {
		t.Fatalf("me: %d %v", meRec.Code, me)
	}
}

func TestGoogleCallbackEmailCaseInsensitive(t *testing.T) {
	f := newFakeOIDC(t)
	f.email = "Alice@Example.COM"
	h, _ := googleServer(t, f)
	l := startLogin(t, h, f)
	if rec := callback(h, l.state, l.cookie); rec.Code != http.StatusFound || cookieFrom(rec) == nil {
		t.Fatalf("mixed-case email refused: %d", rec.Code)
	}
}

func TestGoogleCallbackRejectsUnlistedEmail(t *testing.T) {
	f := newFakeOIDC(t)
	f.email = "mallory@example.com"
	h, _ := googleServer(t, f)
	l := startLogin(t, h, f)
	if rec := callback(h, l.state, l.cookie); rec.Code != http.StatusForbidden || cookieFrom(rec) != nil {
		t.Fatalf("unlisted email: %d cookie=%v", rec.Code, cookieFrom(rec))
	}
}

func TestGoogleCallbackRejectsUnverifiedEmail(t *testing.T) {
	f := newFakeOIDC(t)
	f.verified = false
	h, _ := googleServer(t, f)
	l := startLogin(t, h, f)
	if rec := callback(h, l.state, l.cookie); rec.Code != http.StatusForbidden || cookieFrom(rec) != nil {
		t.Fatalf("unverified email: %d cookie=%v", rec.Code, cookieFrom(rec))
	}
}

func TestGoogleCallbackRejectsBadState(t *testing.T) {
	f := newFakeOIDC(t)
	h, _ := googleServer(t, f)
	l := startLogin(t, h, f)
	if rec := callback(h, "forged-state", l.cookie); rec.Code != http.StatusBadRequest || cookieFrom(rec) != nil {
		t.Fatalf("bad state: %d", rec.Code)
	}
	if rec := callback(h, l.state, nil); rec.Code != http.StatusBadRequest || cookieFrom(rec) != nil {
		t.Fatalf("missing oauth cookie: %d", rec.Code)
	}
}

func TestGoogleCallbackRejectsWrongNonce(t *testing.T) {
	f := newFakeOIDC(t)
	h, _ := googleServer(t, f)
	l := startLogin(t, h, f)
	f.nonce = "some-other-nonce"
	if rec := callback(h, l.state, l.cookie); rec.Code != http.StatusForbidden || cookieFrom(rec) != nil {
		t.Fatalf("wrong nonce: %d", rec.Code)
	}
}

func TestGoogleLoginProviderDown(t *testing.T) {
	f := newFakeOIDC(t)
	h, _ := googleServer(t, f)
	f.srv.Close()

	if rec := do(h, http.MethodGet, "/auth/google/login", nil); rec.Code != http.StatusBadGateway {
		t.Fatalf("provider down: login got %d, want 502", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/api/info", basicAdmin); rec.Code != http.StatusOK {
		t.Fatalf("basic auth broken while google is down: %d", rec.Code)
	}
	if rec := doJSON(h, http.MethodPost, "/auth/admin", `{"user":"admin","password":"secret"}`, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("admin login broken while google is down: %d", rec.Code)
	}
}

func TestGoogleRoutesAbsentWhenNotConfigured(t *testing.T) {
	h, _, _ := testServer(t, false)
	if rec := do(h, http.MethodGet, "/auth/google/login", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("login route without google config got %d", rec.Code)
	}
}
