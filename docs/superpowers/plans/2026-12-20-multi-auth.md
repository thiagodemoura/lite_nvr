# Multi-method Authentication Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Keep the admin user/password login and add Personal Access Tokens (for the Home Assistant integration) and Google sign-in (for people), all with full access.

**Architecture:** One authenticator in the Go backend accepts a Bearer token, a signed session cookie, or HTTP Basic, in that order. Google sign-in is an OIDC code flow that ends in the same session cookie. Tokens are stored hashed in SQLite and managed from the UI. The Helm chart and the Home Assistant integration gain the matching options.

**Tech Stack:** Go 1.24 + gin, SQLite, `golang.org/x/oauth2`, `github.com/coreos/go-oidc/v3`, React/TypeScript (Vite), Home Assistant custom component (Python), Helm.

**Spec:** `docs/superpowers/specs/2026-12-20-multi-auth-design.md`

## Global Constraints

- Admin Basic login behaves exactly as today and must work with no internet and with Google misconfigured; Google discovery is lazy (never at startup).
- `/healthz` stays open. With no `auth.google` configured, behavior is today's (`WWW-Authenticate: Basic`) plus Bearer tokens.
- Token format `lnvr_` + 32 random bytes base64url; only SHA-256 (hex) stored; shown once; a token cannot create or delete tokens.
- Session cookie `litenvr_session`: HMAC-SHA256, 7-day expiry, `HttpOnly`, `SameSite=Lax`, `Secure` when the request is HTTPS (`X-Forwarded-Proto: https` or TLS).
- Google: allowlist of emails is mandatory (case-insensitive), `email_verified` required, PKCE + state + nonce.
- `last_used_at` is updated at most once per minute per token (SQLite is single-writer).
- Config secrets use `${VAR}` expansion like `auth.password` does. User-facing text is Portuguese in code with an English entry in `frontend/src/i18n.tsx`.
- HTTPS comes from a TLS secret on the ingress (Traefik `router.tls` annotation); no new cluster components.
- Google client id **and** secret live in the Kubernetes Secret (`GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`), never in the ConfigMap; the email allowlist lives in the ConfigMap (`google.allowed_emails`). Deploy values come from the git-ignored root `.env` (`PUBLIC_URL`, `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_ALLOW_LIST`); the redirect URL is `${PUBLIC_URL}/login/oauth2/code/google`.

## Review Focus

- Google configured but unreachable (no internet): callback shows a clear error, admin login and tokens still work, startup is not delayed. (Task 5)
- Email edge cases: `Alice@Example.com` vs allowlist `alice@example.com` is allowed; `email_verified=false` and an email not on the list are refused. (Task 5)
- Expired, deleted or tampered credentials: expired/deleted token, cookie with a bad signature, expired cookie, cookie signed with a different key all give 401. (Tasks 1-3)
- Auth disabled (`cfg.Auth == nil`): everything stays open and token endpoints answer 409 instead of creating unusable tokens. (Task 4)
- Existing Home Assistant entries (username/password, or both empty for an open server) keep working after the integration update. (Task 7)

## File Structure

- `backend/main.go` (modify): `AuthConfig` gains `SessionKey`, `Google *GoogleConfig`; validation in `loadConfig`.
- `backend/auth_session.go` (create): sign/verify of cookie values.
- `backend/tokens.go` (create): token generation/hashing and `Store` token methods.
- `backend/auth.go` (create): `authenticator`, `principal`, middleware helper, `/auth/methods`, `/api/auth/me`, `/auth/admin`, `/auth/logout`, `/api/tokens*` handlers.
- `backend/auth_google.go` (create): OIDC login and callback.
- `backend/store.go` (modify): `tokens` table, `user_version = 2`.
- `backend/web.go` (modify): middleware uses the authenticator; routes registered.
- `backend/openapi.yaml` (modify): document tokens, bearer scheme, auth endpoints.
- `frontend/src/api.ts`, `App.tsx`, `i18n.tsx`, `styles.css` (modify); `components/LoginPage.tsx`, `components/Tokens.tsx` (create); `pages/Backup.tsx` (modify).
- `custom_components/litenvr/*` and `charts/litenvr/*` (modify), README and docs.

---

### Task 0: Local toolchain and baseline

**Files:** none.

