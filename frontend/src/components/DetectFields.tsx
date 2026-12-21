import type { DetectSettings } from '../api'
import { useI18n, type TKey } from '../i18n'

export const DETECT_OBJECTS = ['person', 'animal'] as const

// The four detection options, used for the default and for each camera.
export function DetectFields({ value, onChange }: { value: DetectSettings; onChange: (v: DetectSettings) => void }) {
  const { t } = useI18n()
  const set = (patch: Partial<DetectSettings>) => onChange({ ...value, ...patch })
  const check = { flexDirection: 'row', alignItems: 'center', gap: 8 } as const
  return (
    <div className="form">
      <label className="f">{t('detect.mode')}
        <select value={value.mode} onChange={e => set({ mode: e.target.value as DetectSettings['mode'] })}>
          <option value="off">{t('detect.off')}</option>
          <option value="label">{t('detect.label')}</option>
          <option value="filter">{t('detect.filter')}</option>
        </select>
      </label>
      {value.mode !== 'off' && (
        <>
          {DETECT_OBJECTS.map(o => (
            <label key={o} className="f" style={check}>
              <input type="checkbox" checked={value.objects.includes(o)}
                onChange={e => set({ objects: DETECT_OBJECTS.filter(x => (x === o ? e.target.checked : value.objects.includes(x))) })} />
              {t(('detect.' + o) as TKey)}
            </label>
          ))}
          <label className="f">{t('detect.minConfidence')}
            <input type="number" min="1" max="100" required value={value.min_confidence || ''}
              onChange={e => set({ min_confidence: Number(e.target.value) })} />
          </label>
          <label className="f" style={check}>
            <input type="checkbox" checked={value.alarm_only_on_match} onChange={e => set({ alarm_only_on_match: e.target.checked })} />
            {t('detect.alarmOnlyOnMatch')}
          </label>
        </>
      )}
    </div>
  )
}
