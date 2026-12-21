---
last_mapped: 2026-12-20T19:54:02Z
total_files: 97
total_tokens: 122886
---

# Codebase Map

> Last mapped: 2026-12-20T19:54:02Z, from `main` at the PR #5 merge (`74b22c9`). Counts exclude `graphify-out/`, the committed build output `backend/web/dist/`, `.github/modernize/` (tooling) and lock files.
>
> **How this was made:** written by one session from the source and from a graphify call graph (`graphify-out/`), not by parallel subagents. Treat names and flows as accurate to the code at that commit; re-run the mapping after large changes (the MVC refactor in particular, see [the design](superpowers/specs/2026-12-20-mvc-backend-design.md) on branch `refactor/mvc-backend`).

## System Overview

LiteNVR is a single Go binary (Gin + SQLite + FFmpeg) that records IP cameras without re-encoding, serves an embedded React UI, and exposes a REST API plus MQTT discovery for Home Assistant. A separate Python custom integration talks to the same REST API.

```mermaid
graph TB
    subgraph Cameras
        Cam[IP cameras RTSP/ONVIF]
    end
    subgraph "LiteNVR binary (backend/)"
        Main[main.go<br/>config, flags, startup]
        Reg[Registry<br/>running cameras]
        CamRT[Camera<br/>FFmpeg record + analyze]
        Store[(Store<br/>SQLite)]
        Alarm[Alarm]
        MQTT[HA MQTT discovery]
        Web[server / Gin<br/>REST + embedded UI]
        Auth[authenticator<br/>Basic, Bearer token, session cookie, Google]
        Disc[Discovery<br/>WS-Discovery, ONVIF]
        Stor[storage.go<br/>retention]
    end
    subgraph Clients
        UI[React UI<br/>frontend/]
        HA[Home Assistant<br/>custom_components/litenvr]
        HAMQ[Home Assistant MQTT]
    end
    FS[(recordings dir<br/>MP4 segments, events, snapshots)]
    Google[Google OIDC]

    Cam -->|RTSP| CamRT
    Main --> Reg --> CamRT
    Reg <--> Store
    CamRT --> FS
    CamRT --> Alarm
    Alarm --> MQTT
    MQTT --> HAMQ
    Stor --> FS
    UI -->|HTTP| Web
    HA -->|HTTP + Bearer token| Web
    Web --> Auth
    Auth --> Google
    Auth --> Store
    Web --> Reg
    Web --> Alarm
    Web --> Disc
    Web --> FS
```

## Directory Structure

```
litenvr/
├── backend/                  Go module "litenvr", one package (main)
│   ├── main.go               Config types, loadConfig, flags, startup/shutdown
│   ├── web.go                server struct, Gin router, middleware, most HTTP handlers, backup/restore
│   ├── auth.go               authenticator, principal, sessions, token endpoints
│   ├── auth_google.go        Google OIDC login (PKCE, state, nonce)
│   ├── auth_session.go       HMAC-signed session values
│   ├── tokens.go             personal access tokens (SHA-256 only stored)
│   ├── camera.go             Camera runtime: FFmpeg record + analysis, motion detector, events
│   ├── registry.go           Registry: running cameras kept in sync with the DB
│   ├── store.go              SQLite schema and CRUD
│   ├── storage.go            segment listing, retention, "motion only" cleanup, disk limit
│   ├── alarm.go              alarm panel state machine
│   ├── mqtt.go               minimal MQTT 3.1.1 client + Home Assistant discovery
│   ├── discovery.go          WS-Discovery, port scan, ONVIF, URL test
│   ├── openapi.yaml          OpenAPI 3.0 spec (embedded, served at /openapi.yaml)
│   ├── web/docs.html         Swagger UI shell (embedded)
│   ├── web/dist/             built frontend, committed and embedded with go:embed
│   └── *_test.go             tests (auth, tokens, Google, config, web, camera helpers)
├── frontend/                 React 18 + Vite + TypeScript (+ antd, zustand, vitest)
│   └── src/
│       ├── App.tsx           login gate, header, hash router, live-state hook
│       ├── api.ts            typed API client
│       ├── store.ts          zustand live state (alarm + cameras)
│       ├── timeline.ts       pure time/seek helpers (tested)
│       ├── i18n.tsx, i18n/   typed translation keys: pt.ts is the key set, en.ts is Record<TKey,string>
│       ├── pages/            Cameras, History, Discover, Manage, Edit, Settings, Backup
│       └── components/       LoginPage, Tokens, CameraForm, NowStamp
├── custom_components/litenvr/  Home Assistant integration (Python, manifest 0.2.1)
├── charts/litenvr/           Helm chart (LiteNVR + Mosquitto)
├── deploy/                   deploy.sh, values-aries.yaml, rbac.yaml, make-kubeconfig.sh
├── docs/superpowers/         design specs and plans (multi-auth, MVC)
├── .github/workflows/        release.yml (image), homeassistant-release.yml (zip)
├── Dockerfile                3 stages: frontend, Go (CGO, static), Alpine + FFmpeg
└── README.md
```

