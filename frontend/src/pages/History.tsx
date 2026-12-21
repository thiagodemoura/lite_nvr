import { useEffect, useRef, useState } from 'react'
import { api, fmtTime, liveUrl, mediaUrl, MotionEvent, Segment, today } from '../api'
import type { Live } from '../App'
import { Toggles } from './Cameras'
import { useI18n, type TKey } from '../i18n'
import { NowStamp } from '../components/NowStamp'
import { PlayerControls } from '../components/PlayerControls'
import { barSpans, dayStartMs, nextSegment, parseClock, previousSegment, relativeSeek, segmentAt, SKIP_SECONDS, stepSpeed } from '../timeline'

type Tab = 'rec' | 'ev' | 'snap'
type Item = { key: string; label: React.ReactNode; detail: string; onClick?: () => void; onDelete?: () => void }

export function HistoryPage({ name, live }: { name: string; live: Live; query?: string }) {
  const { t, locale } = useI18n()
  const cam = live.cameras.find(c => c.name === name)
  const [date, setDate] = useState(today())
  const [tab, setTab] = useState<Tab>('rec')
  const [items, setItems] = useState<Item[] | null>(null)
  const [sel, setSel] = useState<string>('')
  const [media, setMedia] = useState<{ kind: 'video' | 'img' | 'live' | 'none'; src: string; offset?: number; seg?: Segment }>({ kind: 'none', src: '' })
  const [segs, setSegs] = useState<Segment[]>([])
  const [clock, setClock] = useState<number | null>(null) // real instant of the frame that is playing
  const [goTo, setGoTo] = useState('')
  const [deleted, setDeleted] = useState(0) // bumped to reload the day after a deletion
  const [error, setError] = useState('')
  const videoRef = useRef<HTMLVideoElement>(null)
  const [playing, setPlaying] = useState(false)
  const [speed, setSpeed] = useState(1) // kept across clips

  const duration = (start: string, end: string) => {
    const seconds = Math.max(0, Math.round((new Date(end).getTime() - new Date(start).getTime()) / 1000))
    return seconds >= 60
      ? t('history.minutesMinSecondsSec', { minutes: Math.floor(seconds / 60), seconds: seconds % 60 })
      : t('history.secondsSec', { seconds })
  }

  const play = (key: string, seg: Segment, offset = 0) => {
    setSel(key); setClock(null); setMedia({ kind: 'video', src: mediaUrl(name, seg.file), offset, seg })
  }

  // Plays the recording at the requested instant; with no recording there, it says so instead of sitting idle.
  const seekTo = (key: string, at: number, lead = 0) => {
    const hit = segmentAt(segs, at)
    if (!hit) { setSel(key); setClock(null); setMedia({ kind: 'none', src: t('history.noRecordingAtThisTime') }); return }
    play(key, hit.seg, Math.max(0, hit.offset - lead))
  }

  const jumpTo = async (key: string, start: string) => {
    const fresh = await api.recordings(name, date)
    const hit = segmentAt(fresh, new Date(start).getTime())
    if (!hit) { setSel(key); setMedia({ kind: 'none', src: t('history.noRecordingAtThisTime') }); return }
    play(key, hit.seg, Math.max(0, hit.offset - 3))
  }

  const togglePlay = () => {
    const v = videoRef.current
    if (v) v.paused ? v.play().catch(() => {}) : v.pause()
  }
  // Jumps by `seconds`, crossing into the neighboring clip when the target is past either end.
  const skip = (seconds: number) => {
    const v = videoRef.current
    if (!v || !media.seg) return
    const r = relativeSeek(segs, media.seg, v.currentTime, seconds)
    if (r.seg.file === media.seg.file) v.currentTime = r.offset
    else play(r.seg.file, r.seg, r.offset)
  }
  const prevClip = media.seg ? previousSegment(segs, media.seg) : null
  const nextClip = media.seg ? nextSegment(segs, media.seg) : null
  const changeSpeed = (dir: 1 | -1) => {
    const s = stepSpeed(speed, dir)
    setSpeed(s)
    if (videoRef.current) videoRef.current.playbackRate = s
  }

  const remove = async (seg: Segment) => {
    if (!confirm(t('history.deleteRecordingFromTime', { time: fmtTime(seg.start, locale) }))) return
    setError('')
    try {
      await api.deleteRecording(name, seg.file)
      // close the player if it was showing the deleted file
      setMedia(m => (m.seg?.file === seg.file ? { kind: 'none', src: '' } : m))
      setClock(null)
    } catch (e) { setError((e as Error).message) }
    setDeleted(n => n + 1)
  }

  const goLive = () => { setSel(''); setClock(null); setMedia({ kind: 'live', src: liveUrl(name) }) }

  // Keyboard: space, arrows (±10 s), < and > (speed). Ignored while typing or on a focused control.
  useEffect(() => {
    if (media.kind !== 'video') return
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null
      if (el && /^(INPUT|SELECT|TEXTAREA|BUTTON|A)$/.test(el.tagName)) return
      if (e.ctrlKey || e.metaKey || e.altKey) return
      const actions: Record<string, () => void> = {
        ' ': togglePlay, ArrowLeft: () => skip(-SKIP_SECONDS), ArrowRight: () => skip(SKIP_SECONDS),
        '<': () => changeSpeed(-1), ',': () => changeSpeed(-1), '>': () => changeSpeed(1), '.': () => changeSpeed(1),
      }
      const act = actions[e.key]
      if (act) { e.preventDefault(); act() }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  const dayStart = dayStartMs(date)
  const onBar = (e: React.MouseEvent<HTMLDivElement>) => {
    const box = e.currentTarget.getBoundingClientRect()
    const frac = Math.min(1, Math.max(0, (e.clientX - box.left) / box.width))
    seekTo('bar', dayStart + frac * 24 * 3600 * 1000)
  }
  const submitGoTo = (e: React.FormEvent) => {
    e.preventDefault()
    const seconds = parseClock(goTo)
    if (seconds === null) { setSel(''); setClock(null); setMedia({ kind: 'none', src: t('history.invalidTime') }); return }
    seekTo('goto', dayStart + seconds * 1000)
  }
  const playhead = clock !== null ? ((clock - dayStart) / (24 * 3600 * 1000)) * 100 : null

  // The day's files feed the day bar and the search by time.
  useEffect(() => {
    api.recordings(name, date).then(setSegs).catch(() => setSegs([]))
  }, [name, date, deleted])

  useEffect(() => {
    setItems(null)
    const load = async () => {
      if (tab === 'rec') {
        const segs: Segment[] = await api.recordings(name, date)
        setItems(segs.map(s => ({
          key: s.file,
          label: <>{fmtTime(s.start, locale)} {s.motion && <span className="tag">{t('history.motion')}</span>}</>,
          detail: s.recording ? t('history.recording') : `${duration(s.start, s.end)} · ${(s.size / 1048576).toFixed(1)} MB`,
          onClick: s.recording ? undefined : () => play(s.file, s),
          onDelete: s.recording ? undefined : () => remove(s),
        })))
      } else if (tab === 'ev') {
        const evs: MotionEvent[] = await api.events(name, date)
        setItems(evs.map(e => ({
          key: e.start,
          label: <>{fmtTime(e.start, locale)} {e.kind === 'motion' ? <span className="tag">{t('history.motion')}</span> : <span className="muted">{t('history.notAnalyzed')}</span>}
            {[...new Set(e.labels?.map(l => (l === 'person' ? l : 'animal')))].map(l => <span key={l} className="tag blue">{t(l === 'person' ? 'detect.person' : 'detect.animal')}</span>)}</>,
          detail: duration(e.start, e.end),
          onClick: () => jumpTo(e.start, e.start),
        })))
      } else {
        const snaps = await api.snapshots(name, date)
        setItems(snaps.map(f => ({
          key: f,
          label: `${f.slice(9, 11)}:${f.slice(11, 13)}:${f.slice(13, 15)}`,
          detail: t('history.snapshot'),
          onClick: () => { setSel(f); setMedia({ kind: 'img', src: mediaUrl(name, f) }) },
        })))
      }
    }
    load().catch(() => setItems([]))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [name, date, tab, locale, deleted])

  return (
    <div className="page">
      <h1>
        <a href="#/">←</a> {cam?.title ?? name}
        {cam && !cam.record_enabled && <span className="tag blue">{t('history.recordingDisabled')}</span>}
      </h1>
      {cam && <div style={{ marginBottom: 12 }}><Toggles cam={cam} onChange={live.refresh} /></div>}
      <div className="row" style={{ marginBottom: 12 }}>
        <input type="date" value={date} onChange={e => setDate(e.target.value)} />
        {segs.length > 0 && (
          <form className="row" onSubmit={submitGoTo}>
            <input value={goTo} onChange={e => setGoTo(e.target.value)} placeholder="hh:mm:ss" size={8} aria-label={t('history.goToTime')} />
            <button type="submit">{t('history.go')}</button>
          </form>
        )}
        {cam?.enabled && cam.online && (
          <button className={media.kind === 'live' ? 'primary' : ''} onClick={goLive}>● {t('history.live')}</button>
        )}
        <div className="tabs">
          {([['rec', 'backup.recordings'], ['ev', 'history.events'], ['snap', 'history.snapshots']] as [Tab, TKey][]).map(([tabKey, label]) => (
            <button key={tabKey} className={tab === tabKey ? 'sel' : ''} onClick={() => setTab(tabKey)}>{t(label)}</button>
          ))}
        </div>
      </div>
      {segs.length > 0 && (
        <div className="daybar" onClick={onBar} title={t('history.clickToSeek')}>
          {barSpans(segs, dayStart).map((s, i) => (
            <i key={i} className={s.motion ? 'mv' : ''} style={{ left: `${s.left}%`, width: `${s.width}%` }} />
          ))}
          {playhead !== null && playhead >= 0 && playhead <= 100 && <b style={{ left: `${playhead}%` }} />}
          {[0, 6, 12, 18, 24].map(h => <span key={h} style={{ left: `${(h / 24) * 100}%` }}>{String(h).padStart(2, '0')}:00</span>)}
        </div>
      )}
      {error && <div className="msg bad">{error}</div>}
      <div className="hist">
        <div className="player">
          {media.kind === 'video' && (
            <video ref={videoRef} key={media.src} src={media.src} controls autoPlay playsInline
              onLoadedMetadata={e => { e.currentTarget.playbackRate = speed; if (media.offset) e.currentTarget.currentTime = media.offset }}
              onPlay={() => setPlaying(true)} onPause={() => setPlaying(false)}
              onTimeUpdate={e => { if (media.seg) setClock(new Date(media.seg.start).getTime() + e.currentTarget.currentTime * 1000) }}
              onEnded={() => { const next = media.seg && nextSegment(segs, media.seg); if (next) play(next.file, next) }} />
          )}
          {media.kind === 'video' && clock !== null && <div className="stamp">{new Date(clock).toLocaleString(locale)}</div>}
          {media.kind === 'live' && <><img key="live" src={media.src} alt={t('history.live')} /><NowStamp /></>}
          {media.kind === 'img' && <img src={media.src} alt={t('history.snapshot')} />}
          {media.kind === 'none' && <span>{media.src || t('history.selectAnItemFromThe')}</span>}
        </div>
        <div className="list">
          {items === null && <div className="empty"><span className="spin" />{t('common.loading')}</div>}
          {items?.length === 0 && <div className="empty">{t('history.nothingOnThisDay')}</div>}
          {items?.map(it => (
            <div key={it.key} className={'li' + (sel === it.key ? ' sel' : '')} onClick={it.onClick}
              style={{ cursor: it.onClick ? 'pointer' : 'default' }}>
              <span>{it.label}</span><span className="muted">{it.detail}</span>
              {it.onDelete && (
                <button className="del" title={t('history.deleteRecording')} aria-label={t('history.deleteRecording')}
                  onClick={e => { e.stopPropagation(); it.onDelete!() }}>🗑</button>
              )}
            </div>
          ))}
        </div>
      </div>
      {media.kind === 'video' && (
        <PlayerControls playing={playing} speed={speed} canPrev={!!prevClip} canNext={!!nextClip}
          onToggle={togglePlay} onSkip={skip} onPrev={() => prevClip && play(prevClip.file, prevClip)}
          onNext={() => nextClip && play(nextClip.file, nextClip)} onSlower={() => changeSpeed(-1)} onFaster={() => changeSpeed(1)} />
      )}
      {media.kind === 'video' && <p className="muted"><a href={media.src + '?download'}>{t('history.downloadThisClip')}</a></p>}
    </div>
  )
}
