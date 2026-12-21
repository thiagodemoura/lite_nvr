# Retention settings screen and cron cleanup

**Intent:** change how long recordings are kept, and when cleanup runs, without redeploying.

**Goals**
- A "Settings" screen with a default retention (days) and an optional value per camera.
- A camera without its own value uses the default.
- The cleanup schedule is a cron expression, editable on the same screen.

**Non-goals:** cleaning folders of cameras removed before this change; a separate Kubernetes CronJob.

**Also:** a single finished recording can be deleted from the camera's page. Removing a camera deletes its
recordings, snapshots and event logs (only files LiteNVR names; a folder shared with another camera is kept).
Restoring a backup in "replace" mode, or dropping a camera from the configuration file, keeps the files.

**Approaches**
- *Cleaner inside LiteNVR (chosen):* it already has the database and the camera folders.
- *Kubernetes CronJob:* would duplicate the deletion rules and need the same volumes, and could not be edited in the UI.

**How**
- Values live in the `settings` table: `retention_days`, `retention_days:<camera>`, `cleanup_cron`.
  Not in the camera definition, so changing one does not restart a camera, and config-file cameras can have one too.
- Precedence: camera, then the saved default, then `retention_days` from the configuration.
- No cron saved: every `cleanup_seconds` (120), as before. A cleanup also runs 30 s after start.
- The disk limit and motion-only trimming run on the same schedule.
- `GET` / `PUT /api/settings`; absent fields are left as they are; 0 means "use the default".