- [ ] **Step 1:** Install a C compiler (no `gcc` on this machine; go-sqlite3 needs cgo): `winget install BrechtSanders.WinLibs.POSIX.UCRT`, open a new shell.
- [ ] **Step 2:** Run `gcc --version`. Expected: prints a version.
- [ ] **Step 3:** Run `cd backend && go test ./...`. Expected: PASS (baseline: `TestGinHandlerSetsPathValues`, `TestServerGinMiddleware`).
- [ ] **Step 4:** Add the dependencies: `cd backend && go get golang.org/x/oauth2 github.com/coreos/go-oidc/v3@latest && go mod tidy`. Expect `go.mod` to raise its `go` line (CI and Dockerfile already use 1.24). Commit `go.mod`/`go.sum`: `git commit -m "build: add oauth2 and go-oidc"`.

### Task 1: Config and session primitives

**Files:** Modify `backend/main.go` (`AuthConfig` ~line 43, `loadConfig` ~line 120); Create `backend/auth_session.go`; Test `backend/auth_session_test.go`, `backend/config_test.go`.

**Interfaces:**
- Produces:
  - `type GoogleConfig struct { ClientID string "client_id"; ClientSecret string "client_secret"; RedirectURL string "redirect_url"; AllowedEmails []string "allowed_emails"; Issuer string "issuer" }` (`Issuer` empty = `https://accounts.google.com`; exists for tests).
  - `AuthConfig` gains `SessionKey string "session_key"` and `Google *GoogleConfig "google"`.
  - `func signValue(key []byte, payload []byte) string` and `func verifyValue(key []byte, value string) ([]byte, bool)` (`base64url(payload) + "." + base64url(hmac)`; constant-time compare).
  - `type sessionClaims struct { Sub string; Method string; Exp int64 }`, `func newSession(key []byte, sub, method string, exp time.Time) string`, `func readSession(key []byte, value string, now time.Time) (sessionClaims, bool)`.

- [ ] **Step 1: Write failing tests** in `auth_session_test.go`: `TestSessionRoundTrip` (valid cookie returns the claims), `TestSessionRejectsTamperedPayload`, `TestSessionRejectsWrongKey`, `TestSessionRejectsExpired` (`now` after `Exp`), `TestVerifyValueRejectsMalformed` (empty string, no dot, bad base64). In `config_test.go`: `TestLoadConfigExpandsGoogleSecrets` (env `GOOGLE_CLIENT_SECRET`, `SESSION_KEY` expand), `TestLoadConfigRejectsIncompleteGoogle` (missing `client_id`, `redirect_url`, empty `allowed_emails`, or `session_key` shorter than 16 chars each return an error), `TestLoadConfigGeneratesSessionKeyWhenMissing` (no `google` and empty `session_key` gets a random 32-byte key).
- [ ] **Step 2:** Run `cd backend && go test -run 'Session|VerifyValue|LoadConfig' ./...`. Expected: FAIL (undefined symbols).
- [ ] **Step 3:** Implement the types and functions above. `loadConfig` expands `${VAR}` in `SessionKey`, `Google.ClientID`, `Google.ClientSecret`; when `Google != nil` validate the four fields above; when `SessionKey` is empty generate a random one (sessions then reset on restart; log one line saying so).
- [ ] **Step 4:** Run the same command. Expected: PASS.
- [ ] **Step 5:** Commit `feat(auth): config for google and session signing`.

### Task 2: Token storage

**Files:** Modify `backend/store.go` (schema ~line 33: add table, `PRAGMA user_version = 2`); Create `backend/tokens.go`; Test `backend/tokens_test.go`.

**Interfaces:**
- Produces:
  - `const tokenPrefix = "lnvr_"`, `func newToken() (string, error)`, `func hashToken(plain string) string` (hex SHA-256).
  - `type TokenRecord struct { ID int64; Name, Prefix, CreatedBy string; CreatedAt time.Time; ExpiresAt, LastUsedAt *time.Time }` with JSON tags `id,name,prefix,created_by,created_at,expires_at,last_used_at`.
  - `func (s *Store) CreateToken(name, createdBy string, expiresAt *time.Time) (plain string, rec TokenRecord, err error)`
  - `func (s *Store) ListTokens() ([]TokenRecord, error)`
  - `func (s *Store) DeleteToken(id int64) error` (returns `errNotFound` for an unknown id)
  - `func (s *Store) LookupToken(plain string, now time.Time) (TokenRecord, bool)` (false when unknown or expired; updates `last_used_at` only if it is NULL or older than one minute)
