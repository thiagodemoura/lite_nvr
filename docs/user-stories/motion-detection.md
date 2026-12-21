# Motion detection: user stories

**Epic:** make motion detection configurable per camera, with simple selectable detectors, user-drawn detection areas, and support for the motion events the camera itself reports over ONVIF.

**Status:** proposed, not scheduled. Comes after the recording requirements (formats, modes, schedule), because "record on detection" consumes these events.

## Where we are today (so the stories start from facts)
- One detector, always the same: LiteNVR reads small grayscale frames (80×45) from the camera's secondary stream and compares each with a slowly updating background. Whole frame, no areas.
- Per-camera tuning exists in the config (`motion.threshold_pct` 1.0, `motion.pixel_diff` 25, `motion.hold_seconds` 15, `motion.pre_seconds` 10, `motion.post_seconds` 15) but the UI does not offer a live way to tune it.
- Two consecutive frames above the threshold start an event; a sudden change of more than 50% of the frame counts as a lighting change (light switch, infrared) and is ignored.
- An event is `{start, end, kind: "motion" | "no_analysis", peak}`. `no_analysis` marks the time motion detection was off or the stream was down.
- ONVIF is used only for discovery and for reading stream profiles. Events from the camera are not used.

## Actors
- **Owner**: installs and tunes the cameras in the UI. Not an engineer.
- **Home Assistant user**: uses the alarm panel, sensors and notifications the integration exposes.

---

## A. Simple detectors

