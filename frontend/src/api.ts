// LiteNVR API client (same types as openapi.yaml).

export type AlarmState = 'disarmed' | 'armed_away' | 'armed_home' | 'triggered'
export type Flag = 'enabled' | 'record' | 'motion_detection' | 'alerts'

export interface CameraStatus {
  name: string
  title: string
  record_mode: 'motion' | 'continuous'
  enabled: boolean
  record_enabled: boolean
  motion_enabled: boolean
  alerts_enabled: boolean
  online: boolean
  recording: boolean
  motion: boolean
  last_motion?: string
  error?: string
  removable: boolean
}

export interface MotionConfig {
  threshold_pct?: number
  pixel_diff?: number
  hold_seconds?: number
  pre_seconds?: number
  post_seconds?: number
}

export interface CameraInput {
  name?: string
  title: string
  record_url: string
  sub_url: string
  username: string
  password: string
  record_mode: 'motion' | 'continuous'
  storage_path: string
  audio?: boolean
  live_fps?: number
  live_width?: number
  motion?: MotionConfig
}

export interface CameraView extends Omit<CameraInput, 'password'> {
  name: string
  source: 'ui' | 'config'
  enabled: boolean
  record_enabled: boolean
  motion_enabled: boolean
  alerts_enabled: boolean
  has_password: boolean
  dir: string
  status?: CameraStatus
}

export interface Segment { file: string; start: string; end: string; size: number; recording: boolean; motion: boolean }
export interface MotionEvent { start: string; end: string; kind: 'motion' | 'no_analysis'; peak?: number; detection?: string; labels?: string[] }
export interface FoundDevice { ip: string; ports: number[]; onvif?: string; name?: string; model?: string; configured?: string }
export interface StreamCandidate { label: string; url: string; source: 'onvif' | 'model' | 'manual'; width?: number; height?: number; codec?: string }
export interface StreamsResult { manufacturer?: string; model?: string; onvif_error?: string; streams: StreamCandidate[] }
export interface TestResult { ok: boolean; error?: string; codec?: string; width?: number; height?: number; image?: string }
export interface Info {
  version: string; commit: string; data_dir: string; recordings_dir: string; db_path: string; record_default: boolean
  retention_days: number; max_disk_gb: number; mqtt: boolean; auth: boolean
}

export interface DetectSettings {
  mode: 'off' | 'label' | 'filter'; objects: string[]; min_confidence: number; alarm_only_on_match: boolean
}
export interface Settings {
  detector_available: boolean; detect: DetectSettings
  default_days: number; config_days: number; max_days: number
  cleanup_cron: string; interval_seconds: number; next_run?: string
  cameras: { name: string; title: string; days: number; detect: DetectSettings | null }[]
}
export interface SettingsUpdate { default_days?: number; cleanup_cron?: string; cameras?: Record<string, number>
  detect?: DetectSettings; camera_detect?: Record<string, DetectSettings | null> }

export interface AuthMe { method: 'admin' | 'google' | 'token' | 'none'; email: string; session: 'true' | 'false' }
export interface TokenInfo {
  id: number; name: string; prefix: string; created_by: string
  created_at: string; expires_at: string | null; last_used_at: string | null
}

export interface PathHealth { path: string; ok: boolean; error?: string }
export interface StorageCheck { recordings: PathHealth; database: PathHealth; cameras: (PathHealth & { camera: string })[] }

export const UNAUTHORIZED_EVENT = 'litenvr:unauthorized'