## Module Guide

### Backend core (`backend/*.go`, package `main`)

All files share one package, so unexported names are visible everywhere. Most coupling goes through three types: `Camera`, `Store` and `server`.

| File | Purpose | ~Tokens |
|---|---|---|
| `camera.go` | `Camera`: starts FFmpeg to record segments (copy, no re-encode) and a second FFmpeg that yields small grayscale frames for the motion detector and an MJPEG live feed; writes events as JSON Lines per day | 5.8k |
| `web.go` | `server`, `newServer` (routes + middleware), camera/alarm/status/discovery/backup handlers, `writeJSON`, `httpError` | 4.8k |
| `discovery.go` | ONVIF WS-Discovery, TCP scan of ports 554/8554, SOAP `GetProfiles/GetStreamUri`, URL templates by vendor, frame test | 4.6k |
| `main.go` | `Config`, `AuthConfig`, `GoogleConfig`, `CameraConfig`, `loadConfig` (expands `${VAR}`), `normalizeCamera`, `version`, `commit`, graceful shutdown | 3.7k |
| `mqtt.go` | MQTT client and HA discovery topics for the alarm panel, cameras, switches, sensors, snapshot button | 3.6k |
| `registry.go` | `Registry`: `Load` syncs config-file cameras into the DB; `Add/Update/Remove/Restore`; owns running `Camera`s | 2.4k |
| `auth.go` | `authenticator.Authenticate` (Bearer, then session cookie, then Basic), `principal`, allowlist check on every request, `/auth/*` and `/api/tokens` handlers | 2.3k |
| `store.go` | SQLite (`user_version = 2`): cameras, alarm state, settings, tokens; WAL, one connection | 2.1k |
| `auth_google.go` | `googleAuth`: lazy OIDC discovery, login redirect, callback, browser pages for failures | 1.7k |
| `storage.go` | `listSegments`, retention by days and disk limit, motion-only trimming | 1.3k |
| `tokens.go` | token creation (`lnvr_` + random), `LookupToken` with throttled `last_used_at` | 1.1k |
| `alarm.go` | `Alarm`: `ARM_AWAY/ARM_HOME/DISARM`, `triggered` when a camera alerts; state persisted | 0.8k |
| `auth_session.go` | `signValue`/`verifyValue`, `newSession`/`readSession` | 0.5k |

**Entry point:** `main()` in `main.go`: load config, open `Store`, build `Registry`, `Alarm`, MQTT hooks, then `newServer(cfg, reg, alarm, store)`.

**Embedded assets:** `web.go` embeds `web/dist`, `web/docs.html` and `openapi.yaml` with `//go:embed`; `go:embed` must sit in a package at or above those paths.

### Frontend (`frontend/src`)

- **Routing:** hash routes (`#/`, `#/camera/<name>`, `#/descobrir`, `#/gerenciar`, `#/backup`) in `App.tsx`; no server routing needed.
- **State:** `store.ts` (zustand) holds alarm and cameras, polled every 2 s by `useLive()`; pages receive a `Live` object.
- **Auth gate:** `App` calls `api.me()`; a 401 (or the `litenvr:unauthorized` event) shows `LoginPage`. The "Sign out" button appears only when `me.session === 'true'` (cookie sessions), not for browser-cached Basic credentials.
- **History page:** `History.tsx` plus `timeline.ts` (`segmentAt`, `nextSegment`, `barSpans`, `parseClock`): day bar, go-to-time field, real-time stamp, auto-advance, Live button.
- **i18n:** `t('area.key')` only accepts keys of `i18n/pt.ts`; `i18n/en.ts` must define every key.

### Home Assistant integration (`custom_components/litenvr`)

Config flow offers `token` or `password` (existing entries keep working). `coordinator.py` polls `/api/status`; `__init__.py` registers the server device and stores its registry id in `coordinator.nvr_device_id` so camera devices use `via_device_id`. Platforms: alarm panel, camera (snapshot + MJPEG), switches, binary sensors, snapshot button. Delivered to the cluster through a ConfigMap in a separate Helm chart (not this repo).

### Deploy

`deploy/deploy.sh` reads `.env`, writes a 0600 temp values file, and runs `helm upgrade --install … --reuse-values -f deploy/values-aries.yaml -f <tmp> --wait`. CI builds the image on push to `main` and on `v*.*.*` tags; the chart is applied by hand.

## Data Flow

### Recording and motion

