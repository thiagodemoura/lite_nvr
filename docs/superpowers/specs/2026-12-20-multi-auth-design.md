# LiteNVR multi-method authentication — design

Date: 2026-12-20 · Status: draft, awaiting approval

## Intent

LiteNVR today has one login: HTTP Basic against `auth.user`/`auth.password`,
enforced by a single middleware in `backend/web.go` on every route except
`/healthz`. The web UI has no login page (the browser's Basic prompt does it)
and the Home Assistant integration sends the same Basic credentials.

Add two more ways in, keeping the existing one:

| Method | For | Notes |
|---|---|---|
| Admin user/password (existing) | Break-glass, scripts, no-internet case | Unchanged. Must work with no internet and with Google misconfigured. |
| Personal Access Token (PAT) | The Home Assistant integration | So the integration stops holding the admin password. Revocable. |
| Google sign-in (OIDC) | People using the web UI | Full access, same as admin. |

## Goals

- Three methods accepted by the same middleware; all grant full access.
- The admin password keeps working offline (user's explicit requirement).
- PATs created and revoked from the UI; stored hashed; shown once.
- The integration can be configured with a token instead of user/password,
  and existing entries (user/password) keep working.
- Backward compatible: with no `auth.google` configured, behavior is today's
  (Basic prompt) plus Bearer tokens.

## Non-goals

- Roles or read-only users; token scopes. Everything is full access.
- Multiple local username/password users.
- Google sign-in for arbitrary accounts (an allowlist is mandatory).
- Refresh tokens / long-lived Google API access (we only need identity).

## Anti-goals (failure even if it "works")

- Locking the owner out: a Google outage, bad client secret, or no internet must
  never block startup or the admin login. Google OIDC discovery is lazy, with
  retry, never at boot.
- A token or session that survives revocation/expiry.
- Cross-site request forgery now that browsers carry a cookie.

## Constraints

- **HTTPS for Google.** Google only accepts non-localhost redirect URIs over
  `https`. `nvr.aries.lan.net` is HTTP-only today (Traefik ingress, port 80, no
  cert-manager). Google sign-in cannot work until the ingress serves TLS. A
  self-signed or locally trusted certificate is enough, since the redirect is
  followed by the user's browser. The `.lan.net` host passes Google's TLD rule.
  This is an infrastructure prerequisite; the code works without it, only the
  Google button does not.
- The pod needs outbound internet to Google for the code exchange.
- SQLite is single-writer (`SetMaxOpenConns(1)`); token `last_used_at` updates
  must not write on every request (throttle, e.g. at most once a minute).
- Existing CSRF guard only covers POST and PUT with non-JSON bodies. Cookie auth
  makes DELETE relevant too.

## Approaches considered

- **A. Built into LiteNVR (chosen).** Login page, OIDC in Go, signed session
  cookie, PAT table in SQLite. Most code, nothing new in the cluster, and all
  three methods share one middleware.
- B. oauth2-proxy in front. Less Go code, but a new deployment, and the admin
  fallback would need a bypass path or it breaks offline.
- C. Google at the Traefik ingress. Least code, but app cannot tell who logged
  in or manage tokens, and it ties auth to the ingress controller.

## Design (A)

### Request authentication (middleware order)

1. `/healthz`: open.
2. `Authorization: Bearer lnvr_…`: hash with SHA-256, look up in `tokens`; reject
   if missing, expired or revoked.
3. Session cookie `litenvr_session`: HMAC-signed, verify signature and expiry.
4. `Authorization: Basic`: the existing constant-time compare, unchanged.
5. Otherwise 401. With `auth.google` configured, no `WWW-Authenticate` header so
   the browser does not pop the Basic dialog; the UI shows its login page. Without
   it, keep `WWW-Authenticate: Basic` as today.

The SPA shell and static assets are served without auth (no secrets in them) so
the login page can load. Every `/api/*` and `/media/*` route stays protected.
The existing JSON Content-Type guard is extended to DELETE.

### Google sign-in

- `GET /auth/google/login`: set short-lived state + nonce + PKCE verifier in an
  HttpOnly cookie, redirect to Google.
- `GET /auth/google/callback`: verify state, exchange code, verify the ID token
  (issuer, audience, nonce, signature via `coreos/go-oidc/v3`), require
  `email_verified` and email in `auth.google.allowed_emails` (case-insensitive).
  On success set the session cookie and redirect to `/`. Otherwise show a plain
  "not allowed" page; log the rejected email.
- `POST /auth/logout`: clear the cookie.
- `POST /auth/admin`: the login page's username/password form; same check as
  Basic, then issues the same session cookie. Basic header still works directly
  for curl/scripts.
- Session: stateless, payload `{sub: email|admin, exp}`, HMAC-SHA256 with
  `auth.session_key` (chart generates one in the Secret, like `NVR_PASSWORD`).
  7-day expiry. `HttpOnly`, `SameSite=Lax`, `Secure` when the request is HTTPS
  (honor `X-Forwarded-Proto` from the ingress). Rotating the key logs everyone out.
- `GET /api/auth/me`: `{method: "google"|"admin"|"token", email?}` for the UI.

### Personal Access Tokens

- Format `lnvr_` + 32 random bytes, base64url. Only the SHA-256 is stored.
- Table `tokens(id, name, prefix, hash UNIQUE, created_by, created_at,
  expires_at NULL, last_used_at NULL)`; schema `user_version` 1 → 2.
- `GET /api/tokens` (list, never the secret), `POST /api/tokens {name,
  expires_in_days?}` (returns the token once), `DELETE /api/tokens/:id`.
- A token cannot create or delete tokens (session or admin only), so a leaked
  token cannot mint more.
- UI: a "Tokens" section on the Backup/system page (or its own page): list with
  name, prefix, created, last used, expiry; create dialog shows the token once
  with a copy button; revoke.

### Configuration and Helm

```json
"auth": {
  "user": "admin", "password": "${NVR_PASSWORD}",
  "session_key": "${SESSION_KEY}",
  "google": { "client_id": "...", "client_secret": "${GOOGLE_CLIENT_SECRET}",
              "redirect_url": "https://nvr.aries.lan.net/auth/google/callback",
              "allowed_emails": ["you@example.com"] }
}
```

- `auth.google` is optional; absent means Google is off and the login page hides
  the button.
- Chart: `auth.google.{enabled,clientId,clientSecret,redirectUrl,allowedEmails}`,
  `GOOGLE_CLIENT_SECRET` and `SESSION_KEY` in the Secret (kept across upgrades
  like `NVR_PASSWORD`), and optional `ingress.tls` (`secretName`, hosts).
- `/api/info` exposes `google: true|false` so the UI knows which buttons to show.

### Home Assistant integration

- Config flow: choose "Access token" or "Username and password". Token is sent as
  `Authorization: Bearer`; validation calls `/api/status`; 401 → `invalid_auth`.
- `api.py` uses Bearer when a token is stored, else Basic as today. Existing
  config entries need no migration. Update `strings.json`, translations and the
  integration README. Bump manifest version.

### Testing

Go tests (extend `web_test.go`): precedence of the three methods; expired and
revoked token; token hashing (plaintext never stored); session sign/verify and
tamper rejection; allowlist rejection; callback against a fake OIDC provider
(`httptest`); `WWW-Authenticate` presence with and without Google; `/healthz`
open; DELETE blocked without JSON content type. Frontend: type-check and build.
Manual: log in with Google once HTTPS exists; revoke a token and see the
integration fail with `invalid_auth`.

## Left to the builder

- Library choices: `golang.org/x/oauth2` + `github.com/coreos/go-oidc/v3`
  (my call).
- Exact UI layout of the login page and token section (use the existing styles,
  antd optional).
- Cookie lifetime and `last_used_at` throttle values (defaults above are my call).

## HTTPS (decided by the owner)

HTTPS comes from a certificate secret on the ingress, the same pattern `meu-rh`
already uses on this cluster (`kubernetes.io/tls` secret, `ingress.tls` entry,
Traefik `router.tls` annotation). No new cluster components.

- The chart already has `ingress.tls: []`; the work is to wire it to set
  `spec.tls` and the Traefik `router.tls: "true"` annotation, and to document it.
- Ops step at rollout (not app code): create a certificate for
  `nvr.aries.lan.net` (SAN = that host) with `openssl`, store it as secret
  `nvr-litenvr-tls` in `cameras`, set `ingress.tls` to use it, and set the Google
  redirect URL to `https://nvr.aries.lan.net/auth/google/callback`.
- A self-signed certificate means the browser shows a warning until the cert is
  trusted on the user's devices; Google's redirect still works once accepted.
  A certificate from a CA the devices trust avoids that. Rotation is manual.
- The Home Assistant integration keeps using the in-cluster HTTP address with a
  token, so it does not depend on the certificate.
