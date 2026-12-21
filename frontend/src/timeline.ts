import type { Segment } from './api'

const DAY_MS = 24 * 3600 * 1000

// "14:32" or "14:32:07" -> seconds since midnight; null if it is not a valid time.
export function parseClock(text: string): number | null {
  const m = /^(\d{1,2}):(\d{2})(?::(\d{2}))?$/.exec(text.trim())
  if (!m) return null
  const [h, min, sec] = [Number(m[1]), Number(m[2]), Number(m[3] ?? 0)]
  return h > 23 || min > 59 || sec > 59 ? null : h * 3600 + min * 60 + sec
}

// Local midnight of "YYYY-MM-DD", in ms.
export function dayStartMs(date: string): number {
  const [y, mo, d] = date.split('-').map(Number)
  return new Date(y, mo - 1, d).getTime()
}

const ms = (iso: string) => new Date(iso).getTime()

// The closed file that contains the instant, and the point (in seconds) inside it.
export function segmentAt(segs: Segment[], at: number): { seg: Segment; offset: number } | null {
  const seg = segs.find(s => !s.recording && ms(s.start) <= at && ms(s.end) >= at)
  return seg ? { seg, offset: (at - ms(seg.start)) / 1000 } : null
}

// The next file in time (the API list comes newest first).
export function nextSegment(segs: Segment[], current: Segment): Segment | null {
  const later = segs.filter(s => !s.recording && ms(s.start) >= ms(current.end) - 1000 && s.file !== current.file)
  later.sort((a, b) => ms(a.start) - ms(b.start))
  return later[0] ?? null
}

export interface Span { left: number; width: number; motion: boolean }

// Spans (as % of the day) to draw where there is recording.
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

// The file just before (the API list comes newest first); the one still being written is never a "previous" target.
export function previousSegment(segs: Segment[], current: Segment): Segment | null {
  const earlier = segs.filter(s => !s.recording && ms(s.end) <= ms(current.start) + 1000 && s.file !== current.file)
  earlier.sort((a, b) => ms(b.start) - ms(a.start))
  return earlier[0] ?? null
}

export const SPEEDS = [0.5, 1, 1.5, 2, 4]
export const SKIP_SECONDS = 10

// One step faster (+1) or slower (-1); an unknown speed snaps to the nearest step first.
export function stepSpeed(current: number, dir: 1 | -1): number {
  let nearest = 0
  SPEEDS.forEach((s, i) => { if (Math.abs(s - current) < Math.abs(SPEEDS[nearest] - current)) nearest = i })
  return SPEEDS[Math.min(SPEEDS.length - 1, Math.max(0, nearest + dir))]
}

// Moves `delta` seconds from `at` (seconds into `seg`), crossing into the neighboring file when needed.
export function relativeSeek(segs: Segment[], seg: Segment, at: number, delta: number): { seg: Segment; offset: number } {
  const length = (s: Segment) => (ms(s.end) - ms(s.start)) / 1000
  const target = at + delta
  if (target < 0) {
    const prev = previousSegment(segs, seg)
    return prev ? { seg: prev, offset: Math.max(0, length(prev) + target) } : { seg, offset: 0 }
  }
  if (target > length(seg)) {
    const next = nextSegment(segs, seg)
    return next ? { seg: next, offset: Math.min(length(next), target - length(seg)) } : { seg, offset: length(seg) }
  }
  return { seg, offset: target }
}
