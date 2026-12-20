import { useEffect, useState } from 'react'
import { api, CameraView } from '../api'
import type { Live } from '../App'
import { CameraForm, emptyCamera } from '../components/CameraForm'
import { useI18n } from '../i18n'

export function ManagePage({ live }: { live: Live }) {
  const { t } = useI18n()
  const [cams, setCams] = useState<CameraView[] | null>(null)
  const [err, setErr] = useState('')
  const [adding, setAdding] = useState(false)
  const load = () => api.cameras().then(setCams).catch(e => setErr((e as Error).message))
  useEffect(() => { load() }, [])

  const remove = async (c: CameraView) => {
    if (!confirm(t('Remover a câmera "{title}"? As gravações continuam no disco.', { title: c.title }))) return
    try { await api.removeCamera(c.name); load(); live.refresh() } catch (e) { alert((e as Error).message) }
  }

  return (
    <div className="page narrow">
      <h1>{t('Gerenciar câmeras')}</h1>
      <div className="row" style={{ marginBottom: 12 }}>
        <a href="#/descobrir"><button className="primary">{t('Procurar na rede')}</button></a>
        <button onClick={() => setAdding(a => !a)}>{adding ? t('Cancelar') : t('Adicionar manualmente')}</button>
      </div>

      {adding && (
        <section className="card">
          <h2>{t('Nova câmera')}</h2>
          <CameraForm initial={emptyCamera} isNew submitLabel={t('Salvar câmera')}
            onSubmit={async c => { await api.addCamera(c); setAdding(false); load(); live.refresh() }} />
        </section>
      )}

      {err && <div className="msg bad">{err}</div>}
      <section className="card" style={{ padding: 0 }}>
        {cams === null && <div className="empty"><span className="spin" />{t('Carregando…')}</div>}
        {cams?.length === 0 && <div className="empty">{t('Nenhuma câmera cadastrada.')}</div>}
        {!!cams?.length && (
          <table>
            <thead>
              <tr><th>{t('Câmera')}</th><th>{t('Endereço')}</th><th>{t('Usuário')}</th><th>{t('Gravação')}</th><th>{t('Pasta')}</th><th /></tr>
            </thead>
            <tbody>
              {cams.map(c => (
                <tr key={c.name}>
                  <td>
                    <b>{c.title}</b> <span className="muted">{c.name}</span>
                    <div>
                      {c.status?.online ? <span className="ok">{t('● conectada')}</span> : <span className="bad">{t('● sem conexão')}</span>}
                      {c.source === 'config' && <span className="tag blue" style={{ marginLeft: 6 }}>{t('arquivo de config.')}</span>}
                    </div>
                  </td>
                  <td className="url" style={{ maxWidth: 260 }}>{c.record_url}</td>
                  <td>{c.username || '—'} {c.has_password && <span className="muted">{t('· senha salva')}</span>}</td>
                  <td>
                    {c.record_enabled ? <span className="ok">{t('ligada')}</span> : <span className="muted">{t('desligada')}</span>}
                    <div className="muted">{c.record_mode === 'motion' ? t('só movimento') : t('sempre')}</div>
                  </td>
                  <td className="url">{c.dir}</td>
                  <td style={{ whiteSpace: 'nowrap', textAlign: 'right' }}>
                    {c.source === 'ui' ? (
                      <>
                        <a href={'#/gerenciar/' + encodeURIComponent(c.name)}><button>{t('Editar')}</button></a>{' '}
                        <button className="danger" onClick={() => remove(c)}>{t('Remover')}</button>
                      </>
                    ) : <span className="muted">{t('edite no arquivo')}</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
      <p className="muted">
        {t('As câmeras ficam salvas no banco SQLite. Ligar/desligar gravação, detecção e alertas fica na tela de câmeras ou no Home Assistant, e é lembrado após reiniciar.')}
      </p>
    </div>
  )
}
