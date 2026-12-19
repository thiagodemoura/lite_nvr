import { useState } from 'react'
import { api, CameraStatus, Flag, fmtTime, liveUrl, mediaUrl } from '../api'
import type { Live } from '../App'

const FLAGS: [Flag, string, keyof CameraStatus][] = [
  ['enabled', 'Ligada', 'enabled'],
  ['record', 'Gravação', 'record_enabled'],
  ['motion_detection', 'Detecção', 'motion_enabled'],
  ['alerts', 'Alertas', 'alerts_enabled'],
]

export function Toggles({ cam, onChange }: { cam: CameraStatus; onChange: () => void }) {
  const [busy, setBusy] = useState<Flag | null>(null)
  const toggle = async (flag: Flag, on: boolean) => {
    setBusy(flag)
    try { await api.setFlag(cam.name, flag, on) } finally { setBusy(null); onChange() }
  }
  return (
    <div className="toggles">
      {FLAGS.map(([flag, label, field]) => {
        const on = !!cam[field]
        return (
          <button key={flag} className={'tg' + (on ? ' on' : '')} disabled={busy === flag}
            title={on ? 'Clique para desligar' : 'Clique para ligar'} onClick={() => toggle(flag, !on)}>
            <i />{label}
          </button>
        )
      })}
    </div>
  )
}

function CameraCard({ cam, refresh }: { cam: CameraStatus; refresh: () => void }) {
  const showLive = cam.enabled && cam.online
  const [msg, setMsg] = useState('')
  const photo = async () => {
    try {
      const r = await api.snapshot(cam.name)
      window.open(mediaUrl(cam.name, r.file), '_blank')
    } catch (e) { setMsg((e as Error).message) }
  }
  return (
    <div className={'cam' + (cam.motion ? ' motion' : '')}>
      <div className="view">
        {/* uma conexão MJPEG por cartão; a chave muda quando a câmera volta, para reconectar */}
        {showLive ? <img src={liveUrl(cam.name) + '?v=' + Number(cam.online)} alt={cam.title} />
          : <span>{cam.enabled ? 'Sem conexão' : 'Câmera desligada'}</span>}
        <div className="badges">
          {cam.recording && <span className="badge rec">● REC</span>}
          {cam.motion && <span className="badge mov">MOVIMENTO</span>}
          {!cam.record_enabled && <span className="badge off">sem gravação</span>}
        </div>
      </div>
      <div className="info">
        <div className="title">
          <b>{cam.title}</b>
          <span className="muted">{cam.last_motion ? 'último movimento ' + fmtTime(cam.last_motion) : ''}</span>
        </div>
        {cam.error && <div className="err">{cam.error}</div>}
        {msg && <div className="err">{msg}</div>}
        <Toggles cam={cam} onChange={refresh} />
        <div className="actions">
          <button onClick={photo}>Tirar foto</button>
          <a href={'#/camera/' + encodeURIComponent(cam.name)}><button>Gravações e eventos</button></a>
          {cam.removable && <a href={'#/gerenciar/' + encodeURIComponent(cam.name)}><button>Editar</button></a>}
        </div>
      </div>
    </div>
  )
}

export function CamerasPage({ live }: { live: Live }) {
  if (live.alarm !== null && live.cameras.length === 0) {
    return (
      <div className="page">
        <div className="card empty">
          <p>Nenhuma câmera cadastrada ainda.</p>
          <a href="#/descobrir"><button className="primary">Procurar câmeras na rede</button></a>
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
