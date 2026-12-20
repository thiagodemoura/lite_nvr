# LiteNVR

## Codebase Overview

A lightweight virtual DVR for IP cameras: a single Go binary (Gin + SQLite + FFmpeg) that records without re-encoding, serves an embedded React UI, and integrates with Home Assistant over MQTT and a custom HTTP integration.

**Stack**: Go 1.23 (cgo for SQLite), React 18 + Vite + TypeScript, Helm, Python (Home Assistant custom component).
**Structure**: `backend/` (one Go package), `frontend/`, `custom_components/litenvr/`, `charts/litenvr/`, `deploy/`.

For detailed architecture, see [docs/CODEBASE_MAP.md](docs/CODEBASE_MAP.md).

## Working notes

- Run Go tests from `backend/` with a C compiler on `PATH` (`go test ./...`); frontend checks: `npx tsc --noEmit`, `npx vitest run`, `npm run build`.
- `backend/web/dist/` is committed build output; rebuild it after UI changes.
- UI text only in `frontend/src/i18n/` (typed keys); comments and docs in English.
- Deploy with an immutable image tag: `IMAGE_TAG=sha-<commit> bash deploy/deploy.sh`.
