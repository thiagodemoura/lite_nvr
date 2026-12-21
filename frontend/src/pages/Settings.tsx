import { useEffect, useState } from 'react'
import { api, DetectSettings, Settings } from '../api'
import { DetectFields } from '../components/DetectFields'
import { useI18n } from '../i18n'
import { shortensRetention } from '../retention'

// Form fields are strings: blank = "use the default" (sent as 0).
const toField = (n: number) => (n ? String(n) : '')

export function SettingsPage() {
  const { t, locale } = useI18n()
  const [saved, setSaved] = useState<Settings | null>(null)
  const [days, setDays] = useState('')
  const [cameras, setCameras] = useState<Record<string, string>>({})
  const [cron, setCron] = useState('')
  const [detect, setDetect] = useState<DetectSettings | null>(null)
  const [cameraDetect, setCameraDetect] = useState<Record<string, DetectSettings | null>>({})
  const [msg, setMsg] = useState<{ kind: 'ok' | 'bad'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  const load = (s: Settings) => {
    setSaved(s)
    setDays(toField(s.default_days))
    setCameras(Object.fromEntries(s.cameras.map(c => [c.name, toField(c.days)])))
    setCron(s.cleanup_cron)
    setDetect(s.detect)
    setCameraDetect(Object.fromEntries(s.cameras.map(c => [c.name, c.detect])))
  }
  useEffect(() => { api.settings().then(load).catch(e => setMsg({ kind: 'bad', text: (e as Error).message })) }, [])

  if (!saved) {
    return (
      <div className="page narrow">
        {msg ? <div className="msg bad">{msg.text}</div> : <div className="empty"><span className="spin" />{t('common.loading')}</div>}
      </div>
    )
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const next = {
      default_days: Number(days),
      cameras: Object.fromEntries(Object.entries(cameras).map(([name, v]) => [name, Number(v)])),
      cleanup_cron: cron.trim(),
      detect: detect ?? saved.detect,
      camera_detect: cameraDetect,
    }
    // turning "only matches" on also applies to clips already labelled
    const filters = (d: DetectSettings | null | undefined) => d?.mode === 'filter'
    const startsFiltering = (filters(next.detect) && !filters(saved.detect))
      || saved.cameras.some(c => filters(cameraDetect[c.name]) && !filters(c.detect))
    if (startsFiltering && !confirm(t('detect.filterDeletes'))) return
    if (shortensRetention(saved, next) && !confirm(t('settings.shorterRetentionDeletes'))) return
    setMsg(null); setBusy(true)
    try {
      load(await api.saveSettings(next))
      setMsg({ kind: 'ok', text: t('settings.saved') })
    } catch (e) { setMsg({ kind: 'bad', text: (e as Error).message }) }
    finally { setBusy(false) }
  }

  const effectiveDefault = Number(days) || saved.config_days

  return (
    <form className="page narrow" onSubmit={submit}>
      <h1>{t('app.settings')}</h1>

      <section className="card">
        <h2>{t('settings.retention')}</h2>
        <div className="form">
          <label className="f">{t('settings.defaultDays')}
            <input type="number" min="1" max={saved.max_days} value={days} placeholder={String(saved.config_days)}
              onChange={e => setDays(e.target.value)} />
          </label>
        </div>
        <p className="muted">{t('settings.blankUsesConfiguration', { days: saved.config_days })}</p>
        {saved.cameras.length > 0 && (
          <table>
            <thead><tr><th>{t('manage.camera')}</th><th>{t('settings.daysToKeep')}</th></tr></thead>
            <tbody>
              {saved.cameras.map(c => (
                <tr key={c.name}>
                  <td>{c.title}</td>
                  <td>
                    <input type="number" min="1" max={saved.max_days} style={{ width: 160 }} aria-label={c.title} value={cameras[c.name] ?? ''}
                      placeholder={t('settings.defaultPlaceholder', { days: effectiveDefault })}
                      onChange={e => setCameras(v => ({ ...v, [c.name]: e.target.value }))} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {detect && (
        <section className="card">
          <h2>{t('detect.title')}</h2>
          {!saved.detector_available && <div className="msg info">{t('detect.unavailable')}</div>}
          <p className="muted">{t('detect.defaultForAll')}</p>
          <DetectFields value={detect} onChange={setDetect} />
          {saved.cameras.map(c => (
            <details key={c.name}>
              <summary>{c.title} {cameraDetect[c.name] ? '•' : ''}</summary>
              <label className="f" style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
                <input type="checkbox" checked={!cameraDetect[c.name]}
                  onChange={e => setCameraDetect(v => ({ ...v, [c.name]: e.target.checked ? null : { ...detect } }))} />
                {t('detect.useDefault')}
              </label>
              {cameraDetect[c.name] && (
                <DetectFields value={cameraDetect[c.name]!} onChange={d => setCameraDetect(v => ({ ...v, [c.name]: d }))} />
              )}
            </details>
          ))}
        </section>
      )}

      <section className="card">
        <h2>{t('settings.cleanup')}</h2>
        <div className="form">
          <label className="f">{t('settings.cronSchedule')}
            <input value={cron} placeholder="0 3 * * *" onChange={e => setCron(e.target.value)} />
          </label>
        </div>
        <p className="muted">{t('settings.cronHelp', { seconds: saved.interval_seconds })}</p>
        <p className="muted">{t('settings.cronAlsoDiskLimit')}</p>
        {saved.next_run && <p className="muted">{t('settings.nextRun', { date: new Date(saved.next_run).toLocaleString(locale) })}</p>}
      </section>

      {msg && <div className={'msg ' + msg.kind}>{msg.text}</div>}
      <div className="row">
        <button className="primary" disabled={busy}>{busy && <span className="spin" />}{t('settings.save')}</button>
      </div>
    </form>
  )
}
