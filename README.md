# LiteNVR

A lightweight virtual DVR for IP cameras (RTSP/ONVIF), written in Go, with an embedded React frontend and a Home Assistant integration in the style of Agent DVR.

- **A single binary** (about 8 MB) plus FFmpeg. Video is **copied**, not re-encoded, so CPU use stays low.
- **Recording is off by default.** Turn it on with the `-record` flag, or per camera in the UI or in Home Assistant.
- **SQLite** stores the cameras (address, user, password, folder), their controls (enabled, recording, detection, alerts) and the alarm. Everything survives restarts.
- **Simple, cheap motion detection** (80×45 grayscale frames, 2 per second). Sudden lighting changes are ignored.
- **"Motion only" mode:** records continuously and later deletes the stretches without motion, keeping a margin before and after each event.
- **Home Assistant through MQTT discovery:** alarm panel, camera, switches, sensors and a snapshot button.
- **Native Home Assistant integration:** `custom_components/litenvr` adds an alarm panel, cameras, controls and sensors through the HTTP API.
- **Camera discovery:** ONVIF WS-Discovery, a scan of port 554, ONVIF stream lookup and a test with a thumbnail.
- **UI in Portuguese and English**, with a language selector that remembers your choice.
- **Backup and restore** as JSON (with or without passwords) and a copy of the `.db` database.
- **REST API built on Gin**, documented in OpenAPI 3.0, with Swagger UI at `/docs`.
- **Helm chart** with Mosquitto, and a **GitHub Action** that publishes the image to `ghcr.io`.

## Screens

| Path | What it does |
|---|---|
| `#/` | Live cameras, alarm and per-camera controls |
| `#/camera/<name>` | The day's recordings, events and snapshots, with a player |
| `#/descobrir` | Find cameras on the network, test streams and save them |
| `#/gerenciar` | List, edit (address, user, password, folder) and remove cameras |
| `#/backup` | Backup, restore and system information |
| `/docs` | Swagger UI for the API |

## Running

### Kubernetes (Helm)

```bash
helm install nvr ./charts/litenvr -n cameras --create-namespace \
  --set image.repository=ghcr.io/YOUR_USER/litenvr \
  --set recordings.hostPath=/mnt/hd/cameras \
  --set nodeSelector."kubernetes\.io/hostname"=NODE_NAME
```

The chart installs:

- **LiteNVR**, with a small volume for the database and a large one for recordings (a PVC, an existing PVC or a folder on the node);
- **Mosquitto** with a generated user and password (turn it off with `mqtt.enabled=false` to use an existing broker);
- a Secret holding the passwords (kept across every `helm upgrade`).

The notes printed after installation show how to read the passwords and how to set up MQTT in Home Assistant.

Most-used values (see `values.yaml`):

| Value | Default | What for |
|---|---|---|
| `recording.enabled` | `false` | New cameras start out recording |
| `recording.retentionDays` | `7` | Days to keep, until changed on the Settings screen (default and per camera) |
| `recording.maxDiskGB` | `0` | Total limit; the oldest files are deleted |
| `recordings.hostPath` / `existingClaim` / `size` | 100 Gi PVC | Where recordings live |
| `extraVolumes` / `extraVolumeMounts` | — | Other disks, for cameras with their own folder |
| `hostNetwork` | `false` | Needed only for ONVIF multicast discovery |
| `ingress.enabled` / `host` | `nvr.aries.lan.net` | Access by name |

### Docker

```bash
docker build -t litenvr .
docker run -d --name litenvr -p 8080:8080 \
  -v $PWD/config.json:/config/config.json:ro \
  -v litenvr-data:/data -v /mnt/hd/cameras:/recordings \
  -e NVR_PASSWORD=change-this-password litenvr
```

### Directly on a machine

Requirements: Go 1.22+, a C compiler (the SQLite driver uses CGO), Node 20+ and FFmpeg.

```bash
(cd frontend && npm ci && npm run build)   # produces backend/web/dist, embedded in the binary
cd backend
go mod tidy && go build -o litenvr .
./litenvr -config ../config.json              # -record makes new cameras start recording
```

