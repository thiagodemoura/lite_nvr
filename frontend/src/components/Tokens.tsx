import { FormEvent, useEffect, useState } from 'react'
import { api, TokenInfo } from '../api'
import { useI18n } from '../i18n'

// Tokens de acesso pessoal: para integrações (ex.: Home Assistant) entrarem sem a senha do administrador.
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
    if (!confirm(t('Revogar o token "{name}"? Quem usa esse token perde o acesso.', { name: tk.name }))) return
    try { await api.deleteToken(tk.id); load() } catch (err) { setError((err as Error).message) }
  }

  const copy = async () => {
    if (!created) return
    try { await navigator.clipboard.writeText(created); setCopied(true) } catch { /* o texto está visível para copiar à mão */ }
  }

  const fmt = (d: string | null) => d ? new Date(d).toLocaleString(locale) : '—'

  return (
    <section className="card">
      <h2>{t('Tokens de acesso')}</h2>
      <p className="muted">{t('Para integrações, como o Home Assistant. Têm o mesmo acesso do administrador e podem ser revogados a qualquer momento.')}</p>
      {created && (
        <div className="msg info">
          <div>{t('Copie o token agora: ele não será mostrado de novo.')}</div>
          <p><code style={{ wordBreak: 'break-all' }}>{created}</code></p>
          <button type="button" onClick={copy}>{copied ? t('Copiado') : t('Copiar')}</button>{' '}
          <button type="button" onClick={() => setCreated(null)}>{t('Fechar')}</button>
        </div>
      )}
      <form className="row" onSubmit={create}>
        <label className="f">{t('Nome')}<input value={name} maxLength={64} onChange={e => setName(e.target.value)} placeholder="home-assistant" /></label>
        <label className="f">{t('Validade (dias, opcional)')}<input type="number" min={1} max={3650} value={days} onChange={e => setDays(e.target.value)} /></label>
        <button className="primary" disabled={!name.trim()}>{t('Criar token')}</button>
      </form>
      {error && <div className="msg bad">{error}</div>}
      {list === null ? <span className="spin" /> : list.length === 0 ? <p className="muted">{t('Nenhum token criado.')}</p> : (
        <table>
          <thead><tr><th>{t('Nome')}</th><th>{t('Início')}</th><th>{t('Criado em')}</th><th>{t('Último uso')}</th><th>{t('Expira em')}</th><th /></tr></thead>
          <tbody>
            {list.map(tk => (
              <tr key={tk.id}>
                <td>{tk.name}<div className="muted">{tk.created_by}</div></td>
                <td><code>{tk.prefix}…</code></td>
                <td>{fmt(tk.created_at)}</td>
                <td>{fmt(tk.last_used_at)}</td>
                <td>{fmt(tk.expires_at)}</td>
                <td><button onClick={() => revoke(tk)}>{t('Revogar')}</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
