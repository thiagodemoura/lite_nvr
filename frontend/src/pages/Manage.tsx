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
    if (!confirm(t('manage.removeCameraTitleRecordingsWill', { title: c.title }))) return
    try { await api.removeCamera(c.name); load(); live.refresh() } catch (e) { alert((e as Error).message) }
  }

  return (
    <div className="page narrow">
      <h1>{t('manage.manageCameras')}</h1>
      <div className="row" style={{ marginBottom: 12 }}>
        <a href="#/descobrir"><button className="primary">{t('common.discoverOnNetwork')}</button></a>
        <button onClick={() => setAdding(a => !a)}>{adding ? t('manage.cancel') : t('manage.addManually')}</button>
      </div>

      {adding && (
        <section className="card">
          <h2>{t('manage.newCamera')}</h2>
          <CameraForm initial={emptyCamera} isNew submitLabel={t('common.saveCamera')}
            onSubmit={async c => { await api.addCamera(c); setAdding(false); load(); live.refresh() }} />
        </section>
      )}

      {err && <div className="msg bad">{err}</div>}
      <section className="card" style={{ padding: 0 }}>
        {cams === null && <div className="empty"><span className="spin" />{t('common.loading')}</div>}
        {cams?.length === 0 && <div className="empty">{t('manage.noCamerasRegistered')}</div>}
        {!!cams?.length && (
          <table>
            <thead>
              <tr><th>{t('manage.camera')}</th><th>{t('manage.address')}</th><th>{t('common.username')}</th><th>{t('common.recording')}</th><th>{t('manage.folder')}</th><th /></tr>
            </thead>
            <tbody>
              {cams.map(c => (
                <tr key={c.name}>
                  <td>
                    <b>{c.title}</b> <span className="muted">{c.name}</span>
                    <div>
                      {c.status?.online ? <span className="ok">{t('manage.online')}</span> : <span className="bad">{t('manage.offline')}</span>}
                      {c.source === 'config' && <span className="tag blue" style={{ marginLeft: 6 }}>{t('manage.configFile')}</span>}
                    </div>
                  </td>
                  <td className="url" style={{ maxWidth: 260 }}>{c.record_url}</td>
                  <td>{c.username || '—'} {c.has_password && <span className="muted">{t('manage.passwordSaved')}</span>}</td>
                  <td>
                    {c.record_enabled ? <span className="ok">{t('manage.enabled')}</span> : <span className="muted">{t('manage.disabled')}</span>}
                    <div className="muted">{c.record_mode === 'motion' ? t('manage.motionOnly') : t('manage.always')}</div>
                  </td>
                  <td className="url">{c.dir}</td>
                  <td style={{ whiteSpace: 'nowrap', textAlign: 'right' }}>
                    {c.source === 'ui' ? (
                      <>
                        <a href={'#/gerenciar/' + encodeURIComponent(c.name)}><button>{t('common.edit')}</button></a>{' '}
                        <button className="danger" onClick={() => remove(c)}>{t('common.remove')}</button>
                      </>
                    ) : <span className="muted">{t('manage.editInConfigFile')}</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
      <p className="muted">
        {t('manage.camerasAreSavedInThe')}
      </p>
    </div>
  )
}
