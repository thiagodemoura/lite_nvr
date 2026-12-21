# People and animal detection

Status: proposed, waiting for approval.

## Intent
Know whether motion was caused by a person or an animal, and optionally keep only those recordings.
Both classes are needed, and the behaviour must be configurable.

## Goals
- Per camera: what to look for (person, animal), and what to do with the answer.
- Matched events are labelled in the camera's history.
- A camera that nobody configures behaves exactly as today.

## Non-goals (first version)
Vehicles, face recognition, Home Assistant person/animal sensors, the camera's own AI over ONVIF,
training a model, GPU or Coral support.

## Anti-goals
- Losing footage because the detector was down, slow or not finished.
- Detection starving the recorder of CPU.

## Approaches
| Approach | Trade-off |
|---|---|
| **A. Separate detector service (chosen)** | Optional, replaceable, its own CPU limit. A second image to build. |
| B. Model inside the Go binary (ONNX Runtime) | One process, but needs native libraries, which conflicts with the static musl build, and a fault or CPU spike hits recording. |
| C. Frigate | Nothing to build, but it replaces or duplicates LiteNVR. |
| Camera's own AI over ONVIF | No server CPU, but rarely detects animals and depends on each camera model. |

A is chosen because it covers animals and cannot take the recorder down with it.

## Behaviour
Recording does not change: motion-mode cameras already record continuously and the cleanup deletes clips
without an event. Detection adds a label to each motion event; "keep only matches" makes the cleanup use it.

1. Pixel motion starts an event, as today.
2. While it lasts, one live frame (the 640 px JPEG already produced) goes to the detector every 2 s,
   until something wanted is found or 10 frames were sent. One request in flight per camera;
   frames are skipped while busy.
3. The event is stored with its result: the labels found, "nothing found", or "not checked".

Detection is attached to motion events, not to the pixel detector, so a future ONVIF detector gets it too.

## Settings
Per camera, with a default for all cameras (same rule as retention), on the Settings screen:

| Setting | Values | Default |
|---|---|---|
| Mode | **Off** / **Label** (keep every motion clip, add labels) / **Only matches** | Off |
| Look for | person, animal | both |
| Minimum confidence | 1–100 % | 50 % |
| Alarm only on matches | yes / no | no |

- "Animal" = the COCO classes bird, cat, dog, horse, sheep, cow, elephant, bear, zebra, giraffe.
- "Only matches" affects cameras that record on motion only. Cameras that record always just get labels.
- Alarm only on matches delays the alarm until a frame is classified. If the detector fails, the alarm
  triggers on motion as today.

## The keep rule
In "Only matches", a clip is deleted only when every event overlapping it was checked and found nothing wanted
(or no event overlaps it, as today). It is kept when any overlapping event:
matched, is still being checked, had a detector error or timeout, is a `no_analysis` period,
or was recorded before this feature.

An event counts as "nothing found" only if at least two frames were answered without error.

## Detector service
- Python, ONNX Runtime, YOLOX-Tiny (Apache 2.0, trained on COCO). Model file fetched at image build
  and checked against a pinned SHA-256.
- `POST /v1/vision/detection` (multipart field `image`) returns
  `{"success": true, "predictions": [{"label", "confidence", "x_min", "y_min", "x_max", "y_max"}]}`.
  This follows the DeepStack shape so another server could be swapped in; that compatibility is untested.
- `GET /healthz`.
- Helm: `detector.enabled` (default `false`), Deployment and Service, CPU and memory limits, `nodeSelector`.
  Starting limit: 1 CPU. Cluster-internal only.
- LiteNVR reads `detector.url` and a timeout from its configuration. Without a URL the settings are
  shown as unavailable.

## Order of work
1. Detector service alone, then **measure** time per frame and memory on `aires`. Stop and review if a frame
   takes more than about 1 s.
2. Detection and labels ("Label" mode).
3. "Only matches" and "Alarm only on matches".

Run "Label" for a few days before turning on "Only matches", to see what gets missed.

## Known limits
Night infrared, small or distant animals and fast movement across the frame will sometimes be missed.
A missed detection in "Only matches" deletes that clip.

## Tests
A fake detector (match, nothing, timeout, error); the keep rule for each case above; settings round-trip
and backup restore; detector endpoint with fixture images.

## Left to the builder
Code layout, the Python web framework, label styling in the history list. Update `openapi.yaml`, README and
`docs/user-stories/motion-detection.md` (classification is listed there as out of scope).
