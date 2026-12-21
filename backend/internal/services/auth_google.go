package services

import (
	"context"
	"litenvr/internal/config"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	OauthCookieName = "litenvr_oauth"
	OauthTTL        = 10 * time.Minute
	googleIssuer    = "https://accounts.google.com"
)

// googleAuth does the Google sign-in (OpenID Connect, authorization-code flow with PKCE).
// Provider discovery is lazy: no network at startup, so without internet
// only the Google button fails and username/password sign-in keeps working.
type GoogleAuth struct {
	cfg  *config.GoogleConfig
	mu   sync.Mutex
	prov *oidc.Provider
}

func NewGoogleAuth(cfg *config.GoogleConfig) *GoogleAuth { return &GoogleAuth{cfg: cfg} }

func (g *GoogleAuth) Provider(ctx context.Context) (*oidc.Provider, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.prov != nil {
		return g.prov, nil
	}
	issuer := g.cfg.Issuer
	if issuer == "" {
		issuer = googleIssuer
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, err // not cached: try again on the next sign-in
	}
	g.prov = p
	return p, nil
}

func (g *GoogleAuth) OAuth(p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID: g.cfg.ClientID, ClientSecret: g.cfg.ClientSecret, Endpoint: p.Endpoint(),
		RedirectURL: g.cfg.RedirectURL, Scopes: []string{oidc.ScopeOpenID, "email"},
	}
}

func (g *GoogleAuth) Allowed(email string) bool { return emailInList(g.cfg.AllowedEmails, email) }
