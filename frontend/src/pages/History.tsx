import { useEffect, useRef, useState } from 'react'
import { api, fmtTime, mediaUrl, MotionEvent, Segment, today } from '../api'
import type { Live } from '../App'
import { Toggles } from './Cameras'
import { useI18n, type TKey } from '../i18n'

type Tab = 'rec' | 'ev' | 'snap'
type Item = { key: string; label: React.ReactNode; detail: string; onClick?: () => void }

export function HistoryPage({ name, live }: { name: string; live: Live; query?: string }) {
  const { t, locale } = useI18n()
  const cam = live.cameras.find(c => c.name === name)
  const [date, setDate] = useState(today())
  const [tab, setTab] = useState<Tab>('rec')
  const [items, setItems] = useState<Item[] | null>(null)
  const [sel, setSel] = useState<string>('')
  const [media, setMedia] = useState<{ kind: 'video' | 'img' | 'none'; src: string; offset?: number }>({ kind: 'none', src: '' })
  const videoRef = useRef<HTMLVideoElement>(null)

  const duration = (start: string, end: string) => {
    const seconds = Math.max(0, Math.round((new Date(end).getTime() - new Date(start).getTime()) / 1000))
    return seconds >= 60
      ? t('history.minutesMinSecondsSec', { minutes: Math.floor(seconds / 60), seconds: seconds % 60 })
      : t('history.secondsSec', { seconds })
  }

  const play = (key: string, src: string, offset = 0) => { setSel(key); setMedia({ kind: 'video', src, offset }) }

  const jumpTo = async (key: string, start: string) => {
    const segs = await api.recordings(name, date)
    const timestamp = new Date(start).getTime()
    const seg = segs.find(s => !s.recording && new Date(s.start).getTime() <= timestamp && new Date(s.end).getTime() >= timestamp)
    setSel(key)
    if (!seg) { setMedia({ kind: 'none', src: t('history.noRecordingAtThisTime') }); return }
    play(key, mediaUrl(name, seg.file), Math.max(0, (timestamp - new Date(seg.start).getTime()) / 1000 - 3))
  }

  useEffect(() => {
    setItems(null)
    const load = async () => {
      if (tab === 'rec') {
        const segs: Segment[] = await api.recordings(name, date)
        setItems(segs.map(s => ({
          key: s.file,
          label: <>{fmtTime(s.start, locale)} {s.motion && <span className="tag">{t('history.motion')}</span>}</>,
          detail: s.recording ? t('history.recording') : `${duration(s.start, s.end)} · ${(s.size / 1048576).toFixed(1)} MB`,
          onClick: s.recording ? undefined : () => play(s.file, mediaUrl(name, s.file)),
        })))
      } else if (tab === 'ev') {
        const evs: MotionEvent[] = await api.events(name, date)
        setItems(evs.map(e => ({
          key: e.start,
          label: <>{fmtTime(e.start, locale)} {e.kind === 'motion' ? <span className="tag">{t('history.motion')}</span> : <span className="muted">{t('history.notAnalyzed')}</span>}</>,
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
  }, [name, date, tab, locale])

  return (
    <div className="page">
      <h1>
        <a href="#/">←</a> {cam?.title ?? name}
        {cam && !cam.record_enabled && <span className="tag blue">{t('history.recordingDisabled')}</span>}
      </h1>
      {cam && <div style={{ marginBottom: 12 }}><Toggles cam={cam} onChange={live.refresh} /></div>}
      <div className="row" style={{ marginBottom: 12 }}>
        <input type="date" value={date} onChange={e => setDate(e.target.value)} />
        <div className="tabs">
          {([['rec', 'backup.recordings'], ['ev', 'history.events'], ['snap', 'history.snapshots']] as [Tab, TKey][]).map(([tabKey, label]) => (
            <button key={tabKey} className={tab === tabKey ? 'sel' : ''} onClick={() => setTab(tabKey)}>{t(label)}</button>
          ))}
        </div>
      </div>
      <div className="hist">
        <div className="player">
          {media.kind === 'video' && (
            <video ref={videoRef} key={media.src} src={media.src} controls autoPlay playsInline
              onLoadedMetadata={e => { if (media.offset) e.currentTarget.currentTime = media.offset }} />
          )}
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
            </div>
          ))}
        </div>
      </div>
      {media.kind === 'video' && <p className="muted"><a href={media.src + '?download'}>{t('history.downloadThisClip')}</a></p>}
    </div>
  )
}