## Configuration

`config.json` is optional for cameras: you can register everything in the UI. A complete example is in `config.example.json`.

| Key | Default | Description |
|---|---|---|
| `data_dir` | `/data` | Database, snapshots and events |
| `recordings_dir` | = `data_dir` | Recordings; also `-recordings` or `LITENVR_RECORDINGS` |
| `db_path` | `data_dir/litenvr.db` | SQLite database |
| `retention_days` | `7` | Days to keep, until changed on the Settings screen (default and per camera) |
| `max_disk_gb` | `0` (no limit) | Total limit for recordings |
| `segment_seconds` | `300` | Length of each MP4 file |
| `auth` | — | Sign-in (username and password, tokens and Google, see [Login and access](#login-and-access)); without a password the program does not start |
| `mqtt` | — | Broker for Home Assistant |
| `cameras` | `[]` | Fixed cameras (shown as "config file" and changeable only there) |

Values accept `${VARIABLE}` so they can come from environment variables or Secrets.

**Recordings folder:** each camera records to `recordings_dir/<name>` unless it has its own `storage_path` (an absolute path; system folders are refused). Changing the folder does not move old recordings.

**Disk check:** *Backup → System → Verify paths* tests the recordings folder, the database and the cameras' own folders. LiteNVR leaves a `.litenvr-volume` file in each folder; if it disappears, the disk is probably not mounted. After replacing a disk on purpose, create that file in the new folder.

**Passwords:** they live in the database, separate from the URL, with the file set to mode `600`. The API and the UI never return the password. The backup includes it only if you tick the option.

## Login and access

With `auth` configured there are three ways to sign in, all with full access:

1. **Administrator (username and password).** Always works, even without internet: it is the emergency door. In the UI it is a login form that sets a session cookie, so "Sign out" always works; scripts can still send HTTP Basic in the `Authorization` header. The server never asks the browser for Basic credentials (a browser would cache them). In Helm the password is in `NVR_PASSWORD` (`kubectl -n cameras get secret nvr-litenvr -o jsonpath='{.data.NVR_PASSWORD}' | base64 -d`).
2. **Personal access token**, for integrations such as Home Assistant. Create one under **Backup & system → Access tokens** (a name and an optional expiry). The value is shown only once; the database keeps just its hash. Use `Authorization: Bearer lnvr_…`. Revoking a token cuts access immediately. A token cannot create or delete other tokens.
3. **Google sign-in**, for people using the UI. Only the e-mails on the list get in (case-insensitive), and the e-mail must be verified with Google.

### Turning on Google sign-in

In the Google Cloud Console (APIs & Services → Credentials), create an **OAuth client ID** of type *Web application* and register `<public address>/login/oauth2/code/google` as an authorized redirect URI, for example `https://nvr.aries.lan.net/login/oauth2/code/google`. **Google accepts only `https` outside `localhost`**, so the ingress needs TLS (below). The pod must also reach the internet to finish the sign-in; without it only the Google button fails and the administrator can still sign in.

In `config.json`:

```json
"auth": {
  "user": "admin", "password": "${NVR_PASSWORD}", "session_key": "${SESSION_KEY}",
  "google": {
    "client_id": "${GOOGLE_CLIENT_ID}", "client_secret": "${GOOGLE_CLIENT_SECRET}",
    "redirect_url": "https://nvr.aries.lan.net/login/oauth2/code/google",
    "allowed_emails": ["you@example.com"]
  }
}
```

`session_key` (at least 16 characters) signs the session cookie, which lasts 7 days; changing the key signs everyone out.

**Removing someone's access:** remove the e-mail from `allowedEmails` and deploy. The list is checked on every request, so that person's session **and the tokens they created** stop working immediately. For the same reason, turning Google off invalidates the tokens created by people who signed in with Google (create them again as the administrator). Changing the administrator's password also ends their old sessions; tokens created by the administrator stay valid until revoked.

**If the `google` block is incomplete** (a missing client id, secret, redirect URL or e-mail list, or a session key shorter than 16 characters), LiteNVR **does not stop**: it logs a warning, turns off only Google and carries on with the administrator login. If the pods use an `existingSecret` without `SESSION_KEY` and `GOOGLE_*`, add those keys to the Secret. In Helm, `auth.google.clientId` and `clientSecret` go to the **Secret**; `auth.google.allowedEmails` and `redirectUrl` go to the **ConfigMap**; the session key is generated and preserved across `helm upgrade`.

**Deploying with the `.env` file:** create a `.env` in the repository root (git ignores it) with `PUBLIC_URL`, `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` and `GOOGLE_ALLOW_LIST` (comma-separated e-mails), then run `IMAGE_TAG=sha-<commit> bash deploy/deploy.sh` (with `DRY_RUN=1` it only checks what would be applied). The script keeps the secret off the command line, but Helm stores the supplied values in the release's own Secret.

### HTTPS on the ingress (certificate in a Secret)

```bash
openssl req -x509 -nodes -newkey rsa:2048 -days 825 -keyout tls.key -out tls.crt \
  -subj "/CN=nvr.aries.lan.net" -addext "subjectAltName=DNS:nvr.aries.lan.net"
kubectl -n cameras create secret tls nvr-litenvr-tls --cert=tls.crt --key=tls.key
helm upgrade nvr charts/litenvr -n cameras --reuse-values \
  --set 'ingress.tls[0].secretName=nvr-litenvr-tls' --set 'ingress.tls[0].hosts[0]=nvr.aries.lan.net'
```

With a self-signed certificate the browser warns you until you trust it (renewal is manual); a certificate from an authority your devices already trust avoids the warning. The Home Assistant integration does not depend on this: it talks to the internal Service over HTTP, using a token.

## Home Assistant

### Native LiteNVR integration

A custom integration connects to LiteNVR through the HTTP API, without imitating or depending on the Agent DVR protocol. To install it, copy [`custom_components/litenvr`](./custom_components/litenvr) into Home Assistant's `config/custom_components/litenvr` folder, restart it, and add **LiteNVR** under **Settings → Devices & services → Add integration**. On Kubernetes use the internal address `http://nvr-litenvr.cameras.svc.cluster.local:8080`; outside the cluster use `http://nvr.aries.lan.net`. Authenticate with an access token (or the LiteNVR username and password); do not append `/api`.

It creates an alarm panel, cameras with snapshots and MJPEG streaming, controls, state sensors and a snapshot button. See [the integration's full instructions](./custom_components/litenvr/README.md). LiteNVR also offers MQTT discovery; avoid enabling MQTT and the native integration at the same time, or you will get duplicate entities.

1. Set up the **MQTT** integration pointing at Mosquitto (Helm prints the address and how to read the password).
2. The devices show up on their own:

| Entity | Type | Agent DVR equivalent |
|---|---|---|
| Alarm | `alarm_control_panel` (arm away/home, disarm; `triggered` on motion) | Alarm panel |
| Camera | `camera` (an image every 60 s, or 5 s during motion) | Camera |
| Enabled | `switch` | Turn the camera on/off |
| Recording | `switch` | `start_recording` / `stop_recording` |
| Motion detection | `switch` | Turn detection on/off |
| Alerts | `switch` | `enable_alerts` / `disable_alerts` |
| Take photo | `button` | `snapshot` |
| Motion, Recording, Connected | `binary_sensor` | — |

For live video on a dashboard, use the **MJPEG IP Camera** integration:

- MJPEG URL: `http://litenvr.cameras.svc.cluster.local:8080/api/cameras/sala/live.mjpg`
- Still image URL: `.../api/cameras/sala/snapshot.jpg`
- The LiteNVR username and password.

Example automation (notify your phone when the alarm triggers):

```yaml
automation:
  - alias: Alarm triggered
    trigger:
      - platform: state
        entity_id: alarm_control_panel.litenvr_alarme
        to: triggered
    action:
      - service: notify.mobile_app_your_phone
        data:
          message: Motion while the alarm is armed!
          data:
            image: /api/camera_proxy/camera.sala
```

The exact entity names appear under Settings > Devices.

## API

- Swagger UI: `http://<server>:8080/docs` (loads Swagger UI from the internet, from jsDelivr)
- Specification: `openapi.yaml` (also at `/openapi.yaml`)
- Commands (POST/PUT) require `Content-Type: application/json`, which blocks attacks coming from other sites through the browser.

```bash
curl -u admin:PASSWORD -H 'Content-Type: application/json' -X POST -d '{"on":true}' \
  http://localhost:8080/api/cameras/sala/record
curl -u admin:PASSWORD 'http://localhost:8080/api/backup?secrets=1' -o backup.json
```

## Publishing to GitHub (ghcr.io)

The workflow `.github/workflows/release.yml`:

- on PRs and on `main`: builds the frontend and runs `go vet`, `go test` and the build;
- on `main`: publishes `ghcr.io/<owner>/litenvr:main`;
- on a `v*.*.*` tag: publishes the image for amd64 and arm64 (`:0.2.0`, `:0.2`, `:latest`).

```bash
git tag v0.2.0 && git push origin v0.2.0
```

GitHub Actions only builds and publishes the container image. Deploy the Helm chart by hand from this repository, for example on the Aries cluster:

```bash
helm upgrade --install nvr ./charts/litenvr \
  --namespace cameras --create-namespace \
  -f deploy/values-aries.yaml \
  --set image.repository=ghcr.io/thiagodemoura/litenvr \
  --set image.tag=main \
  --wait --timeout 5m --atomic
```

Replace `main` with the tag you want (for example `0.2.0`) when installing a release. If the GHCR package is private, configure an `imagePullSecret` in the cluster.

Run `go mod tidy` once and commit `go.sum` for reproducible builds.

## Development

```bash
cd backend
./litenvr -config ../config.json             # backend on :8080
cd ../frontend && npm run dev                # Vite on :5173, with /api pointing at :8080

cd ../backend
go test ./...                             # tests (credentials, database, detector, validation)
```

## Known limitations

- The live view is MJPEG (simple and compatible, but it uses more bandwidth than H.264/WebRTC).
- Motion detection works by image difference, with no AI. Tune the sensitivity per camera under Manage > Advanced settings.
- The file being recorded when power fails abruptly (power loss, OOM kill) is lost. On a normal shutdown (SIGTERM, including on Kubernetes) the MP4 is closed correctly.
- ONVIF multicast discovery does not cross the Kubernetes pod network without `hostNetwork`. The port 554 scan and manual IP entry work.
- On Windows, building needs a C compiler (MinGW) because of SQLite.

## Layout

```
backend/main.go          configuration, flags, startup
backend/camera.go        recording (FFmpeg segment), analysis, motion, live view
backend/registry.go      running cameras, kept in sync with the database
backend/store.go         SQLite (cameras, controls, settings)
backend/storage.go       retention, "motion only" mode, disk limit
backend/alarm.go         alarm panel
backend/mqtt.go          minimal MQTT client + Home Assistant discovery
backend/discovery.go     WS-Discovery, scan, ONVIF, URL test
backend/web.go           REST API, backup, embedded frontend
backend/openapi.yaml     OpenAPI 3.0 specification
frontend/        React + Vite + TypeScript
charts/litenvr/  Helm chart (LiteNVR + Mosquitto)
deploy/          restricted account (RBAC), kubeconfig generator and cluster values
.github/         release (image + chart) and cluster deploy
```

## People and animal detection (optional)

Set `detector.enabled=true` (chart) or `"detector": {"url": "http://host:8000"}` (config.json), then choose
per camera on the Settings screen: **Label** marks motion events with what was seen; **Only matches** also
deletes motion clips where no person or animal was found (motion-mode cameras). A clip is kept whenever the
detector did not answer. A missed detection in "Only matches" loses that clip, so try "Label" first.
The service is in `detector/` (YOLOX-Tiny, Apache 2.0).
