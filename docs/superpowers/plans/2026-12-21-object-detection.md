# People and Animal Detection Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:executing-plans. Steps use checkbox syntax.

**Goal:** label motion events with person/animal and optionally keep only matching recordings.

**Architecture:** an optional Python detector service; LiteNVR samples live JPEGs during a motion event,
stores the verdict on the event, and the cleaner reads it.

**Tech Stack:** Go, React, Python (stdlib HTTP, numpy, Pillow, onnxruntime), Helm.

**Spec:** docs/superpowers/specs/2026-12-21-object-detection-design.md

## Global Constraints
- Defaults: mode off, objects person + animal, confidence 50, alarm-only-on-match no.
- One frame every 2 s, at most 10 per event, one request in flight per camera.
- Never delete for lack of an answer: only verdict `none` (2+ answers, no error) allows deletion.
- Settings live in the `settings` table (`detect`, `detect:<camera>`).
- UI text only via typed i18n keys (pt, en).

## Review Focus
- Motion goes on after the 10th frame: verdict must be `unchecked`, not `none`.
- Event ended but request still in flight: cleaner must see it as kept.
- Detector down with alarm-only-on-match: alarm still triggers.
- Event files from before this feature: kept.
- Stale live frame (stream stalled): not sent, never counted as an answer.

### Task 1: Settings and event fields
**Files:** `backend/internal/models/detect.go` (+test), `records.go`, `store.go`
- [ ] `DetectSettings{Mode, Objects []string, MinConfidence int, AlarmOnlyOnMatch bool}`, `Validate()`, `Matches([]Prediction) []string`
- [ ] `Store.Detection() (def DetectSettings, cameras map[string]DetectSettings, err)`, `SaveDetection(def, cameras)`; `DeleteCamera` drops the key
- [ ] `Event.Detection` (`matched|none|unchecked|pending`), `Event.Labels`

### Task 2: Detector client, sampling, keep rule, alarm
**Files:** `backend/internal/services/detect.go` (+test), `camera.go`, `registry.go`, `storage.go`, `config/config.go`
- [ ] `Detector` interface and HTTP client; config `detector.url`, `detector.timeout_seconds` (10)
- [ ] session per motion event; pending events visible in `Events()`; `Alerting()` honours alarm-only-on-match
- [ ] `cleanOnce` ignores `none` events in filter mode

### Task 3: API and restore
**Files:** `controllers/settings.go`, `registry.go` (restore), `openapi.yaml`, router tests
- [ ] GET adds `detector_available`, `detect`, `cameras[].detect`; PUT accepts `detect`, `camera_detect` (null = default)

### Task 4: UI
**Files:** `frontend/src/pages/Settings.tsx`, `History.tsx`, `api.ts`, `i18n/*`, rebuilt `backend/web/dist`
- [ ] detection section with confirm when choosing "Only matches"; labels on the events list

### Task 5: Detector service, deployment, docs
**Files:** `detector/{app.py,test_app.py,requirements.txt,Dockerfile}`, `charts/litenvr/*`, `.github/workflows/release.yml`, README, user stories
- [ ] unit tests for preprocess, decode, NMS, multipart and the HTTP endpoint with a fake model
- [ ] chart `detector.enabled: false`, limits 1 CPU / 512Mi; CI job builds `litenvr-detector`
- [ ] pin the model SHA-256 (needs the user's permission to download the file)

### After a push: measure on aires
- [ ] time per frame and memory; stop and review if a frame takes more than about 1 s
