import { useEffect, useState } from 'react'
import { api, AlarmState, AuthMe, CameraStatus, Info, UNAUTHORIZED_EVENT } from './api'
import { LoginPage } from './components/LoginPage'
import { CamerasPage } from './pages/Cameras'
import { HistoryPage } from './pages/History'
import { DiscoverPage } from './pages/Discover'
import { ManagePage } from './pages/Manage'
import { EditPage } from './pages/Edit'
import { BackupPage } from './pages/Backup'
import { SettingsPage } from './pages/Settings'
import { useI18n, type TKey } from './i18n'
import { useLiveStore } from './store'

// Hash routes (#/descobrir), so it works under any path without extra
// configuration on the server or the ingress.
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

export interface Live { alarm: AlarmState | null; cameras: CameraStatus[]; refresh: () => void; offline: boolean }

// Shared live state: refreshes every 2 s.
function useLive(): Live {
  const { alarm, cameras, offline, refresh } = useLiveStore()
  useEffect(() => {
    refresh()
    const t = setInterval(refresh, 2000)
    return () => clearInterval(t)
  }, [])
  return { alarm, cameras, refresh, offline }
}

function Main({ me, onLogout }: { me: AuthMe; onLogout: () => void }) {
  const { language, setLanguage, t } = useI18n()
  const hash = useHash()
  const live = useLive()
  const [info, setInfo] = useState<Info | null>(null)
  useEffect(() => { api.info().then(setInfo).catch(() => {}) }, [])
  const [path, query] = hash.split('?')
  const parts = path.split('/').filter(Boolean)

  let page
  if (parts[0] === 'camera' && parts[1]) page = <HistoryPage name={decodeURIComponent(parts[1])} live={live} query={query} />
  else if (parts[0] === 'descobrir') page = <DiscoverPage onSaved={live.refresh} />
  else if (parts[0] === 'gerenciar' && parts[1]) page = <EditPage name={decodeURIComponent(parts[1])} onSaved={live.refresh} />
  else if (parts[0] === 'gerenciar') page = <ManagePage live={live} />
  else if (parts[0] === 'configuracoes') page = <SettingsPage />
  else if (parts[0] === 'backup') page = <BackupPage onRestored={live.refresh} />
  else page = <CamerasPage live={live} />

  const tab = parts[0] || ''
  const link = (to: string, label: string, match: string[]) => (
    <a href={'#/' + to} className={match.includes(tab) ? 'on' : ''}>{label}</a>
  )

  return (
    <>
      <header className="top">
        <span className="brand"><img src="./icon.svg" alt="" width="24" height="24" />LiteNVR</span>
        <nav className="nav">
          {link('', t('app.cameras'), ['', 'camera'])}
          {link('descobrir', t('common.discover'), ['descobrir'])}
          {link('gerenciar', t('app.manage'), ['gerenciar'])}
          {link('configuracoes', t('app.settings'), ['configuracoes'])}
          {link('backup', t('common.backupSystem'), ['backup'])}
          <a href="docs" target="_blank" rel="noreferrer">API ↗</a>
        </nav>
        <div className="alarm">
          <label className="language">
            <span className="sr-only">{t('app.language')}</span>
            <select aria-label={t('app.language')} value={language} onChange={e => setLanguage(e.target.value === 'en' ? 'en' : 'pt')}>
              <option value="pt">Português</option>
              <option value="en">English</option>
            </select>
          </label>
          <span className="muted">{t('app.alarm')}</span>
          <span className={'pill ' + (live.alarm ?? '')}>{live.alarm ? t({
            disarmed: 'app.disarmed', armed_away: 'app.armedAway', armed_home: 'app.armedHome', triggered: 'app.triggered',
          }[live.alarm] as TKey) : '…'}</span>
          <button onClick={() => api.alarm('ARM_AWAY').then(live.refresh)}>{t('app.armAway')}</button>
          <button onClick={() => api.alarm('ARM_HOME').then(live.refresh)}>{t('app.armHome')}</button>
          <button onClick={() => api.alarm('DISARM').then(live.refresh)}>{t('app.disarm')}</button>
          {me.session === 'true' && (
            <>
              <span className="muted">{me.email || t('app.administrator')}</span>
              <button onClick={onLogout}>{t('app.signOut')}</button>
            </>
          )}
        </div>
      </header>
      {live.offline && <div className="page"><div className="msg bad">{t('app.litenvrIsOfflineRetrying')}</div></div>}
      {page}
      {info && <footer className="foot">LiteNVR v{info.version}{info.commit && ` · ${info.commit.slice(0, 7)}`}</footer>}
    </>
  )
}

// Entry point: finds out who is signed in; without a session (401) it shows the login screen.
export function App() {
  const [me, setMe] = useState<AuthMe | null>(null)
  const [login, setLogin] = useState<{ google: boolean } | null>(null)

  const check = () => api.me().then(m => { setMe(m); setLogin(null) }).catch(() => {})
  useEffect(() => {
    check()
    const onUnauthorized = () => {
      setMe(null)
      api.methods().then(m => setLogin({ google: m.google })).catch(() => setLogin({ google: false }))
    }
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized)
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized)
  }, [])

  const logout = () => api.logout().finally(() => window.dispatchEvent(new Event(UNAUTHORIZED_EVENT)))

  if (login) return <LoginPage google={login.google} onLoggedIn={check} />
  if (!me) return <div className="page"><span className="spin" /></div>
  return <Main me={me} onLogout={logout} />
}