### US-A1: Choose the detector per camera
*As an owner, I want to pick how motion is detected for each camera, so that I can use the cheapest or most reliable method for that camera.*
- The camera form offers: **Pixel difference** (today's behavior), **Camera events (ONVIF)**, and **Off**. Default for existing cameras: Pixel difference.
- Changing it takes effect without restarting LiteNVR and without losing the camera's other settings.
- With **Off**, the timeline shows the period as `no_analysis`, exactly as today when detection is disabled.
- The API and `openapi.yaml` expose the choice (e.g. `motion.detector`), with typed UI text in both languages.

### US-A2: Tune sensitivity while watching the result
*As an owner, I want to see the motion level live while I change the sensitivity, so that I can tune it in one sitting instead of by trial and error over days.*
- A screen shows the live image and a bar with the current changed-area percentage, the threshold line, and whether motion is currently detected.
- Changing threshold, pixel difference or hold time updates the preview immediately; saving applies it to the running camera.
- A "restore defaults" action exists.

### US-A3: Understand why an event happened
*As an owner, I want each motion event to say what triggered it, so that I can trust or fix the detector.*
- Each event carries the detector that produced it (`pixel` or `onvif`), its peak level and, when areas are used, the area names (see US-B4).
- The event list and the timeline tooltip show them.

### US-A4: Ignore sudden lighting changes visibly
*As an owner, I want lights switching on/off and infrared mode changes not to count as motion, and I want to see when that happened, so that I do not get false alarms and do not wonder why nothing was recorded.*
- The current rule (more than 50% of the frame changes at once) stays the default and becomes a documented setting.
- When it fires, the live preview (US-A2) shows "lighting change ignored" for a few seconds.

---

## B. Configurable areas

### US-B1: Draw detection areas on a snapshot
*As an owner, I want to draw the parts of the image where motion matters, so that a moving tree or the neighbor's street does not trigger my recordings.*
- The camera screen shows the current snapshot; the owner draws one or more shapes on it (rectangles at minimum; polygons are open question Q1).
- Areas are stored in normalized coordinates (0–1), so they survive a change of stream resolution.
- With at least one **include** area, only changes inside include areas count. With none, the whole frame counts, as today.
- Areas can be renamed, edited and deleted; the saved areas are applied to the running camera.

### US-B2: Exclude areas
*As an owner, I want to mark areas to ignore, so that the camera's burned-in clock, a tree or a flag never count as motion.*
- **Exclude** areas override include areas where they overlap.
- Pixels inside an exclude area are removed from both the changed count and the total used to compute the percentage.

### US-B3: Sensitivity per area
*As an owner, I want a different sensitivity for each area, so that a doorway is very sensitive and a garden is not.*
- Each area has its own threshold (percent of the area that must change); it defaults to the camera's threshold.
- An event starts when any include area passes its own threshold for two consecutive frames (same rule as today).

### US-B4: Events say which areas triggered
*As an owner, I want to know where in the image the motion happened, so that I can find the relevant recordings quickly.*
- Events list the areas that triggered them. The timeline and the event list can be filtered by area.

### US-B5: Alert only for chosen areas
*As an owner, I want the armed alarm to react only to some areas, so that movement near the gate triggers it but movement on the lawn only gets recorded.*
- Each include area has an "alerts" switch. The alarm triggers when an armed system sees motion in an area with alerts on. Recording on detection still uses all include areas.
- Existing cameras keep today's behavior: motion anywhere triggers the alarm if the camera's alerts are on.

### US-B6: Areas in Home Assistant
*As a Home Assistant user, I want a motion sensor per area, so that I can build automations like "motion at the gate after 22:00".*
- When areas exist, MQTT discovery publishes one binary sensor per area besides the camera's own motion sensor; removing an area removes its entity.

---

## C. ONVIF motion events

### US-C1: Use the camera's own motion detection
*As an owner, I want LiteNVR to use the motion events my camera reports over ONVIF, so that detection costs no CPU in LiteNVR and uses the camera's better detector.*
- With the detector set to ONVIF, LiteNVR subscribes to the camera's events (pull-point or notify subscription, whichever the camera supports) using the ONVIF address and credentials already known from discovery or the camera form.
- A motion-start event opens an LiteNVR motion event; motion-end (or the hold time without a new event) closes it.
- No frames are analyzed for motion in this mode, so the secondary stream is only used for the live view.

### US-C2: Check that the camera supports it
*As an owner, I want a "test events" button before I switch a camera to ONVIF events, so that I do not lose detection by choosing something the camera cannot do.*
- The test connects, lists the available event topics, waits a short time, and reports "motion events supported" / "not supported" / "could not connect", with the reason.

### US-C3: Keep working when the subscription breaks
*As an owner, I want detection to keep working when the camera drops the subscription or reboots.*
- The subscription is renewed before it expires and re-created after errors, with a growing delay.
- While the subscription is down the camera status shows it; the timeline shows `no_analysis` for that period unless the fallback in US-C4 is on.

### US-C4: Fall back to pixel difference
*As an owner, I want an optional fallback to pixel detection when ONVIF events are unavailable, so that a flaky camera still records motion.*
- A per-camera switch "fall back to pixel difference". It starts after the subscription has been down for a configurable time and stops when the subscription is back.
- Events produced by the fallback are marked as such (US-A3).

### US-C5: ONVIF events behave like any other motion
*As an owner, I want ONVIF events to drive recording, the alarm and Home Assistant exactly like pixel events, so that nothing else has to change when I switch detector.*
- Pre/post margins, "record on detection", the alarm, MQTT state, the timeline and event retention all treat the event the same way; only the detector name differs.
- Camera-side areas (if the camera reports them) are shown as event details; LiteNVR's own areas (section B) do not apply to ONVIF events, and the screen says so (open question Q3).

---

## Out of scope
- Vehicle classification. (People and animals: see `docs/superpowers/specs/2026-12-21-object-detection-design.md`.)
- Non-ONVIF vendor event APIs.
- Changing recording formats or the recording schedule (separate requirements).

## Definition of done (every story)
- Backend tests for the new rules; HTTP tests for the new API fields; the frozen route table and `openapi.yaml` updated together.
- UI text only through the typed i18n keys, Portuguese and English.
- Existing cameras behave exactly as before after the upgrade (no migration surprises).
- Home Assistant integration and README updated where a story changes what the user sees.

## Open questions
- **Q1:** rectangles only, or free polygons? (Rectangles are much cheaper to build and cover most cases.)
- **Q2:** maximum number of areas per camera?
- **Q3:** when ONVIF is the detector, should LiteNVR's own areas still filter events using the box the camera reports, or are areas ignored?
- **Q4:** should pixel analysis keep running in the background while ONVIF is selected, to show a comparison during tuning?
- **Q5:** the defaults for margins are 10 s before and 15 s after today; the recording requirements asked for 5 s and 10 s. Which one applies to the detection event?