- Table: `tokens(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, prefix TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, created_by TEXT NOT NULL, created_at TEXT NOT NULL, expires_at TEXT, last_used_at TEXT)`, timestamps RFC3339 like the rest of the store.

- [ ] **Step 1: Write failing tests** (open a store on `t.TempDir()`): `TestTokenHasPrefixAndIsUnique`, `TestCreateTokenStoresOnlyHash` (query `tokens` directly: the plaintext appears in no column, `hash == hashToken(plain)`), `TestLookupToken` (valid, unknown, expired with `expiresAt` in the past, deleted), `TestLookupTokenThrottlesLastUsed` (two lookups 10 s apart leave `last_used_at` at the first value; a lookup 61 s later moves it), `TestListTokensNeverReturnsSecret`, `TestDeleteTokenUnknownID`.
- [ ] **Step 2:** `go test -run Token ./...` in `backend`. Expected: FAIL.
- [ ] **Step 3:** Implement. `Prefix` is the first 8 characters of the token (for display). Existing databases get the table through `CREATE TABLE IF NOT EXISTS` in the schema string.
- [ ] **Step 4:** Same command. Expected: PASS. Also run `go test ./...` to confirm existing store tests still pass.
- [ ] **Step 5:** Commit `feat(auth): personal access token storage`.

### Task 3: Authenticator and middleware

**Files:** Create `backend/auth.go`; Modify `backend/web.go` (middleware lines ~54-75, route table ~84+); Test `backend/web_test.go`.

**Interfaces:**
- Consumes: Task 1 (`readSession`, `AuthConfig`), Task 2 (`Store.LookupToken`).
- Produces:
  - `type principal struct { Method string; Email string }` (`Method`: `"admin"`, `"google"`, `"token"`).
  - `type authenticator struct{...}`, `func newAuthenticator(cfg *AuthConfig, store *Store) *authenticator`, `func (a *authenticator) Authenticate(r *http.Request) (p principal, viaCookie bool, ok bool)`. Order: `Authorization: Bearer` (token), then `litenvr_session` cookie, then Basic. A nil `store` skips token lookup.
  - `func (a *authenticator) setSessionCookie(w http.ResponseWriter, r *http.Request, sub, method string)` and `clearSessionCookie(w, r)`.
  - `GET /auth/methods` (open) returns `{"google": bool}`; `GET /api/auth/me` returns `{"method": string, "email": string}`.
- Middleware rules: `/healthz`, `/auth/*` and `/login/oauth2/*` are open; when `cfg.Auth.Google != nil` the SPA shell and assets (anything not under `/api`, `/media`, `/docs`, `/openapi.yaml`) are open; otherwise unauthenticated requests get 401 with `WWW-Authenticate: Basic` when Google is not configured and without it when Google is configured. POST/PUT keep the JSON Content-Type guard; DELETE also requires `Content-Type: application/json` **only** when authenticated by cookie (a body-less DELETE from a browser form cannot send it; Basic/Bearer clients are unchanged).

- [ ] **Step 1: Write failing tests** in `web_test.go` (extend the table in `TestServerGinMiddleware`, add new tests using a temp `Store`): `TestBearerTokenAuthenticates`, `TestExpiredTokenRejected`, `TestSessionCookieAuthenticates`, `TestTamperedCookieRejected`, `TestCookieFromOtherKeyRejected`, `TestBasicStillWorks`, `TestNoWWWAuthenticateWhenGoogleConfigured` (header absent) and `TestWWWAuthenticateWhenGoogleNotConfigured` (header `Basic realm="LiteNVR"`), `TestStaticShellOpenOnlyWithGoogle`, `TestCookieDeleteRequiresJSONContentType` (415 without, 204/200 with), `TestBasicDeleteUnchanged`, `TestAuthDisabledStaysOpen` (`cfg.Auth == nil`), `TestMeReportsMethod`, `TestMethodsEndpointIsOpen`.
- [ ] **Step 2:** `go test -run 'Bearer|Token|Cookie|Basic|Google|Static|Auth|Me|Methods|Middleware' ./...`. Expected: FAIL.
- [ ] **Step 3:** Implement. `newServer` builds the authenticator from `cfg.Auth` and `store`; replace the inline Basic check with `Authenticate`; keep `subtle.ConstantTimeCompare` for Basic. Cookie `Secure` flag when `r.TLS != nil` or `X-Forwarded-Proto == "https"`.
- [ ] **Step 4:** Run the same command, then `go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(auth): bearer, session and basic authentication`.

