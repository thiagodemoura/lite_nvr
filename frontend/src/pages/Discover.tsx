import { useEffect, useState } from 'react'
import { api, CameraInput, FoundDevice, maskUrl, StreamCandidate, StreamsResult, TestResult } from '../api'
import { go } from '../App'
import { CameraForm, emptyCamera, splitCreds } from '../components/CameraForm'
import { useI18n } from '../i18n'

type TestState = Record<string, TestResult | 'busy'>

export function DiscoverPage({ onSaved }: { onSaved: () => void }) {
  const { t } = useI18n()
  // 1. search
  const [subnet, setSubnet] = useState('')
  const [scanning, setScanning] = useState(false)
  const [devices, setDevices] = useState<FoundDevice[] | null>(null)
  const [scanErr, setScanErr] = useState('')
  const [manualIp, setManualIp] = useState('')
  // 2. access
  const [device, setDevice] = useState<FoundDevice | null>(null)
  const [user, setUser] = useState('admin')
  const [pass, setPass] = useState('')
  const [onvif, setOnvif] = useState('')
  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<StreamsResult | null>(null)
  const [streams, setStreams] = useState<StreamCandidate[]>([])
  const [custom, setCustom] = useState('')
  const [tests, setTests] = useState<TestState>({})
  const [main, setMain] = useState('')
  const [sub, setSub] = useState('')
  // 3. save
  const [saved, setSaved] = useState('')

  useEffect(() => { api.discoveryDefaults().then(d => setSubnet(s => s || d.subnet)).catch(() => {}) }, [])

  const scan = async () => {
    setScanning(true); setScanErr(''); setDevices(null)
    try { const r = await api.scan(subnet.trim()); setDevices(r.devices); setSubnet(r.subnet) }
    catch (e) { setScanErr((e as Error).message) }
    finally { setScanning(false) }
  }

  const configure = (d: FoundDevice) => {
    setDevice(d); setOnvif(d.onvif || ''); setResult(null); setStreams([]); setTests({}); setMain(''); setSub(''); setSaved('')
    setTimeout(() => document.getElementById('step2')?.scrollIntoView({ behavior: 'smooth' }), 50)
  }

  const findStreams = async () => {
    if (!device) return
    setLoading(true)
    try {
      const r = await api.streams({ ip: device.ip, onvif: onvif.trim(), user, password: pass })
      setResult(r); setStreams(r.streams); setTests({})
    } catch (e) { setResult({ onvif_error: (e as Error).message, streams: [] }) }
    finally { setLoading(false) }
  }

  const test = async (url: string) => {
    setTests(t => ({ ...t, [url]: 'busy' }))
    try {
      const r = await api.test(url)
      setTests(t => ({ ...t, [url]: r }))
      if (r.ok) {
        // the first one that works becomes the main stream; the next different one, the secondary
        setMain(m => m || url)
        setSub(s => s || (main && main !== url ? url : s))
      }
    } catch (e) { setTests(t => ({ ...t, [url]: { ok: false, error: (e as Error).message } })) }
  }

  const addCustom = () => {
    if (!custom.trim()) return
    setStreams(s => [{ label: t('discover.enteredUrl'), url: custom.trim(), source: 'manual' }, ...s]); setCustom('')
  }

  const onvifCount = streams.filter(s => s.source === 'onvif').length
  const m = splitCreds(main), s = splitCreds(sub || main)
  const initial: CameraInput = { ...emptyCamera, record_url: m.url, sub_url: s.url, username: m.user || user, password: m.pass || pass }

  return (
    <div className="page narrow">
      <h1>{t('discover.discoverCameras')}</h1>

      <section className="card">
        <h2><span className="step">1</span> {t('common.discoverOnNetwork')}</h2>
        <div className="row">
          <label className="f">{t('discover.subnet')}<input value={subnet} placeholder="192.168.1.0/24" onChange={e => setSubnet(e.target.value)} size={18} /></label>
          <button className="primary" disabled={scanning} onClick={scan}>{scanning && <span className="spin" />}{t('common.discover')}</button>
          <span className="muted" style={{ alignSelf: 'center' }}>{t('discover.or')}</span>
          <label className="f">{t('discover.cameraIp')}<input value={manualIp} placeholder="192.168.1.50" onChange={e => setManualIp(e.target.value)} size={15} /></label>
          <button disabled={!manualIp.trim()} onClick={() => configure({ ip: manualIp.trim(), ports: [] })}>{t('discover.configure')}</button>
        </div>
        <p className="muted">{t('discover.searchesForOnvifCamerasAnd')}</p>
        {scanErr && <div className="msg bad">{scanErr}</div>}
        {devices?.length === 0 && (
          <div className="msg info">
            {t('discover.nothingFoundOnSubnetIn', { subnet })}
          </div>
        )}
        {!!devices?.length && (
          <table style={{ marginTop: 10 }}>
            <thead><tr><th>IP</th><th>{t('discover.details')}</th><th /></tr></thead>
            <tbody>
              {devices.map(d => (
                <tr key={d.ip}>
                  <td><b>{d.ip}</b></td>
                  <td>
                    {d.onvif && <span className="ok">ONVIF </span>}
                    {[d.name, d.model].filter(Boolean).join(' · ')}{' '}
                    {d.ports.length > 0 && <span className="muted">{t('discover.portPorts', { ports: d.ports.join(', ') })}</span>}
                    {d.configured && <div className="warn">{t('discover.alreadyConfiguredAsName', { name: d.configured })}</div>}
                  </td>
                  <td style={{ textAlign: 'right' }}><button onClick={() => configure(d)}>{t('discover.configure')}</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {device && (
        <section className="card" id="step2">
          <h2><span className="step">2</span> {t('discover.connectToDevice', { device: `${device.ip}${device.name ? ` (${device.name})` : ''}` })}</h2>
          <div className="row">
            <label className="f">{t('common.username')}<input value={user} onChange={e => setUser(e.target.value)} size={12} /></label>
            <label className="f">{t('common.passwordAccessKey')}<input type="password" autoComplete="off" value={pass} onChange={e => setPass(e.target.value)} size={16} /></label>
            <label className="f grow">{t('discover.onvifAddressOptional')}<input value={onvif} placeholder="http://IP/onvif/device_service" onChange={e => setOnvif(e.target.value)} /></label>
            <button className="primary" disabled={loading} onClick={findStreams}>{loading && <span className="spin" />}{t('discover.findStreams')}</button>
          </div>
          <p className="muted">{t('discover.forIntelbrasMiboCamerasUse')}</p>

          {result && (onvifCount > 0
            ? <div className="msg ok">{t('discover.onvifRespondedDetailsCountStream', { details: result.manufacturer ? `${result.manufacturer} ${result.model ?? ''}`.trim() : t('discover.noResponse'), count: onvifCount })}</div>
            : <div className="msg info">{t('discover.onvifDidNotRespondError', { error: result.onvif_error || t('discover.noResponse') })}</div>)}

          <div className="streams">
            {streams.map(st => {
              const testResult = tests[st.url]
              return (
                <div key={st.url} className={'stream' + (main === st.url || sub === st.url ? ' picked' : '')}>
                  <div>
                    <b>{st.label}</b> {st.source === 'onvif' && <span className="ok">ONVIF</span>}{' '}
                    {st.width ? <span className="muted">{st.width}×{st.height} {st.codec}</span> : null}
                    <div className="url">{maskUrl(st.url)}</div>
                    {testResult === 'busy' && <div className="muted"><span className="spin" />{t('common.connectingUpTo15Seconds')}</div>}
                    {testResult && testResult !== 'busy' && (testResult.ok
                      ? <div><span className="ok">{t('common.working')}</span> <span className="muted">{testResult.width}×{testResult.height} {testResult.codec}{testResult.codec === 'hevc' ? t('discover.h265UsesMoreCpu') : ''}</span><img className="thumb" src={testResult.image} alt="" /></div>
                      : <div className="bad">{testResult.error}</div>)}
                  </div>
                  <div>
                    <div style={{ textAlign: 'right' }}><button onClick={() => test(st.url)}>{t('common.test')}</button></div>
                    <div className="pick" style={{ marginTop: 8 }}>
                      <label><input type="radio" checked={main === st.url} onChange={() => setMain(st.url)} /> {t('discover.mainStream')}</label>
                      <label><input type="radio" checked={sub === st.url} onChange={() => setSub(st.url)} /> {t('discover.substream')}</label>
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
          {result && (
            <div className="row" style={{ marginTop: 10 }}>
              <label className="f grow">{t('discover.otherUrl')}<input value={custom} placeholder="rtsp://usuario:senha@IP:554/caminho" onChange={e => setCustom(e.target.value)} /></label>
              <button onClick={addCustom}>{t('discover.addToList')}</button>
            </div>
          )}
        </section>
      )}

      {device && main && (
        <section className="card">
          <h2><span className="step">3</span> {t('common.saveCamera')}</h2>
          {saved
            ? <div className="msg ok">{t('discover.cameraNameSavedAndConnecting', { name: saved })} <a href="#/">{t('discover.viewCameras')}</a> {t('discover.orDiscoverAnotherCameraAbove')}</div>
            : <CameraForm key={main + '|' + sub} initial={initial} isNew submitLabel={t('common.saveCamera')}
                onSubmit={async c => { await api.addCamera(c); setSaved(c.title || c.name || ''); onSaved() }} />}
          <p className="muted">{t('discover.recordingFollowsTheServerDefault')}</p>
        </section>
      )}
    </div>
  )
}

export const goHome = () => go('/')
