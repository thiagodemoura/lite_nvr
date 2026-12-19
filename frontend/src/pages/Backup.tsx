import { useEffect, useRef, useState } from 'react'
import { api, Info } from '../api'

export function BackupPage({ onRestored }: { onRestored: () => void }) {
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
      if (data.app !== 'litenvr' || !Array.isArray(data.cameras)) throw new Error('não é um backup do LiteNVR')
      setFile({ name: f.name, data })
    } catch (e) { setMsg({ kind: 'bad', text: 'Arquivo inválido: ' + (e as Error).message }) }
  }

  const restore = async () => {
    if (!file) return
    if (mode === 'replace' && !confirm('Substituir: câmeras criadas pela tela que não estão no backup serão removidas. Continuar?')) return
    setBusy(true)
    try {
      const r = await api.restore(file.data, mode)
      setMsg({ kind: 'ok', text: `Restaurado: ${r.criadas} criada(s), ${r.atualizadas} atualizada(s), ${r.removidas} removida(s), ${r.ignoradas} ignorada(s).` })
      setFile(null); if (input.current) input.current.value = ''
      onRestored()
    } catch (e) { setMsg({ kind: 'bad', text: (e as Error).message }) }
    finally { setBusy(false) }
  }

  const n = file?.data.cameras.length ?? 0
  const withPass = file?.data.includes_secrets

  return (
    <div className="page narrow">
      <h1>Backup e sistema</h1>

      <section className="card">
        <h2>Fazer backup</h2>
        <p className="muted">Salva as câmeras (endereço, usuário, controles, pasta) e as configurações do banco.</p>
        <div className="row">
          <label style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
            <input type="checkbox" checked={secrets} onChange={e => setSecrets(e.target.checked)} /> incluir senhas das câmeras
          </label>
        </div>
        {secrets && <div className="msg info">O arquivo terá as senhas em texto puro. Guarde-o em lugar seguro.</div>}
        <div className="row" style={{ marginTop: 10 }}>
          <a href={'api/backup' + (secrets ? '?secrets=1' : '')} download><button className="primary">Baixar backup (.json)</button></a>
          <a href="api/backup.db" download><button>Baixar cópia do banco (.db)</button></a>
        </div>
      </section>

      <section className="card">
        <h2>Restaurar</h2>
        <div className="row">
          <input ref={input} type="file" accept=".json,application/json" onChange={e => pick(e.target.files?.[0])} />
          <label className="f">Modo
            <select value={mode} onChange={e => setMode(e.target.value as 'merge' | 'replace')}>
              <option value="merge">Juntar (cria e atualiza)</option>
              <option value="replace">Substituir (remove as que não estão no backup)</option>
            </select>
          </label>
          <button className="primary" disabled={!file || busy} onClick={restore}>{busy && <span className="spin" />}Restaurar</button>
        </div>
        {file && (
          <p className="muted">
            {file.name}: {n} câmera(s), exportado em {new Date(file.data.exported_at).toLocaleString('pt-BR')}.{' '}
            {withPass ? 'Inclui senhas.' : 'Sem senhas: câmeras existentes mantêm a senha atual; câmeras novas ficarão sem senha.'}
          </p>
        )}
        {msg && <div className={'msg ' + msg.kind}>{msg.text}</div>}
        <p className="muted">Câmeras que vêm do arquivo de configuração não são alteradas pela restauração.</p>
      </section>

      <section className="card">
        <h2>Sistema</h2>
        {info ? (
          <table>
            <tbody>
              <tr><td className="muted">Versão</td><td>{info.version}</td></tr>
              <tr><td className="muted">Gravações</td><td><code>{info.recordings_dir}</code></td></tr>
              <tr><td className="muted">Banco de dados</td><td><code>{info.db_path}</code></td></tr>
              <tr><td className="muted">Dados (fotos, eventos)</td><td><code>{info.data_dir}</code></td></tr>
              <tr><td className="muted">Câmeras novas</td><td>{info.record_default ? 'começam gravando (-record)' : 'começam sem gravar'}</td></tr>
              <tr><td className="muted">Retenção</td><td>{info.retention_days} dias{info.max_disk_gb ? ` · limite ${info.max_disk_gb} GB` : ''}</td></tr>
              <tr><td className="muted">Home Assistant (MQTT)</td><td>{info.mqtt ? 'configurado' : 'desligado'}</td></tr>
            </tbody>
          </table>
        ) : <span className="spin" />}
        <p className="muted">A pasta geral das gravações muda com <code>-recordings</code>, <code>LITENVR_RECORDINGS</code> ou
          {' '}<code>recordings_dir</code> na configuração. Cada câmera pode ter a sua em Gerenciar.</p>
      </section>
    </div>
  )
}
