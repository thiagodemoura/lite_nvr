import { FormEvent, useState } from 'react'
import { api } from '../api'
import { useI18n } from '../i18n'

// Tela de login: Google (se configurado) e, sempre, usuário e senha do administrador.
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
    catch { setError(t('Usuário ou senha inválidos')) }
    finally { setBusy(false) }
  }

  return (
    <div className="login">
      <div className="brand"><img src="./icon.svg" alt="" width="28" height="28" />LiteNVR</div>
      <section className="card">
        <h2>{t('Entrar')}</h2>
        {google && <a className="btn-link" href="auth/google/login"><button className="primary" type="button">{t('Entrar com Google')}</button></a>}
        <details open={!google}>
          <summary className="muted">{t('Usuário e senha')}</summary>
          <form onSubmit={submit} className="stack">
            <label className="f">{t('Usuário')}<input value={user} onChange={e => setUser(e.target.value)} autoComplete="username" /></label>
            <label className="f">{t('Senha')}<input type="password" value={password} onChange={e => setPassword(e.target.value)} autoComplete="current-password" /></label>
            <button className="primary" disabled={busy || !password}>{busy && <span className="spin" />}{t('Entrar')}</button>
          </form>
        </details>
        {error && <div className="msg bad">{error}</div>}
      </section>
    </div>
  )
}
