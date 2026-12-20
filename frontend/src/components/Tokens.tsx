import { FormEvent, useEffect, useState } from 'react'
import { api, TokenInfo } from '../api'
import { useI18n } from '../i18n'

// Personal access tokens: so integrations (e.g. Home Assistant) can sign in without the administrator's password.
export function Tokens() {
  const { t, locale } = useI18n()
  const [list, setList] = useState<TokenInfo[] | null>(null)
  const [name, setName] = useState('')
  const [days, setDays] = useState('')
  const [created, setCreated] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [copied, setCopied] = useState(false)

  const load = () => api.tokens().then(setList).catch(e => { setList([]); setError((e as Error).message) })
  useEffect(() => { load() }, [])

  const create = async (e: FormEvent) => {
    e.preventDefault()
    setError(''); setCopied(false)
    try {
      const r = await api.createToken(name.trim(), days ? Number(days) : undefined)
      setCreated(r.token); setName(''); setDays(''); load()
    } catch (err) { setError((err as Error).message) }
  }

  const revoke = async (tk: TokenInfo) => {
    if (!confirm(t('tokens.revokeTokenNameAnythingUsing', { name: tk.name }))) return
    try { await api.deleteToken(tk.id); load() } catch (err) { setError((err as Error).message) }
  }

  const copy = async () => {
    if (!created) return
    try { await navigator.clipboard.writeText(created); setCopied(true) } catch { /* the text is visible, so it can be copied by hand */ }
  }

  const fmt = (d: string | null) => d ? new Date(d).toLocaleString(locale) : '—'

  return (
    <section className="card">
      <h2>{t('tokens.accessTokens')}</h2>
      <p className="muted">{t('tokens.forIntegrationsSuchAsHome')}</p>
      {created && (
        <div className="msg info">
          <div>{t('tokens.copyTheTokenNowIt')}</div>
          <p><code style={{ wordBreak: 'break-all' }}>{created}</code></p>
          <button type="button" onClick={copy}>{copied ? t('tokens.copied') : t('tokens.copy')}</button>{' '}
          <button type="button" onClick={() => setCreated(null)}>{t('tokens.close')}</button>
        </div>
      )}
      <form className="row" onSubmit={create}>
        <label className="f">{t('tokens.name')}<input value={name} maxLength={64} onChange={e => setName(e.target.value)} placeholder="home-assistant" /></label>
        <label className="f">{t('tokens.expiresInDaysOptional')}<input type="number" min={1} max={3650} value={days} onChange={e => setDays(e.target.value)} /></label>
        <button className="primary" disabled={!name.trim()}>{t('tokens.createToken')}</button>
      </form>
      {error && <div className="msg bad">{error}</div>}
      {list === null ? <span className="spin" /> : list.length === 0 ? <p className="muted">{t('tokens.noTokensYet')}</p> : (
        <table>
          <thead><tr><th>{t('tokens.name')}</th><th>{t('tokens.startsWith')}</th><th>{t('tokens.created')}</th><th>{t('tokens.lastUsed')}</th><th>{t('tokens.expires')}</th><th /></tr></thead>
          <tbody>
            {list.map(tk => (
              <tr key={tk.id}>
                <td>{tk.name}<div className="muted">{tk.created_by}</div></td>
                <td><code>{tk.prefix}…</code></td>
                <td>{fmt(tk.created_at)}</td>
                <td>{fmt(tk.last_used_at)}</td>
                <td>{fmt(tk.expires_at)}</td>
                <td><button onClick={() => revoke(tk)}>{t('tokens.revoke')}</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
