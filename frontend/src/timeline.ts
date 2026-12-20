import type { Segment } from './api'

const DAY_MS = 24 * 3600 * 1000

// "14:32" ou "14:32:07" -> segundos desde a meia-noite; null se não for uma hora válida.
export function parseClock(text: string): number | null {
  const m = /^(\d{1,2}):(\d{2})(?::(\d{2}))?$/.exec(text.trim())
  if (!m) return null
  const [h, min, sec] = [Number(m[1]), Number(m[2]), Number(m[3] ?? 0)]
  return h > 23 || min > 59 || sec > 59 ? null : h * 3600 + min * 60 + sec
}

// Meia-noite local de "YYYY-MM-DD", em ms.
export function dayStartMs(date: string): number {
  const [y, mo, d] = date.split('-').map(Number)
  return new Date(y, mo - 1, d).getTime()
}

const ms = (iso: string) => new Date(iso).getTime()

// Arquivo já fechado que contém o instante, e o ponto (em segundos) dentro dele.
export function segmentAt(segs: Segment[], at: number): { seg: Segment; offset: number } | null {
  const seg = segs.find(s => !s.recording && ms(s.start) <= at && ms(s.end) >= at)
  return seg ? { seg, offset: (at - ms(seg.start)) / 1000 } : null
}

// O arquivo seguinte no tempo (a lista da API vem do mais novo para o mais antigo).
export function nextSegment(segs: Segment[], current: Segment): Segment | null {
  const later = segs.filter(s => !s.recording && ms(s.start) >= ms(current.end) - 1000 && s.file !== current.file)
  later.sort((a, b) => ms(a.start) - ms(b.start))
  return later[0] ?? null
}

export interface Span { left: number; width: number; motion: boolean }

// Faixas (em % do dia) para desenhar onde há gravação.
export function barSpans(segs: Segment[], dayStart: number): Span[] {
  const out: Span[] = []
  for (const s of segs) {
    const from = Math.max(ms(s.start), dayStart)
    const to = Math.min(s.recording ? Date.now() : ms(s.end), dayStart + DAY_MS)
    if (to <= from) continue
    out.push({ left: ((from - dayStart) / DAY_MS) * 100, width: ((to - from) / DAY_MS) * 100, motion: s.motion })
  }
  return out
}
