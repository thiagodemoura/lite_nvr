import { useEffect, useRef, useState } from 'react'
import { api, Info } from '../api'
import { useI18n } from '../i18n'
import { Tokens } from '../components/Tokens'

export function BackupPage({ onRestored }: { onRestored: () => void }) {
  const { t, locale } = useI18n()
  const [info, setInfo] = useState<Info | null>(null)
  const [secrets, setSecrets] = useState(true)
  const [mode, setMode] = useState<'merge' | 'replace'>('merge')
  const [file, setFile] = useState<{ name: string; data: any } | null>(null)
  const [msg, setMsg] = useState<{ kind: 'ok' | 'bad'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => { api.info().then(setInfo).catch(() => {}) }, [])

  const pick = async (f: File | undefined) => {
    setMsg(null); setFile(null)
    if (!f) return
    try {
      const data = JSON.parse(await f.text())
      if (data.app !== 'litenvr' || !Array.isArray(data.cameras)) throw new Error(t('não é um backup do LiteNVR'))
      setFile({ name: f.name, data })
    } catch (e) { setMsg({ kind: 'bad', text: t('Arquivo inválido: {error}', { error: (e as Error).message }) }) }
  }

  const restore = async () => {
    if (!file) return
    if (mode === 'replace' && !confirm(t('Substituir: câmeras criadas pela tela que não estão no backup serão removidas. Continuar?'))) return
    setBusy(true)
    try {
      const r = await api.restore(file.data, mode)
      setMsg({ kind: 'ok', text: t('Restaurado: {created} criada(s), {updated} atualizada(s), {removed} removida(s), {skipped} ignorada(s).', {
        created: r.criadas, updated: r.atualizadas, removed: r.removidas, skipped: r.ignoradas,
      }) })
      setFile(null); if (input.current) input.current.value = ''
      onRestored()
    } catch (e) { setMsg({ kind: 'bad', text: (e as Error).message }) }
    finally { setBusy(false) }
  }

  const n = file?.data.cameras.length ?? 0
  const withPass = file?.data.includes_secrets

  return (
    <div className="page narrow">
      <h1>{t('Backup e sistema')}</h1>

      <section className="card">
        <h2>{t('Fazer backup')}</h2>
        <p className="muted">{t('Salva as câmeras (endereço, usuário, controles, pasta) e as configurações do banco.')}</p>
        <div className="row">
          <label style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
            <input type="checkbox" checked={secrets} onChange={e => setSecrets(e.target.checked)} /> {t('incluir senhas das câmeras')}
          </label>
        </div>
        {secrets && <div className="msg info">{t('O arquivo terá as senhas em texto puro. Guarde-o em lugar seguro.')}</div>}
        <div className="row" style={{ marginTop: 10 }}>
          <a href={'api/backup' + (secrets ? '?secrets=1' : '')} download><button className="primary">{t('Baixar backup (.json)')}</button></a>
          <a href="api/backup.db" download><button>{t('Baixar cópia do banco (.db)')}</button></a>
        </div>
      </section>

      <section className="card">
        <h2>{t('Restaurar')}</h2>
        <div className="row">
          <input ref={input} type="file" accept=".json,application/json" onChange={e => pick(e.target.files?.[0])} />
          <label className="f">{t('Modo')}
            <select value={mode} onChange={e => setMode(e.target.value as 'merge' | 'replace')}>
              <option value="merge">{t('Juntar (cria e atualiza)')}</option>
              <option value="replace">{t('Substituir (remove as que não estão no backup)')}</option>
            </select>
          </label>
          <button className="primary" disabled={!file || busy} onClick={restore}>{busy && <span className="spin" />}{t('Restaurar')}</button>
        </div>
        {file && (
          <p className="muted">
            {t('{name}: {count} câmera(s), exportado em {date}.', { name: file.name, count: n, date: new Date(file.data.exported_at).toLocaleString(locale) })}{' '}
            {withPass ? t('Inclui senhas.') : t('Sem senhas: câmeras existentes mantêm a senha atual; câmeras novas ficarão sem senha.')}
          </p>
        )}
        {msg && <div className={'msg ' + msg.kind}>{msg.text}</div>}
        <p className="muted">{t('Câmeras que vêm do arquivo de configuração não são alteradas pela restauração.')}</p>
      </section>

      {info?.auth && <Tokens />}

      <section className="card">
        <h2>{t('Sistema')}</h2>
        {info ? (
          <table>
            <tbody>
              <tr><td className="muted">{t('Versão')}</td><td>{info.version}</td></tr>
              <tr><td className="muted">{t('Gravações')}</td><td><code>{info.recordings_dir}</code></td></tr>
              <tr><td className="muted">{t('Banco de dados')}</td><td><code>{info.db_path}</code></td></tr>
              <tr><td className="muted">{t('Dados (fotos, eventos)')}</td><td><code>{info.data_dir}</code></td></tr>
              <tr><td className="muted">{t('Câmeras novas')}</td><td>{t(info.record_default ? 'começam gravando (-record)' : 'começam sem gravar')}</td></tr>
              <tr><td className="muted">{t('Retenção')}</td><td>{info.retention_days} {t('dias')}{info.max_disk_gb ? t(' · limite {size} GB', { size: info.max_disk_gb }) : ''}</td></tr>
              <tr><td className="muted">{t('Home Assistant (MQTT)')}</td><td>{t(info.mqtt ? 'configurado' : 'desligado')}</td></tr>
            </tbody>
          </table>
        ) : <span className="spin" />}
        <p className="muted">{t('A pasta geral das gravações muda com -recordings, LITENVR_RECORDINGS ou recordings_dir na configuração. Cada câmera pode ter a sua em Gerenciar.')}</p>
      </section>
    </div>
  )
}
