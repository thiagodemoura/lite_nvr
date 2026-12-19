import { useEffect, useState } from 'react'
import { api, AlarmState, CameraStatus } from './api'
import { CamerasPage } from './pages/Cameras'
import { HistoryPage } from './pages/History'
import { DiscoverPage } from './pages/Discover'
import { ManagePage } from './pages/Manage'
import { EditPage } from './pages/Edit'
import { BackupPage } from './pages/Backup'

// Rotas por hash (#/descobrir), para funcionar em qualquer caminho sem
// configuração extra no servidor ou no ingress.
function useHash() {
  const [hash, setHash] = useState(location.hash.slice(1) || '/')
  useEffect(() => {
    const on = () => setHash(location.hash.slice(1) || '/')
    window.addEventListener('hashchange', on)
    return () => window.removeEventListener('hashchange', on)
  }, [])
  return hash
}

export const go = (path: string) => { location.hash = path }

const ALARM_LABEL: Record<AlarmState, string> = {
  disarmed: 'Desarmado', armed_away: 'Armado (fora)', armed_home: 'Armado (em casa)', triggered: 'DISPARADO',
}

export interface Live { alarm: AlarmState | null; cameras: CameraStatus[]; refresh: () => void; offline: boolean }

// Estado ao vivo compartilhado: atualiza a cada 2 s.
function useLive(): Live {
  const [alarm, setAlarm] = useState<AlarmState | null>(null)
  const [cameras, setCameras] = useState<CameraStatus[]>([])
  const [offline, setOffline] = useState(false)
  const refresh = () =>
    api.status().then(s => { setAlarm(s.alarm); setCameras(s.cameras); setOffline(false) }).catch(() => setOffline(true))
  useEffect(() => {
    refresh()
    const t = setInterval(refresh, 2000)
    return () => clearInterval(t)
  }, [])
  return { alarm, cameras, refresh, offline }
}

export function App() {
  const hash = useHash()
  const live = useLive()
  const [path, query] = hash.split('?')
  const parts = path.split('/').filter(Boolean)

  let page
  if (parts[0] === 'camera' && parts[1]) page = <HistoryPage name={decodeURIComponent(parts[1])} live={live} query={query} />
  else if (parts[0] === 'descobrir') page = <DiscoverPage onSaved={live.refresh} />
  else if (parts[0] === 'gerenciar' && parts[1]) page = <EditPage name={decodeURIComponent(parts[1])} onSaved={live.refresh} />
  else if (parts[0] === 'gerenciar') page = <ManagePage live={live} />
  else if (parts[0] === 'backup') page = <BackupPage onRestored={live.refresh} />
  else page = <CamerasPage live={live} />

  const tab = parts[0] || ''
  const link = (to: string, label: string, match: string[]) => (
    <a href={'#/' + to} className={match.includes(tab) ? 'on' : ''}>{label}</a>
  )

  return (
    <>
      <header className="top">
        <span className="brand"><i />LiteNVR</span>
        <nav className="nav">
          {link('', 'Câmeras', ['', 'camera'])}
          {link('descobrir', 'Procurar', ['descobrir'])}
          {link('gerenciar', 'Gerenciar', ['gerenciar'])}
          {link('backup', 'Backup e sistema', ['backup'])}
          <a href="docs" target="_blank" rel="noreferrer">API ↗</a>
        </nav>
        <div className="alarm">
          <span className="muted">Alarme</span>
          <span className={'pill ' + (live.alarm ?? '')}>{live.alarm ? ALARM_LABEL[live.alarm] : '…'}</span>
          <button onClick={() => api.alarm('ARM_AWAY').then(live.refresh)}>Armar (fora)</button>
          <button onClick={() => api.alarm('ARM_HOME').then(live.refresh)}>Armar (em casa)</button>
          <button onClick={() => api.alarm('DISARM').then(live.refresh)}>Desarmar</button>
        </div>
      </header>
      {live.offline && <div className="page"><div className="msg bad">Sem conexão com o LiteNVR. Tentando de novo…</div></div>}
      {page}
    </>
  )
}
