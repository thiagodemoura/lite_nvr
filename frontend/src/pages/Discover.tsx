import { useEffect, useState } from 'react'
import { api, CameraInput, FoundDevice, maskUrl, StreamCandidate, StreamsResult, TestResult } from '../api'
import { go } from '../App'
import { CameraForm, emptyCamera, splitCreds } from '../components/CameraForm'
import { useI18n } from '../i18n'

type TestState = Record<string, TestResult | 'busy'>

export function DiscoverPage({ onSaved }: { onSaved: () => void }) {
  const { t } = useI18n()
  // 1. busca
  const [subnet, setSubnet] = useState('')
  const [scanning, setScanning] = useState(false)
  const [devices, setDevices] = useState<FoundDevice[] | null>(null)
  const [scanErr, setScanErr] = useState('')
  const [manualIp, setManualIp] = useState('')
  // 2. acesso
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
  // 3. salvar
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
        // primeiro que funciona vira o principal; o próximo diferente, o secundário
        setMain(m => m || url)
        setSub(s => s || (main && main !== url ? url : s))
      }
    } catch (e) { setTests(t => ({ ...t, [url]: { ok: false, error: (e as Error).message } })) }
  }

  const addCustom = () => {
    if (!custom.trim()) return
    setStreams(s => [{ label: t('URL informada'), url: custom.trim(), source: 'manual' }, ...s]); setCustom('')
  }

  const onvifCount = streams.filter(s => s.source === 'onvif').length
  const m = splitCreds(main), s = splitCreds(sub || main)
  const initial: CameraInput = { ...emptyCamera, record_url: m.url, sub_url: s.url, username: m.user || user, password: m.pass || pass }

  return (
    <div className="page narrow">
      <h1>{t('Procurar câmeras')}</h1>

      <section className="card">
        <h2><span className="step">1</span> {t('Procurar na rede')}</h2>
        <div className="row">
          <label className="f">{t('Sub-rede')}<input value={subnet} placeholder="192.168.1.0/24" onChange={e => setSubnet(e.target.value)} size={18} /></label>
          <button className="primary" disabled={scanning} onClick={scan}>{scanning && <span className="spin" />}{t('Procurar')}</button>
          <span className="muted" style={{ alignSelf: 'center' }}>{t('ou')}</span>
          <label className="f">{t('IP da câmera')}<input value={manualIp} placeholder="192.168.1.50" onChange={e => setManualIp(e.target.value)} size={15} /></label>
          <button disabled={!manualIp.trim()} onClick={() => configure({ ip: manualIp.trim(), ports: [] })}>{t('Configurar')}</button>
        </div>
        <p className="muted">{t('Procura câmeras ONVIF e aparelhos com a porta RTSP (554) aberta. Leva até 30 s.')}</p>
        {scanErr && <div className="msg bad">{scanErr}</div>}
        {devices?.length === 0 && (
          <div className="msg info">
            {t('Nada encontrado em {subnet}. No Kubernetes, a busca ONVIF (multicast) só funciona com hostNetwork; a varredura da porta 554 funciona se o pod alcança a rede de casa. Você também pode informar o IP direto.', { subnet })}
          </div>
        )}
        {!!devices?.length && (
          <table style={{ marginTop: 10 }}>
            <thead><tr><th>IP</th><th>{t('Detalhes')}</th><th /></tr></thead>
            <tbody>
              {devices.map(d => (
                <tr key={d.ip}>
                  <td><b>{d.ip}</b></td>
                  <td>
                    {d.onvif && <span className="ok">ONVIF </span>}
                    {[d.name, d.model].filter(Boolean).join(' · ')}{' '}
                    {d.ports.length > 0 && <span className="muted">{t('porta {ports}', { ports: d.ports.join(', ') })}</span>}
                    {d.configured && <div className="warn">{t('já cadastrada como “{name}”', { name: d.configured })}</div>}
                  </td>
                  <td style={{ textAlign: 'right' }}><button onClick={() => configure(d)}>{t('Configurar')}</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {device && (
        <section className="card" id="step2">
          <h2><span className="step">2</span> {t('Acessar {device}', { device: `${device.ip}${device.name ? ` (${device.name})` : ''}` })}</h2>
          <div className="row">
            <label className="f">{t('Usuário')}<input value={user} onChange={e => setUser(e.target.value)} size={12} /></label>
            <label className="f">{t('Senha / chave de acesso')}<input type="password" autoComplete="off" value={pass} onChange={e => setPass(e.target.value)} size={16} /></label>
            <label className="f grow">{t('Endereço ONVIF (opcional)')}<input value={onvif} placeholder="http://IP/onvif/device_service" onChange={e => setOnvif(e.target.value)} /></label>
            <button className="primary" disabled={loading} onClick={findStreams}>{loading && <span className="spin" />}{t('Buscar fluxos')}</button>
          </div>
          <p className="muted">{t('Nas câmeras Intelbras Mibo, use admin e a chave de acesso (no app ou na etiqueta da câmera).')}</p>

          {result && (onvifCount > 0
            ? <div className="msg ok">{t('ONVIF respondeu: {details}. {count} fluxo(s). Teste para confirmar.', { details: result.manufacturer ? `${result.manufacturer} ${result.model ?? ''}`.trim() : t('sem resposta'), count: onvifCount })}</div>
            : <div className="msg info">{t('ONVIF não respondeu ({error}). Abaixo, endereços comuns por fabricante: teste para ver qual funciona.', { error: result.onvif_error || t('sem resposta') })}</div>)}

          <div className="streams">
            {streams.map(st => {
              const testResult = tests[st.url]
              return (
                <div key={st.url} className={'stream' + (main === st.url || sub === st.url ? ' picked' : '')}>
                  <div>
                    <b>{st.label}</b> {st.source === 'onvif' && <span className="ok">ONVIF</span>}{' '}
                    {st.width ? <span className="muted">{st.width}×{st.height} {st.codec}</span> : null}
                    <div className="url">{maskUrl(st.url)}</div>
                    {testResult === 'busy' && <div className="muted"><span className="spin" />{t('Conectando (até 15 s)…')}</div>}
                    {testResult && testResult !== 'busy' && (testResult.ok
                      ? <div><span className="ok">{t('Funciona')}</span> <span className="muted">{testResult.width}×{testResult.height} {testResult.codec}{testResult.codec === 'hevc' ? t(' (H.265: ao vivo gasta mais CPU)') : ''}</span><img className="thumb" src={testResult.image} alt="" /></div>
                      : <div className="bad">{testResult.error}</div>)}
                  </div>
                  <div>
                    <div style={{ textAlign: 'right' }}><button onClick={() => test(st.url)}>{t('Testar')}</button></div>
                    <div className="pick" style={{ marginTop: 8 }}>
                      <label><input type="radio" checked={main === st.url} onChange={() => setMain(st.url)} /> {t('principal')}</label>
                      <label><input type="radio" checked={sub === st.url} onChange={() => setSub(st.url)} /> {t('secundário')}</label>
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
          {result && (
            <div className="row" style={{ marginTop: 10 }}>
              <label className="f grow">{t('Outra URL')}<input value={custom} placeholder="rtsp://usuario:senha@IP:554/caminho" onChange={e => setCustom(e.target.value)} /></label>
              <button onClick={addCustom}>{t('Adicionar à lista')}</button>
            </div>
          )}
        </section>
      )}

      {device && main && (
        <section className="card">
          <h2><span className="step">3</span> {t('Salvar câmera')}</h2>
          {saved
            ? <div className="msg ok">{t('Câmera “{name}” salva e já conectando.', { name: saved })} <a href="#/">{t('Ver câmeras')}</a> {t('· ou procure a próxima acima.')}</div>
            : <CameraForm key={main + '|' + sub} initial={initial} isNew submitLabel={t('Salvar câmera')}
                onSubmit={async c => { await api.addCamera(c); setSaved(c.title || c.name || ''); onSaved() }} />}
          <p className="muted">{t('A gravação segue o padrão do servidor (desligada, a menos que ele tenha sido iniciado com -record). Dá para ligar por câmera na tela inicial ou no Home Assistant.')}</p>
        </section>
      )}
    </div>
  )
}

export const goHome = () => go('/')
