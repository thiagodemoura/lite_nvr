import { useEffect, useState } from 'react'
import { api, CameraInput, CameraView } from '../api'
import { go } from '../App'
import { CameraForm } from '../components/CameraForm'
import { useI18n } from '../i18n'

export function EditPage({ name, onSaved }: { name: string; onSaved: () => void }) {
  const { t } = useI18n()
  const [cam, setCam] = useState<CameraView | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => { api.camera(name).then(setCam).catch(e => setErr((e as Error).message)) }, [name])

  if (err) return <div className="page narrow"><div className="msg bad">{err}</div></div>
  if (!cam) return <div className="page narrow"><div className="empty"><span className="spin" />{t('Carregando…')}</div></div>

  const initial: CameraInput & { name: string } = {
    name: cam.name, title: cam.title, record_url: cam.record_url, sub_url: cam.sub_url === cam.record_url ? '' : cam.sub_url,
    username: cam.username, password: '', record_mode: cam.record_mode, storage_path: cam.storage_path,
    audio: cam.audio, live_fps: cam.live_fps, live_width: cam.live_width, motion: cam.motion,
  }
  return (
    <div className="page narrow">
      <h1><a href="#/gerenciar">←</a> {t('Editar câmera')} {cam.title}</h1>
      {cam.source === 'config' && <div className="msg info">{t('Esta câmera vem do arquivo de configuração e só pode ser alterada lá.')}</div>}
      <section className="card">
        <CameraForm initial={initial} isNew={false} hasPassword={cam.has_password} defaultDir={cam.dir}
          submitLabel={t('Salvar alterações')}
          onSubmit={async c => { await api.updateCamera(name, c); onSaved(); go('/gerenciar') }} />
      </section>
      <p className="muted">{t('Salvar reconecta a câmera. Gravações já feitas continuam na pasta antiga.')}</p>
    </div>
  )
}
