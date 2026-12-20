import { useState } from 'react'
import { api, CameraInput, slug, TestResult } from '../api'
import { useI18n } from '../i18n'

// Takes the username and password out of the URL (they live in their own fields).
export function splitCreds(raw: string): { url: string; user: string; pass: string } {
  const m = raw.match(/^([a-z]+:\/\/)([^/@?#]+)@(.*)$/i)
  if (!m) return { url: raw, user: '', pass: '' }
  const [user, ...rest] = m[2].split(':')
  const dec = (s: string) => { try { return decodeURIComponent(s) } catch { return s } }
  return { url: m[1] + m[3], user: dec(user), pass: dec(rest.join(':')) }
}

const withCreds = (url: string, user: string, pass: string) => {
  if (!user && !pass) return url
  const i = url.indexOf('://')
  return i < 0 ? url : url.slice(0, i + 3) + encodeURIComponent(user) + ':' + encodeURIComponent(pass) + '@' + url.slice(i + 3)
}

export const emptyCamera: CameraInput = {
  title: '', record_url: '', sub_url: '', username: 'admin', password: '', record_mode: 'motion', storage_path: '',
}

interface Props {
  initial: CameraInput & { name?: string }
  isNew: boolean
  hasPassword?: boolean // editing: a password is already saved
  defaultDir?: string   // default folder (shown as a hint)
  submitLabel: string
  onSubmit: (c: CameraInput) => Promise<void>
}

export function CameraForm({ initial, isNew, hasPassword, defaultDir, submitLabel, onSubmit }: Props) {
  const { t } = useI18n()
  const [c, setC] = useState<CameraInput & { name?: string }>(initial)
  const [nameTouched, setNameTouched] = useState(!isNew)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [test, setTest] = useState<Record<string, TestResult | 'busy'>>({})
  const set = (k: keyof CameraInput | 'name', v: unknown) => setC(prev => ({ ...prev, [k]: v }))
  const setMotion = (k: string, v: string) =>
    setC(prev => ({ ...prev, motion: { ...prev.motion, [k]: v === '' ? undefined : Number(v) } }))

  const runTest = async (field: 'record_url' | 'sub_url') => {
    const url = c[field] || c.record_url
    if (!url) return
    if (!c.password && hasPassword) {
      setTest(current => ({ ...current, [field]: { ok: false, error: t('cameraForm.enterThePasswordToTest') } }))
      return
    }
    setTest(t => ({ ...t, [field]: 'busy' }))
    try {
      const r = await api.test(withCreds(url, c.username, c.password))
      setTest(t => ({ ...t, [field]: r }))
    } catch (e) {
      setTest(t => ({ ...t, [field]: { ok: false, error: (e as Error).message } }))
    }
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErr(''); setBusy(true)
    try {
      await onSubmit({ ...c, sub_url: c.sub_url || c.record_url })
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }

  const TestOut = ({ field }: { field: string }) => {
    const r = test[field]
    if (!r) return null
    if (r === 'busy') return <div className="muted"><span className="spin" />{t('common.connectingUpTo15Seconds')}</div>
    return r.ok
      ? <div><span className="ok">{t('common.working')}</span> <span className="muted">{r.width}×{r.height} {r.codec}</span><img className="thumb" src={r.image} alt="" /></div>
      : <div className="bad">{r.error}</div>
  }

  return (
    <form onSubmit={submit}>
      <div className="form">
        <label className="f">{t('cameraForm.displayName')}
          <input required value={c.title} placeholder="Sala" onChange={e => {
            set('title', e.target.value)
            if (!nameTouched) set('name', slug(e.target.value))
          }} />
        </label>
        <label className="f">{t('cameraForm.identifier')} {isNew ? t('cameraForm.aZ09And') : t('cameraForm.cannotBeChanged')}
          <input required disabled={!isNew} value={c.name ?? ''} pattern="[a-z0-9_-]{1,32}" placeholder="sala"
            onChange={e => { setNameTouched(true); set('name', e.target.value) }} />
        </label>
        <label className="f">{t('cameraForm.recordingMode')}
          <select value={c.record_mode} onChange={e => set('record_mode', e.target.value)}>
            <option value="motion">{t('cameraForm.onMotionOnly')}</option>
            <option value="continuous">{t('cameraForm.always')}</option>
          </select>
        </label>

        <label className="f full">{t('cameraForm.mainStreamRecording')}
          <div className="row">
            <input className="grow" required value={c.record_url} placeholder="rtsp://192.168.1.50:554/cam/realmonitor?channel=1&subtype=0"
              onChange={e => {
                const s = splitCreds(e.target.value)
                setC(prev => ({ ...prev, record_url: s.url, ...(s.user ? { username: s.user, password: s.pass } : {}) }))
              }} />
            <button type="button" onClick={() => runTest('record_url')}>{t('common.test')}</button>
          </div>
          <TestOut field="record_url" />
        </label>
        <label className="f full">{t('cameraForm.substreamLiveAndMotionBlank')}
          <div className="row">
            <input className="grow" value={c.sub_url} placeholder="rtsp://192.168.1.50:554/cam/realmonitor?channel=1&subtype=1"
              onChange={e => set('sub_url', splitCreds(e.target.value).url)} />
            <button type="button" onClick={() => runTest('sub_url')}>{t('common.test')}</button>
          </div>
          <TestOut field="sub_url" />
        </label>

        <label className="f">{t('common.username')}
          <input value={c.username} autoComplete="off" onChange={e => set('username', e.target.value)} />
        </label>
        <label className="f">{t('common.passwordAccessKey')}
          <input type="password" value={c.password} autoComplete="new-password"
            placeholder={hasPassword ? t('cameraForm.leaveBlankToKeepCurrent') : ''} onChange={e => set('password', e.target.value)} />
        </label>
        <label className="f">{t('cameraForm.recordingsFolderOptional')}
          <input value={c.storage_path} placeholder={defaultDir || '/data/<identificador>'}
            onChange={e => set('storage_path', e.target.value.trim())} />
        </label>
      </div>

      <details>
        <summary>{t('cameraForm.advancedSettings')}</summary>
        <div className="form">
          <label className="f">{t('cameraForm.sensitivityPercentageOfImageThat')}
            <input type="number" step="0.1" min="0.1" value={c.motion?.threshold_pct ?? ''} placeholder="1.0"
              onChange={e => setMotion('threshold_pct', e.target.value)} />
          </label>
          <label className="f">{t('cameraForm.secondsWithoutMotionBeforeEnding')}
            <input type="number" min="1" value={c.motion?.hold_seconds ?? ''} placeholder="15"
              onChange={e => setMotion('hold_seconds', e.target.value)} />
          </label>
          <label className="f">{t('cameraForm.prePostEventBufferS')}
            <div className="row">
              <input type="number" min="0" style={{ width: 90 }} value={c.motion?.pre_seconds ?? ''} placeholder="10"
                onChange={e => setMotion('pre_seconds', e.target.value)} />
              <input type="number" min="0" style={{ width: 90 }} value={c.motion?.post_seconds ?? ''} placeholder="15"
                onChange={e => setMotion('post_seconds', e.target.value)} />
            </div>
          </label>
          <label className="f">{t('cameraForm.liveFramesPerSecondWidth')}
            <div className="row">
              <input type="number" min="1" max="15" style={{ width: 90 }} value={c.live_fps ?? ''} placeholder="5"
                onChange={e => set('live_fps', e.target.value ? Number(e.target.value) : undefined)} />
              <input type="number" min="160" step="16" style={{ width: 90 }} value={c.live_width ?? ''} placeholder="640"
                onChange={e => set('live_width', e.target.value ? Number(e.target.value) : undefined)} />
            </div>
          </label>
          <label className="f" style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
            <input type="checkbox" checked={!!c.audio} onChange={e => set('audio', e.target.checked)} />
            {t('cameraForm.recordAudioConvertsToAac')}
          </label>
        </div>
      </details>

      {err && <div className="msg bad">{err}</div>}
      <div className="row" style={{ marginTop: 12 }}>
        <button className="primary" disabled={busy}>{busy && <span className="spin" />}{submitLabel}</button>
      </div>
    </form>
  )
}