// quiet: a 401 here is a normal answer (e.g. wrong password), not a "lost session".
async function req<T>(method: string, url: string, body?: unknown, quiet = false): Promise<T> {
  // Every command carries a JSON Content-Type (the server requires it, against CSRF), even a DELETE with no body.
  const r = await fetch(url, {
    method,
    headers: method !== 'GET' ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  if (r.status === 401 && !quiet) window.dispatchEvent(new Event(UNAUTHORIZED_EVENT))
  if (!r.ok) {
    const j = await r.json().catch(() => ({}))
    throw new Error(j.error || `${r.status} ${r.statusText}`)
  }
  if (r.status === 204) return undefined as T
  return r.json()
}

const enc = encodeURIComponent

export const api = {
  status: () => req<{ alarm: AlarmState; cameras: CameraStatus[] }>('GET', 'api/status'),
  info: () => req<Info>('GET', 'api/info'),
  checkStorage: () => req<StorageCheck>('POST', 'api/info/check', {}),
  settings: () => req<Settings>('GET', 'api/settings'),
  saveSettings: (s: SettingsUpdate) => req<Settings>('PUT', 'api/settings', s),
  alarm: (command: 'ARM_AWAY' | 'ARM_HOME' | 'DISARM') => req<{ alarm: AlarmState }>('POST', 'api/alarm', { command }),
  setFlag: (name: string, flag: Flag, on: boolean) => req<CameraStatus>('POST', `api/cameras/${enc(name)}/${flag}`, { on }),
  snapshot: (name: string) => req<{ file: string; url: string }>('POST', `api/cameras/${enc(name)}/snapshot`, {}),
  cameras: () => req<CameraView[]>('GET', 'api/cameras'),
  camera: (name: string) => req<CameraView>('GET', `api/cameras/${enc(name)}/config`),
  addCamera: (c: CameraInput) => req<CameraStatus>('POST', 'api/cameras', c),
  updateCamera: (name: string, c: CameraInput) => req<CameraView>('PUT', `api/cameras/${enc(name)}`, c),
  removeCamera: (name: string) => req<void>('DELETE', `api/cameras/${enc(name)}`),
  recordings: (name: string, date: string) => req<Segment[]>('GET', `api/cameras/${enc(name)}/recordings?date=${date}`),
  deleteRecording: (name: string, file: string) => req<void>('DELETE', `api/cameras/${enc(name)}/recordings/${enc(file)}`),
  events: (name: string, date: string) => req<MotionEvent[]>('GET', `api/cameras/${enc(name)}/events?date=${date}`),
  snapshots: (name: string, date: string) => req<string[]>('GET', `api/cameras/${enc(name)}/snapshots?date=${date}`),
  discoveryDefaults: () => req<{ subnet: string }>('GET', 'api/discovery/defaults'),
  scan: (subnet: string) => req<{ subnet: string; devices: FoundDevice[] }>('POST', 'api/discovery/scan', { subnet }),
  streams: (b: { ip: string; onvif: string; user: string; password: string }) => req<StreamsResult>('POST', 'api/discovery/streams', b),
  test: (url: string) => req<TestResult>('POST', 'api/discovery/test', { url }),
  me: () => req<AuthMe>('GET', 'api/auth/me'),
  methods: () => req<{ google: boolean }>('GET', 'auth/methods'),
  adminLogin: (user: string, password: string) => req<void>('POST', 'auth/admin', { user, password }, true),
  logout: () => req<void>('POST', 'auth/logout', {}),
  tokens: () => req<TokenInfo[]>('GET', 'api/tokens'),
  createToken: (name: string, expiresInDays?: number) =>
    req<TokenInfo & { token: string }>('POST', 'api/tokens', { name, expires_in_days: expiresInDays }),
  deleteToken: (id: number) => req<void>('DELETE', `api/tokens/${id}`),
  restore: (data: unknown, mode: 'merge' | 'replace') => req<Record<string, number>>('POST', `api/restore?mode=${mode}`, data),
}

export const liveUrl = (name: string) => `api/cameras/${enc(name)}/live.mjpg`
export const mediaUrl = (name: string, file: string) =>
  file.endsWith('.jpg') ? `media/${enc(name)}/snapshots/${file}` : `media/${enc(name)}/${file}`

export const maskUrl = (u: string) => u.replace(/(:\/\/[^:/@]+:)[^@]*@/, '$1***@')
export const fmtTime = (t: string, locale = 'pt-BR') => new Date(t).toLocaleTimeString(locale)
export const fmtDur = (a: string, b: string) => {
  const s = Math.max(0, Math.round((new Date(b).getTime() - new Date(a).getTime()) / 1000))
  return s >= 60 ? `${Math.floor(s / 60)} min ${s % 60} s` : `${s} s`
}
export const today = () => {
  const d = new Date()
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}
export const slug = (s: string) =>
  s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 32)