### Task 4: Admin login, logout, token API

**Files:** Modify `backend/auth.go`, `backend/web.go` (routes); Test `backend/auth_test.go`.

**Interfaces:**
- Consumes: Task 3 (`authenticator`, `principal`).
- Produces routes: `POST /auth/admin` (JSON `{"user","password"}`, constant-time compare, sets session cookie `method=admin`, 204; 401 on mismatch), `POST /auth/logout` (clears cookie, 204), `GET /api/tokens`, `POST /api/tokens` (JSON `{"name": string, "expires_in_days": number?}` returns 201 with `{"token": "<plain>", ...TokenRecord}`), `DELETE /api/tokens/:id` (204; 404 unknown). Token management requires a non-token principal (403 `"tokens não podem gerenciar tokens"` for `Method == "token"`); when `cfg.Auth == nil` all three return 409 `"autenticação desligada"`. `name` is required, 1-64 chars after trim; `expires_in_days` must be 1-3650 when present.

- [ ] **Step 1: Write failing tests:** `TestAdminLoginSetsCookie` (cookie then authenticates `/api/info`), `TestAdminLoginWrongPassword`, `TestLogoutClearsCookie`, `TestCreateListDeleteToken` (created token works as Bearer, listing never contains the plaintext, deleted token then fails with 401), `TestTokenCannotManageTokens` (403), `TestTokenNameValidation` (empty, 65 chars, `expires_in_days: 0`, `5000`), `TestTokensWhenAuthDisabled` (409), `TestDeleteUnknownToken` (404).
- [ ] **Step 2:** `go test -run 'Admin|Logout|Token' ./...`. Expected: FAIL.
- [ ] **Step 3:** Implement the handlers with the existing helpers `httpError`/`writeJSON`; `createdBy` is the principal's email, or `"admin"`.
- [ ] **Step 4:** Run the same command and `go test ./...`. Expected: PASS.
- [ ] **Step 5:** Update `backend/openapi.yaml` (bearer scheme, `/auth/*`, `/api/tokens`) and commit `feat(auth): admin session login and token API`.

### Task 5: Google OIDC

**Files:** Create `backend/auth_google.go`; Modify `backend/web.go` (routes); Test `backend/auth_google_test.go`.

