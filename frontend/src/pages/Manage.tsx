import { useEffect, useState } from 'react'
import { api, CameraView } from '../api'
import type { Live } from '../App'
import { CameraForm, emptyCamera } from '../components/CameraForm'

export function ManagePage({ live }: { live: Live }) {
  const [cams, setCams] = useState<CameraView[] | null>(null)
  const [err, setErr] = useState('')
  const [adding, setAdding] = useState(false)
  const load = () => api.cameras().then(setCams).catch(e => setErr((e as Error).message))
  useEffect(() => { load() }, [])

  const remove = async (c: CameraView) => {
    if (!confirm(`Remover a câmera "${c.title}"? As gravações continuam no disco.`)) return
    try { await api.removeCamera(c.name); load(); live.refresh() } catch (e) { alert((e as Error).message) }
  }

  return (
    <div className="page narrow">
      <h1>Gerenciar câmeras</h1>
      <div className="row" style={{ marginBottom: 12 }}>
        <a href="#/descobrir"><button className="primary">Procurar na rede</button></a>
        <button onClick={() => setAdding(a => !a)}>{adding ? 'Cancelar' : 'Adicionar manualmente'}</button>
      </div>

      {adding && (
        <section className="card">
          <h2>Nova câmera</h2>
          <CameraForm initial={emptyCamera} isNew submitLabel="Salvar câmera"
            onSubmit={async c => { await api.addCamera(c); setAdding(false); load(); live.refresh() }} />
        </section>
      )}

      {err && <div className="msg bad">{err}</div>}
      <section className="card" style={{ padding: 0 }}>
        {cams === null && <div className="empty"><span className="spin" />Carregando…</div>}
        {cams?.length === 0 && <div className="empty">Nenhuma câmera cadastrada.</div>}
        {!!cams?.length && (
          <table>
            <thead>
              <tr><th>Câmera</th><th>Endereço</th><th>Usuário</th><th>Gravação</th><th>Pasta</th><th /></tr>
            </thead>
            <tbody>
              {cams.map(c => (
                <tr key={c.name}>
                  <td>
                    <b>{c.title}</b> <span className="muted">{c.name}</span>
                    <div>
                      {c.status?.online ? <span className="ok">● conectada</span> : <span className="bad">● sem conexão</span>}
                      {c.source === 'config' && <span className="tag blue" style={{ marginLeft: 6 }}>arquivo de config.</span>}
                    </div>
                  </td>
                  <td className="url" style={{ maxWidth: 260 }}>{c.record_url}</td>
                  <td>{c.username || '—'} {c.has_password && <span className="muted">· senha salva</span>}</td>
                  <td>
                    {c.record_enabled ? <span className="ok">ligada</span> : <span className="muted">desligada</span>}
                    <div className="muted">{c.record_mode === 'motion' ? 'só movimento' : 'sempre'}</div>
                  </td>
                  <td className="url">{c.dir}</td>
                  <td style={{ whiteSpace: 'nowrap', textAlign: 'right' }}>
                    {c.source === 'ui' ? (
                      <>
                        <a href={'#/gerenciar/' + encodeURIComponent(c.name)}><button>Editar</button></a>{' '}
                        <button className="danger" onClick={() => remove(c)}>Remover</button>
                      </>
                    ) : <span className="muted">edite no arquivo</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
      <p className="muted">
        As câmeras ficam salvas no banco SQLite. Ligar/desligar gravação, detecção e alertas fica na tela de câmeras
        ou no Home Assistant, e é lembrado após reiniciar.
      </p>
    </div>
  )
}
