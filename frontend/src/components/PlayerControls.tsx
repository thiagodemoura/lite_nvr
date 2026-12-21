import { SKIP_SECONDS } from '../timeline'
import { useI18n } from '../i18n'

export interface PlayerControlsProps {
  playing: boolean
  speed: number
  canPrev: boolean
  canNext: boolean
  onToggle: () => void
  onSkip: (seconds: number) => void
  onPrev: () => void
  onNext: () => void
  onSlower: () => void
  onFaster: () => void
}

// Play/pause, jumps, previous/next clip and playback speed for the recording player.
export function PlayerControls(p: PlayerControlsProps) {
  const { t } = useI18n()
  return (
    <div className="pcontrols" role="group" aria-label={t('history.speed')}>
      <button onClick={p.onPrev} disabled={!p.canPrev} title={t('history.previousClip')} aria-label={t('history.previousClip')}>⏮</button>
      <button onClick={() => p.onSkip(-SKIP_SECONDS)} title={t('history.backSeconds', { seconds: SKIP_SECONDS })} aria-label={t('history.backSeconds', { seconds: SKIP_SECONDS })}>−{SKIP_SECONDS} s</button>
      <button className="primary" onClick={p.onToggle} title={p.playing ? t('history.pause') : t('history.play')} aria-label={p.playing ? t('history.pause') : t('history.play')}>{p.playing ? '⏸' : '▶'}</button>
      <button onClick={() => p.onSkip(SKIP_SECONDS)} title={t('history.forwardSeconds', { seconds: SKIP_SECONDS })} aria-label={t('history.forwardSeconds', { seconds: SKIP_SECONDS })}>+{SKIP_SECONDS} s</button>
      <button onClick={p.onNext} disabled={!p.canNext} title={t('history.nextClip')} aria-label={t('history.nextClip')}>⏭</button>
      <span className="pspeed">
        <button onClick={p.onSlower} title={t('history.slower')} aria-label={t('history.slower')}>−</button>
        <b title={t('history.speed')}>{p.speed}×</b>
        <button onClick={p.onFaster} title={t('history.faster')} aria-label={t('history.faster')}>+</button>
      </span>
    </div>
  )
}
