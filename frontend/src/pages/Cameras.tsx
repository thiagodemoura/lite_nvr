import { useState } from 'react'
import { api, CameraStatus, Flag, fmtTime, liveUrl, mediaUrl } from '../api'
import type { Live } from '../App'
import { useI18n } from '../i18n'
import { NowStamp } from '../components/NowStamp'

export function Toggles({ cam, onChange }: { cam: CameraStatus; onChange: () => void }) {
  const { t } = useI18n()
  const flags: [Flag, string, keyof CameraStatus][] = [
    ['enabled', t('cameras.enabled'), 'enabled'],
    ['record', t('common.recording'), 'record_enabled'],
    ['motion_detection', t('cameras.detection'), 'motion_enabled'],
    ['alerts', t('cameras.alerts'), 'alerts_enabled'],
  ]
  const [busy, setBusy] = useState<Flag | null>(null)
  const toggle = async (flag: Flag, on: boolean) => {
    setBusy(flag)
    try { await api.setFlag(cam.name, flag, on) } finally { setBusy(null); onChange() }
  }
  return (
    <div className="toggles">
      {flags.map(([flag, label, field]) => {
        const on = !!cam[field]
        return (
          <button key={flag} className={'tg' + (on ? ' on' : '')} disabled={busy === flag}
            title={on ? t('cameras.clickToDisable') : t('cameras.clickToEnable')} onClick={() => toggle(flag, !on)}>
            <i />{label}
          </button>
        )
      })}
    </div>
  )
}

function CameraCard({ cam, refresh }: { cam: CameraStatus; refresh: () => void }) {
  const { t, locale } = useI18n()
  const showLive = cam.enabled && cam.online
  const [msg, setMsg] = useState('')
  const [removing, setRemoving] = useState(false)
  const photo = async () => {
    try {
      const r = await api.snapshot(cam.name)
      window.open(mediaUrl(cam.name, r.file), '_blank')
    } catch (e) { setMsg((e as Error).message) }
  }
  const remove = async () => {
    if (!confirm(t('cameras.removeThisCameraFromThe'))) return
    setRemoving(true)
    try {
      await api.removeCamera(cam.name)
      refresh()
    } catch (e) {
      setMsg((e as Error).message)
      setRemoving(false)
    }
  }
  return (
    <div className={'cam' + (cam.motion ? ' motion' : '')}>
      <div className="view">
        {/* one MJPEG connection per card; the key changes when the camera comes back, to reconnect */}
        {showLive ? <img src={liveUrl(cam.name) + '?v=' + Number(cam.online)} alt={cam.title} />
          : <span>{cam.enabled ? t('cameras.offline') : t('cameras.cameraDisabled')}</span>}
        {showLive && <NowStamp />}
        <div className="badges">
          {cam.recording && <span className="badge rec">● REC</span>}
          {cam.motion && <span className="badge mov">{t('cameras.motion')}</span>}
          {!cam.record_enabled && <span className="badge off">{t('cameras.notRecording')}</span>}
        </div>
      </div>
      <div className="info">
        <div className="title">
          <b>{cam.title}</b>
          <span className="muted">{cam.last_motion ? t('cameras.lastMotionTime', { time: fmtTime(cam.last_motion, locale) }) : ''}</span>
        </div>
        {cam.error && <div className="err">{cam.error}</div>}
        {msg && <div className="err">{msg}</div>}
        <Toggles cam={cam} onChange={refresh} />
        <div className="actions">
          <button onClick={photo}>{t('cameras.takeSnapshot')}</button>
          <a href={'#/camera/' + encodeURIComponent(cam.name)}><button>{t('cameras.recordingsEvents')}</button></a>
          {cam.removable && (
            <>
              <a href={'#/gerenciar/' + encodeURIComponent(cam.name)}><button>{t('common.edit')}</button></a>
              <button className="danger" disabled={removing} onClick={remove}>{t('common.remove')}</button>
            </>
          )}
        </div>
      </div>
    </div>
  )
}

export function CamerasPage({ live }: { live: Live }) {
  const { t } = useI18n()
  if (live.alarm !== null && live.cameras.length === 0) {
    return (
      <div className="page">
        <div className="card empty">
          <p>{t('cameras.noCamerasHaveBeenAdded')}</p>
          <a href="#/descobrir"><button className="primary">{t('cameras.discoverCamerasOnTheNetwork')}</button></a>
        </div>
      </div>
    )
  }
  return (
    <div className="page">
      <div className="grid">
        {live.cameras.map(c => <CameraCard key={c.name} cam={c} refresh={live.refresh} />)}
      </div>
    </div>
  )
}
