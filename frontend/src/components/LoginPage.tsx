import { FormEvent, useState } from 'react'
import { api } from '../api'
import { useI18n } from '../i18n'

// Login screen: Google (if configured) and, always, the administrator's username and password.
export function LoginPage({ google, onLoggedIn }: { google: boolean; onLoggedIn: () => void }) {
  const { t } = useI18n()
  const [user, setUser] = useState('admin')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true); setError('')
    try { await api.adminLogin(user, password); onLoggedIn() }
    catch { setError(t('login.invalidUsernameOrPassword')) }
    finally { setBusy(false) }
  }

  return (
    <div className="login">
      <div className="brand"><img src="./icon.svg" alt="" width="28" height="28" />LiteNVR</div>
      <section className="card">
        <h2>{t('login.signIn')}</h2>
        {google && <a className="btn-link" href="auth/google/login"><button className="primary" type="button">{t('login.signInWithGoogle')}</button></a>}
        <details open={!google}>
          <summary className="muted">{t('login.usernameAndPassword')}</summary>
          <form onSubmit={submit} className="stack">
            <label className="f">{t('common.username')}<input value={user} onChange={e => setUser(e.target.value)} autoComplete="username" /></label>
            <label className="f">{t('login.password')}<input type="password" value={password} onChange={e => setPassword(e.target.value)} autoComplete="current-password" /></label>
            <button className="primary" disabled={busy || !password}>{busy && <span className="spin" />}{t('login.signIn')}</button>
          </form>
        </details>
        {error && <div className="msg bad">{error}</div>}
      </section>
    </div>
  )
}
