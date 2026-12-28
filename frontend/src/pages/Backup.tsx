import { useEffect, useRef, useState } from 'react'
import { api, Info, PathHealth, StorageCheck } from '../api'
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
  const [health, setHealth] = useState<StorageCheck | null>(null)
  const [checking, setChecking] = useState(false)
  const [checkError, setCheckError] = useState('')
  useEffect(() => { api.info().then(setInfo).catch(() => {}) }, [])

  const pick = async (f: File | undefined) => {
    setMsg(null); setFile(null)
    if (!f) return
    try {
      const data = JSON.parse(await f.text())
      if (data.app !== 'litenvr' || !Array.isArray(data.cameras)) throw new Error(t('backup.thisIsNotALitenvr'))
      setFile({ name: f.name, data })
    } catch (e) { setMsg({ kind: 'bad', text: t('backup.invalidFileError', { error: (e as Error).message }) }) }
  }

  const restore = async () => {
    if (!file) return
    if (mode === 'replace' && !confirm(t('backup.replaceCamerasAddedThroughThe'))) return
    setBusy(true)
    try {
      const r = await api.restore(file.data, mode)
      setMsg({ kind: 'ok', text: t('backup.restoredCreatedCreatedUpdatedUpdated', {
        created: r.criadas, updated: r.atualizadas, removed: r.removidas, skipped: r.ignoradas,
      }) })
      setFile(null); if (input.current) input.current.value = ''
      onRestored()
    } catch (e) { setMsg({ kind: 'bad', text: (e as Error).message }) }
    finally { setBusy(false) }
  }

  const check = async () => {
    setChecking(true); setHealth(null); setCheckError('')
    try { setHealth(await api.checkStorage()) }
    catch (e) { setCheckError((e as Error).message) }
    finally { setChecking(false) }
  }

  const status = (h?: PathHealth) => h && (
    <div className={'msg ' + (h.ok ? 'ok' : 'bad')}>{h.ok ? t('backup.healthy') : t('backup.unhealthy', { error: h.error ?? '' })}</div>
  )

  const n = file?.data.cameras.length ?? 0
  const withPass = file?.data.includes_secrets

  return (
    <div className="page narrow">
      <h1>{t('common.backupSystem')}</h1>

      <section className="card">
        <h2>{t('backup.createBackup')}</h2>
        <p className="muted">{t('backup.savesCamerasAddressUsernameControls')}</p>
        <div className="row">
          <label style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
            <input type="checkbox" checked={secrets} onChange={e => setSecrets(e.target.checked)} /> {t('backup.includeCameraPasswords')}
          </label>
        </div>
        {secrets && <div className="msg info">{t('backup.theFileWillContainPasswords')}</div>}
        <div className="row" style={{ marginTop: 10 }}>
          <a href={'api/backup' + (secrets ? '?secrets=1' : '')} download><button className="primary">{t('backup.downloadBackupJson')}</button></a>
          <a href="api/backup.db" download><button>{t('backup.downloadDatabaseCopyDb')}</button></a>
        </div>
      </section>

      <section className="card">
        <h2>{t('backup.restore')}</h2>
        <div className="row">
          <input ref={input} type="file" accept=".json,application/json" onChange={e => pick(e.target.files?.[0])} />
          <label className="f">{t('backup.mode')}
            <select value={mode} onChange={e => setMode(e.target.value as 'merge' | 'replace')}>
              <option value="merge">{t('backup.mergeCreateAndUpdate')}</option>
              <option value="replace">{t('backup.replaceRemoveCamerasNotIn')}</option>
            </select>
          </label>
          <button className="primary" disabled={!file || busy} onClick={restore}>{busy && <span className="spin" />}{t('backup.restore')}</button>
        </div>
        {file && (
          <p className="muted">
            {t('backup.nameCountCameraSExported', { name: file.name, count: n, date: new Date(file.data.exported_at).toLocaleString(locale) })}{' '}
            {withPass ? t('backup.includesPasswords') : t('backup.noPasswordsExistingCamerasKeep')}
          </p>
        )}
        {msg && <div className={'msg ' + msg.kind}>{msg.text}</div>}
        <p className="muted">{t('backup.camerasFromTheConfigurationFile')}</p>
      </section>

      {info?.auth && <Tokens />}

      <section className="card">
        <h2>{t('backup.system')}</h2>
        {info ? (
          <table>
            <tbody>
              <tr><td className="muted">{t('backup.version')}</td><td>{info.version}</td></tr>
              <tr><td className="muted">{t('backup.recordings')}</td><td><code>{info.recordings_dir}</code>{status(health?.recordings)}</td></tr>
              {health?.cameras.map(c => (
                <tr key={c.camera}><td className="muted">{c.camera}</td><td><code>{c.path}</code>{status(c)}</td></tr>
              ))}
              <tr><td className="muted">{t('backup.database')}</td><td><code>{info.db_path}</code>{status(health?.database)}</td></tr>
              <tr><td className="muted">{t('backup.dataSnapshotsEvents')}</td><td><code>{info.data_dir}</code></td></tr>
              <tr><td className="muted">{t('backup.newCameras')}</td><td>{t(info.record_default ? 'backup.startRecordingRecord' : 'backup.startWithoutRecording')}</td></tr>
              <tr><td className="muted">{t('backup.retention')}</td><td>{info.retention_days} {t('backup.days')}{info.max_disk_gb ? t('backup.limitSizeGb', { size: info.max_disk_gb }) : ''}</td></tr>
              <tr><td className="muted">{t('backup.homeAssistantMqtt')}</td><td>{t(info.mqtt ? 'backup.configured' : 'backup.off')}</td></tr>
            </tbody>
          </table>
        ) : <span className="spin" />}
        <div className="row" style={{ marginTop: 10 }}>
          <button disabled={checking} onClick={check}>{checking && <span className="spin" />}{t('backup.verifyPaths')}</button>
        </div>
        {checkError && <div className="msg bad">{checkError}</div>}
        <p className="muted">{t('backup.theGlobalRecordingsFolderIs')}</p>
      </section>
    </div>
  )
}