```mermaid
sequenceDiagram
    participant Cam as IP camera
    participant FF1 as FFmpeg (record)
    participant FF2 as FFmpeg (analyze)
    participant C as Camera
    participant A as Alarm
    participant HA as MQTT / HA
    Cam->>FF1: RTSP main stream
    FF1->>FS: 300 s MP4 segments (copy)
    Cam->>FF2: RTSP sub stream
    FF2->>C: JPEG frames (80x45 gray for detector + live)
    C->>C: motionDetector (2 frames in a row)
    C->>FS: append event (JSON Lines per day)
    C->>A: Refresh (alerts on + armed)
    A->>HA: state = triggered, save snapshot
```

### Request authentication

```mermaid
sequenceDiagram
    participant B as Browser / HA
    participant S as server middleware
    participant Au as authenticator
    participant St as Store
    B->>S: request
    S->>Au: Authenticate(r)
    Au->>Au: Bearer lnvr_ token? lookup hash, check creator still allowed
    Au->>Au: else litenvr_session cookie? verify HMAC + allowlist
    Au->>Au: else HTTP Basic admin
    Au-->>S: principal (method, email, session)
    S->>S: POST/PUT need Content-Type: application/json
    S-->>B: handler or 401
```

### Google sign-in

`GET /auth/google/login` sets a signed `litenvr_oauth` cookie (state, nonce, PKCE verifier) and redirects to Google. `GET /login/oauth2/code/google` verifies state, exchanges the code, checks `email_verified` and the allowlist, then sets the `litenvr_session` cookie (7 days) and redirects to `/`.

## Conventions

- Go: one package, files by concern; tests live next to the code and use `testServer`, `do`, `withCookie`, `withBearer` helpers from `web_test.go`. API error bodies are Portuguese strings via `httpError`.
- Comments and docs are in English; UI strings live only in `frontend/src/i18n/`.
- JSON field names are snake_case; camera names match `^[a-z0-9_-]{1,32}$`.
- The frontend build output (`backend/web/dist/`) is committed; rebuild it (`npm run build` in `frontend/`) whenever UI code changes.
- Config values accept `${VAR}`; secrets (admin password, Google client secret, session key) come from the environment or a Kubernetes Secret.

## Gotchas

- **Cgo is required** for `go-sqlite3`; on Windows put MinGW on `PATH` before `go test`.
- **Browser Basic credentials persist.** If the browser cached the admin Basic login, `/api/auth/me` returns `session: "false"` and no "Sign out" button shows; use a private window or close the browser.
- **Google tokens inherit the creator's standing:** removing an e-mail from the allowlist, or turning Google off, invalidates sessions and tokens that person created. Admin-made tokens stay valid until revoked.
- **A broken `google` config disables Google with a log line** instead of stopping startup; the admin login always works.
- **Image tags:** deploy with an immutable `sha-<7char>` tag; `IfNotPresent` pull policy will not refetch `main`.
- **go:embed paths:** the embed directives sit in `backend/`, so moving code into subpackages (the MVC plan) must keep `web/dist` reachable.
- **ONVIF multicast** does not cross the Kubernetes pod network without `hostNetwork`.
- **Ingress with TLS:** with `ingress.tls` set, plain `http://` on the ingress host stops working (Traefik `router.tls` annotation).
- **API error text is Portuguese** and the UI shows it as is; tests assert on it.
- **Build info:** `/api/info` returns `commit`, set through `-ldflags -X main.commit` from the Docker build arg `COMMIT`; it is empty in local builds.

## Navigation Guide

- **Add an API endpoint:** handler in `web.go` (or a new file), route in `newServer`, entry in `openapi.yaml`, call in `frontend/src/api.ts`, test in `web_test.go`.
- **Add a camera setting:** `CameraConfig`/`CameraRecord` (`main.go`, `store.go`), `normalizeCamera`, `Registry.Update`, `CameraForm.tsx`, OpenAPI schema.
- **Change authentication:** `auth.go` (`Authenticate`, `needsLogin`), `auth_google.go`, middleware in `web.go`; tests in `auth_*_test.go`.
- **Add a UI string:** add the key to `frontend/src/i18n/pt.ts` and `en.ts`; use `t('area.key')`.
- **Change recording or motion:** `camera.go` (`recordOnce`, `analyzeOnce`, `motionDetector`), retention in `storage.go`, its settings in `models/retention.go` and schedule in `services/cleaner.go`.
- **People/animal detection:** `services/detect.go` (client and per-event sampling), `models/detect.go` (settings, verdicts), the service in `detector/`, chart template `detector.yaml`.
- **Add a Home Assistant entity:** a platform file in `custom_components/litenvr/`, register it in `PLATFORMS` in `__init__.py`, and add MQTT discovery in `mqtt.go` if it should also exist over MQTT.
- **Release the image:** merge to `main` (CI builds `sha-<7>`), then `IMAGE_TAG=sha-<7> bash deploy/deploy.sh`.
- **Release the HA integration:** bump `manifest.json`, then `git tag homeassistant-vX.Y.Z && git push origin homeassistant-vX.Y.Z`; update the files in the separate `home-assistant` chart to deploy.
