import { useEffect, useState } from 'react'
import { api, CameraInput, FoundDevice, maskUrl, StreamCandidate, StreamsResult, TestResult } from '../api'
import { go } from '../App'
import { CameraForm, emptyCamera, splitCreds } from '../components/CameraForm'

type TestState = Record<string, TestResult | 'busy'>

export function DiscoverPage({ onSaved }: { onSaved: () => void }) {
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
    setStreams(s => [{ label: 'URL informada', url: custom.trim(), source: 'manual' }, ...s]); setCustom('')
  }

  const onvifCount = streams.filter(s => s.source === 'onvif').length
  const m = splitCreds(main), s = splitCreds(sub || main)
  const initial: CameraInput = { ...emptyCamera, record_url: m.url, sub_url: s.url, username: m.user || user, password: m.pass || pass }

  return (
    <div className="page narrow">
      <h1>Procurar câmeras</h1>

      <section className="card">
        <h2><span className="step">1</span> Procurar na rede</h2>
        <div className="row">
          <label className="f">Sub-rede<input value={subnet} placeholder="192.168.1.0/24" onChange={e => setSubnet(e.target.value)} size={18} /></label>
          <button className="primary" disabled={scanning} onClick={scan}>{scanning && <span className="spin" />}Procurar</button>
          <span className="muted" style={{ alignSelf: 'center' }}>ou</span>
          <label className="f">IP da câmera<input value={manualIp} placeholder="192.168.1.50" onChange={e => setManualIp(e.target.value)} size={15} /></label>
          <button disabled={!manualIp.trim()} onClick={() => configure({ ip: manualIp.trim(), ports: [] })}>Configurar</button>
        </div>
        <p className="muted">Procura câmeras ONVIF e aparelhos com a porta RTSP (554) aberta. Leva até 30 s.</p>
        {scanErr && <div className="msg bad">{scanErr}</div>}
        {devices?.length === 0 && (
          <div className="msg info">
            Nada encontrado em {subnet}. No Kubernetes, a busca ONVIF (multicast) só funciona com <code>hostNetwork</code>;
            a varredura da porta 554 funciona se o pod alcança a rede de casa. Você também pode informar o IP direto.
          </div>
        )}
        {!!devices?.length && (
          <table style={{ marginTop: 10 }}>
            <thead><tr><th>IP</th><th>Detalhes</th><th /></tr></thead>
            <tbody>
              {devices.map(d => (
                <tr key={d.ip}>
                  <td><b>{d.ip}</b></td>
                  <td>
                    {d.onvif && <span className="ok">ONVIF </span>}
                    {[d.name, d.model].filter(Boolean).join(' · ')}{' '}
                    {d.ports.length > 0 && <span className="muted">porta {d.ports.join(', ')}</span>}
                    {d.configured && <div className="warn">já cadastrada como “{d.configured}”</div>}
                  </td>
                  <td style={{ textAlign: 'right' }}><button onClick={() => configure(d)}>Configurar</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {device && (
        <section className="card" id="step2">
          <h2><span className="step">2</span> Acessar {device.ip}{device.name ? ` (${device.name})` : ''}</h2>
          <div className="row">
            <label className="f">Usuário<input value={user} onChange={e => setUser(e.target.value)} size={12} /></label>
            <label className="f">Senha / chave de acesso<input type="password" autoComplete="off" value={pass} onChange={e => setPass(e.target.value)} size={16} /></label>
            <label className="f grow">Endereço ONVIF (opcional)<input value={onvif} placeholder="http://IP/onvif/device_service" onChange={e => setOnvif(e.target.value)} /></label>
            <button className="primary" disabled={loading} onClick={findStreams}>{loading && <span className="spin" />}Buscar fluxos</button>
          </div>
          <p className="muted">Nas câmeras Intelbras Mibo, use <b>admin</b> e a <b>chave de acesso</b> (no app ou na etiqueta da câmera).</p>

          {result && (onvifCount > 0
            ? <div className="msg ok">ONVIF respondeu{result.manufacturer ? `: ${result.manufacturer} ${result.model ?? ''}` : ''}. {onvifCount} fluxo(s). Teste para confirmar.</div>
            : <div className="msg info">ONVIF não respondeu ({result.onvif_error || 'sem resposta'}). Abaixo, endereços comuns por fabricante: teste para ver qual funciona.</div>)}

          <div className="streams">
            {streams.map(st => {
              const t = tests[st.url]
              return (
                <div key={st.url} className={'stream' + (main === st.url || sub === st.url ? ' picked' : '')}>
                  <div>
                    <b>{st.label}</b> {st.source === 'onvif' && <span className="ok">ONVIF</span>}{' '}
                    {st.width ? <span className="muted">{st.width}×{st.height} {st.codec}</span> : null}
                    <div className="url">{maskUrl(st.url)}</div>
                    {t === 'busy' && <div className="muted"><span className="spin" />Conectando (até 15 s)…</div>}
                    {t && t !== 'busy' && (t.ok
                      ? <div><span className="ok">Funciona</span> <span className="muted">{t.width}×{t.height} {t.codec}{t.codec === 'hevc' ? ' (H.265: ao vivo gasta mais CPU)' : ''}</span><img className="thumb" src={t.image} alt="" /></div>
                      : <div className="bad">{t.error}</div>)}
                  </div>
                  <div>
                    <div style={{ textAlign: 'right' }}><button onClick={() => test(st.url)}>Testar</button></div>
                    <div className="pick" style={{ marginTop: 8 }}>
                      <label><input type="radio" checked={main === st.url} onChange={() => setMain(st.url)} /> principal</label>
                      <label><input type="radio" checked={sub === st.url} onChange={() => setSub(st.url)} /> secundário</label>
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
          {result && (
            <div className="row" style={{ marginTop: 10 }}>
              <label className="f grow">Outra URL<input value={custom} placeholder="rtsp://usuario:senha@IP:554/caminho" onChange={e => setCustom(e.target.value)} /></label>
              <button onClick={addCustom}>Adicionar à lista</button>
            </div>
          )}
        </section>
      )}

      {device && main && (
        <section className="card">
          <h2><span className="step">3</span> Salvar câmera</h2>
          {saved
            ? <div className="msg ok">Câmera “{saved}” salva e já conectando. <a href="#/">Ver câmeras</a> · ou procure a próxima acima.</div>
            : <CameraForm key={main + '|' + sub} initial={initial} isNew submitLabel="Salvar câmera"
                onSubmit={async c => { await api.addCamera(c); setSaved(c.title || c.name || ''); onSaved() }} />}
          <p className="muted">A gravação segue o padrão do servidor (desligada, a menos que ele tenha sido iniciado com <code>-record</code>). Dá para ligar por câmera na tela inicial ou no Home Assistant.</p>
        </section>
      )}
    </div>
  )
}

export const goHome = () => go('/')
