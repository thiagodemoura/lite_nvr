# Backend as MVC: design

**Status:** approved by the owner ("implement mvc"). **Order:** comes before the recording requirements (formats, modes, schedule).

## Why
The backend is one `main` package of about 5k lines. `web.go` mixes routes, the authentication middleware, handlers and
response formatting. The next requirements (recording formats, record on detection/alert/demand/schedule) touch the camera,
storage and the API at the same time and need clear places to land. The owner asked for **one controller per route prefix**
(`/api/cameras` → `CameraController`, `/api/backup` → `BackupController`, `/api/restore` → `RestoreController`, and so on).

## Goals / non-goals
- Same API, same responses, same behavior. Single binary, same `Dockerfile`/chart/CI (minimal adjustments).
- All existing tests stay green (moved together with the code they test).
- **Out of scope:** any new feature; changing routes, JSON or the SQLite schema.

## Approaches considered
1. **Only rename files inside `main`** (`controller_camera.go`…). Cheap and safe, but MVC in name only: nothing stops a
   controller from touching the database. Rejected.
2. **Sub-packages by role (chosen).** `models`, `config`, `services`, `controllers`, `views`, `router`; `main` only wires them.
   Real boundaries, at the cost of exporting names and moving tests.
3. **One package per resource** (`camera/`, `alarm/`…, each with its own M, V and C). Fine for large teams; for ~5k lines it
   yields tiny packages and import cycles between camera, alarm and MQTT. Rejected.

## Structure
```
backend/
  main.go                  embeds the web assets, loads config, wires the pieces, starts the server (no logic)
  web/                     frontend build and docs page (stay here because of go:embed)
  openapi.yaml             embedded by main
  internal/
    models/                plain types (CameraConfig, CameraRecord, Event, Segment, TokenRecord, Backup,
                           CameraStatus) and the SQLite Store
    config/                Config and its parts, Load
    services/              Camera (FFmpeg, recording, motion), Registry, Alarm, MQTT/HA, Discovery,
                           retention cleaner, authentication (sessions, tokens, Google)
    views/                 response writing (JSON, errors, browser pages) and CameraView
    controllers/           one controller per route prefix, see below
    router/                routes and middleware (authentication, JSON content type)
```
Dependency rule: `controllers → services → models`; `config → models`; `views → models`; `router → controllers`.
`models` imports nobody inside the module. Controllers never talk to the database or FFmpeg directly.
`version` and `commit` stay in `main` (the build sets `-X main.commit`) and are passed to the `InfoController`.

## Controllers (one per route prefix)
The owner's rule: **the controller is chosen by the first path segment** (after `/api`). Everything under `/api/cameras`
is in `CameraController`, `/api/backup` in `BackupController`, `/api/restore` in `RestoreController`. There are no extra
controllers for sub-topics (recordings, live view): they are actions of `CameraController`.

| Prefix | Controller | Actions (method = verb) |
|---|---|---|
| `/api/cameras` | `CameraController` | `List`, `Create`, `Config`, `Update`, `Delete`, `SetFlag`, `Live`, `Snapshot`, `SaveSnapshot`, `Recordings`, `Events`, `Snapshots` |
| `/media` | `MediaController` | `Serve` (`/media/:name/:file`, `/media/:name/snapshots/:file`) |
| `/api/alarm` | `AlarmController` | `Set` |
| `/api/backup`, `/api/backup.db` | `BackupController` | `Export`, `ExportDB` |
| `/api/restore` | `RestoreController` | `Restore` |
| `/api/discovery` | `DiscoveryController` | `Defaults`, `Scan`, `Streams`, `Test` |
| `/api/status` | `StatusController` | `Show` |
| `/api/info` | `InfoController` | `Show` |
| `/healthz` | `HealthController` | `Check` |
| `/api/tokens` | `TokenController` | `List`, `Create`, `Delete` |
| `/auth`, `/login/oauth2`, `/api/auth` | `AuthController` | `Methods`, `Me`, `AdminLogin`, `Logout`, `GoogleLogin`, `GoogleCallback` |

Action names are verbs, one method per route; files are `controllers/camera.go`, `controllers/backup.go` and so on.
`CameraController` is large by rule; if needed it is split across files of the same controller, never into another type.

## How to migrate without breaking anything
Stages in one branch/PR, each compiling and passing `go test ./...` before the next. The plain types come first because
`CameraRecord` embeds `CameraConfig`, `Config` holds cameras, `Registry.Restore` takes `Backup`:
0. Safety net: a route-table test in `main` (frozen method+path list, compared with `openapi.yaml`).
1. `models` (plain types + `Store` + token storage), 2. `config`, 3. `services` (camera, registry, alarm, MQTT, discovery,
retention, authentication), 4. `views`, 5. `controllers` + `router`, 6. thin `main.go`; `Dockerfile` copies `backend/`.

Behavior kept byte-identical: `writeJSON`/`httpError` (moved as they are, no `c.JSON`), Portuguese error and log text,
the conditional Google routes, `-X main.commit`, the `go:embed` directives in `main`.
Final verification: full suite, `go vet`, `gofmt`, route table vs `openapi.yaml`, the binary starts and the curl flow
(admin login, token, Bearer, revoke) answers as before.

## Risks
- Exporting names and moving tests can silently change what a name refers to; the existing auth/tokens/routes suite is the net.
- `go:embed` must live in a package above `web/`; that is why the embeds stay in `backend/`.
- The PR will be large (many moved files). Per-stage commits let a reviewer go one stage at a time.

## My calls (can be changed)
- Package names in English; user-facing messages stay in Portuguese as today.
- `internal/` blocks outside use; one controller per route prefix as listed; `CameraController` holds everything under `/api/cameras`, as asked.