**Interfaces:**
- Consumes: Task 1 (`GoogleConfig`, `signValue`), Task 3 (`setSessionCookie`).
- Produces: `GET /auth/google/login` and `GET /login/oauth2/code/google` (the callback; this is the redirect URI the owner's `.env` says is registered for the Google client, so no console change is needed); `type googleAuth struct{...}`, `func newGoogleAuth(cfg *GoogleConfig) *googleAuth`, `func (g *googleAuth) provider(ctx context.Context) (*oidc.Provider, error)` (created on first use, cached only on success, retried on every later call).
- Login: sets a signed `litenvr_oauth` cookie (`HttpOnly`, `SameSite=Lax`, 10-minute expiry) holding state, nonce and PKCE verifier, then redirects to Google (`openid email`). If discovery fails, answers 502 with a plain Portuguese message. Callback: verify state from the cookie, exchange the code with the verifier, verify the ID token (issuer, audience, nonce), require `email_verified` and `strings.EqualFold` match against `AllowedEmails`; on success set the session cookie (`method=google`, `sub=<email>`) and redirect to `/`; otherwise 403 with a short HTML page and log the rejected email. The redirect target is always `/` (never user-supplied).

- [ ] **Step 1: Write failing tests** against a fake OIDC provider built with `httptest.NewServer` (discovery document, JWKS, token endpoint returning an RS256 ID token signed with a test key; set `GoogleConfig.Issuer` to the server URL): `TestGoogleLoginRedirects` (location contains `code_challenge`, `state`, `nonce`, client id), `TestGoogleCallbackSuccess` (allowed email gets a cookie that authenticates `/api/info`), `TestGoogleCallbackEmailCaseInsensitive`, `TestGoogleCallbackRejectsUnlistedEmail`, `TestGoogleCallbackRejectsUnverifiedEmail`, `TestGoogleCallbackRejectsBadState`, `TestGoogleCallbackRejectsWrongNonce`, `TestGoogleLoginProviderDown` (closed server returns 502, and `/auth/admin` plus Basic still work).
- [ ] **Step 2:** `go test -run Google ./...`. Expected: FAIL.
- [ ] **Step 3:** Implement with `oauth2.Config` and `oidc.Provider`; PKCE via `oauth2.GenerateVerifier`, `oauth2.S256ChallengeOption`, `oauth2.VerifierOption`.
- [ ] **Step 4:** Run the same command and `go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(auth): sign in with Google`.

### Task 6: Frontend (login page, logout, tokens)

**Files:** Modify `frontend/src/api.ts`, `App.tsx`, `i18n.tsx`, `styles.css`, `pages/Backup.tsx`; Create `components/LoginPage.tsx`, `components/Tokens.tsx`.

**Interfaces:**
- Produces in `api.ts`: `AuthMe {method: 'admin'|'google'|'token'; email: string}`, `TokenInfo`, and `api.me()`, `api.methods()` (`GET auth/methods`), `api.adminLogin(user, password)` (`POST auth/admin`), `api.logout()` (`POST auth/logout`), `api.tokens()`, `api.createToken(name, expiresInDays?)` (returns `TokenInfo & {token: string}`), `api.deleteToken(id)`. `req` dispatches `window.dispatchEvent(new Event('litenvr:unauthorized'))` on 401, and sends `Content-Type: application/json` on every non-GET request (including body-less DELETE).
- `LoginPage({ google: boolean, onLoggedIn: () => void })`: "Entrar com Google" link to `auth/google/login` (hidden when `google` is false) and a collapsible admin form (user, password).
- `Tokens()`: lists tokens (name, prefix, created, last used, expiry), create form (name, optional days) showing the new token once with a copy button, revoke with confirm.
- `App`: on `litenvr:unauthorized` render `LoginPage`; header shows the signed-in email and a "Sair" button when `me.method !== 'token'` and the server used sessions.

- [ ] **Step 1:** Implement the above, adding Portuguese keys with English values in `i18n.tsx` for every new string (login, tokens, errors).
- [ ] **Step 2:** Run `cd frontend && npm run build`. Expected: type-check and build succeed.
- [ ] **Step 3:** Manual check with the backend (Task 0 toolchain) and a config with `auth` + `google`: log in as admin through the form, create a token, copy it, `curl -H "Authorization: Bearer <token>" localhost:8080/api/status` returns 200, revoke it and the same call returns 401.
- [ ] **Step 4:** Commit `feat(ui): login page and token management` (include the rebuilt `backend/web/dist`).

### Task 7: Home Assistant integration

**Files:** Modify `custom_components/litenvr/{const.py, config_flow.py, api.py, __init__.py, strings.json, manifest.json, README.md}`, `translations/pt-BR.json`.

**Interfaces:**
- `const.py`: `CONF_TOKEN: Final = "token"`.
- `LiteNVRApi.__init__(hass, base_url, username, password, token="")`: when `token` is set send `Authorization: Bearer <token>` on every request (including the MJPEG proxy and snapshot calls) and no Basic auth; otherwise unchanged.
- Config flow: first step shows a menu `token` / `password`; `token` step asks `base_url` + `token`, `password` step is today's form. Both validate against `/api/info`, 401 maps to `invalid_auth`. Entry data stores `token` or `username`/`password`; `__init__.py` passes `entry.data.get("token", "")`. Existing entries need no migration.

- [ ] **Step 1:** Implement; update both translation files with the new step titles and fields; bump `manifest.json` version to `0.2.0`.
- [ ] **Step 2:** Run `python -m py_compile custom_components/litenvr/*.py`. Expected: no output.
- [ ] **Step 3:** Update the integration README (token setup using the in-cluster address) and commit `feat(ha): access token authentication`.
- [ ] **Step 4:** Manual check after deploy (Task 9): add the integration with a token; revoke the token and confirm Home Assistant reports an authentication failure.

### Task 8: Helm chart and docs

**Files:** Modify `charts/litenvr/values.yaml` (`auth:` ~line 26, `ingress:` ~line 86), `templates/secret.yaml`, `templates/configmap.yaml`, `templates/service.yaml` (ingress), `templates/NOTES.txt`, `README.md`.

- [ ] **Step 1:** `values.yaml`: add `auth.google: {enabled: false, clientId: "", clientSecret: "", redirectUrl: "", allowedEmails: []}`. `secret.yaml`: add `SESSION_KEY` via `litenvr.keepSecret` (when `auth.enabled`) and `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` (when `auth.google.enabled`, from `auth.google.clientId`/`clientSecret`). `configmap.yaml`: add `session_key: ${SESSION_KEY}` and, when Google is enabled, a `google` block with `client_id: ${GOOGLE_CLIENT_ID}`, `client_secret: ${GOOGLE_CLIENT_SECRET}`, `redirect_url` and the literal `allowed_emails` list from `auth.google.allowedEmails`.
- [ ] **Step 2:** Ingress: when `ingress.tls` is non-empty add the annotation `traefik.ingress.kubernetes.io/router.tls: "true"`.
- [ ] **Step 3:** Verify rendering: `helm template nvr charts/litenvr --set auth.google.enabled=true --set auth.google.clientId=x --set auth.google.clientSecret=y --set auth.google.redirectUrl=https://nvr.aries.lan.net/login/oauth2/code/google --set 'auth.google.allowedEmails={a@b.c}' --set 'ingress.tls[0].secretName=nvr-litenvr-tls' --set 'ingress.tls[0].hosts[0]=nvr.aries.lan.net'`. Expected: ConfigMap contains the `google` block with the email list but neither the client id nor the secret value, Secret contains `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` (and `SESSION_KEY`), Ingress has `tls` and the annotation. Run it again with defaults and confirm there is no `google` block.
- [ ] **Step 4:** Create `deploy/deploy.sh`: `set -euo pipefail`, sources the repo-root `.env`, requires `PUBLIC_URL`, `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_ALLOW_LIST` (comma-separated emails, whitespace trimmed), then runs `helm upgrade --install nvr charts/litenvr -n cameras --reuse-values -f deploy/values-aries.yaml --set image.tag="${IMAGE_TAG:?}" --set auth.google.enabled=true` plus `--set auth.google.clientId/clientSecret` (never echoed; no `set -x`), `--set auth.google.redirectUrl="${PUBLIC_URL%/}/login/oauth2/code/google"` and the allowed emails. Verify with `bash -n deploy/deploy.sh` (no output) and `helm template` using the same flags. Note in the README that Helm keeps supplied values in its release Secret.
- [ ] **Step 4b:** README: document the three login methods, the Google Cloud setup (OAuth client type "Web application", the redirect URL), the allowlist, and the HTTPS certificate secret commands:
  `openssl req -x509 -nodes -newkey rsa:2048 -days 825 -keyout tls.key -out tls.crt -subj "/CN=nvr.aries.lan.net" -addext "subjectAltName=DNS:nvr.aries.lan.net"` then `kubectl create secret tls nvr-litenvr-tls --cert=tls.crt --key=tls.key -n cameras`.
- [ ] **Step 5:** Commit `feat(chart): google sign-in, session key and ingress TLS`.

### Task 9: Rollout and verification

**Files:** none (operations). Inputs come from the owner's root `.env` (Google client id/secret, allowlist, public URL).

- [ ] **Step 1:** `git push`, wait for the `release` run (`gh run list`), then `helm upgrade nvr charts/litenvr -n cameras --reuse-values --set image.tag=sha-<short sha>`.
- [ ] **Step 2:** Create the certificate and TLS secret (Task 8 step 4 command), then `helm upgrade ... --reuse-values --set 'ingress.tls[0].secretName=nvr-litenvr-tls' --set 'ingress.tls[0].hosts[0]=nvr.aries.lan.net'`. Verify `curl -k https://nvr.aries.lan.net/healthz` returns `ok`.
- [ ] **Step 3:** Confirm in Google Cloud Console that the client in `.env` has `https://nvr.aries.lan.net/login/oauth2/code/google` as an authorized redirect URI (add it if missing); then run `IMAGE_TAG=sha-<short sha> bash deploy/deploy.sh`, which reads `.env`.
- [ ] **Step 4:** Verify in a browser: Google sign-in with an allowed account works; a non-listed account is refused; the admin form still works; with the pod's network blocked to Google, admin still works.
- [ ] **Step 5:** Create a token in the UI, reconfigure the Home Assistant integration to use it with `http://nvr-litenvr.cameras.svc.cluster.local:8080`, then revoke it and confirm Home Assistant reports an authentication failure.
