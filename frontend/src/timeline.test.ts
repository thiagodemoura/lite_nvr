import { describe, expect, it } from 'vitest'
import { barSpans, dayStartMs, nextSegment, parseClock, previousSegment, relativeSeek, segmentAt, SPEEDS, stepSpeed } from './timeline'
import type { Segment } from './api'

const seg = (start: string, end: string, extra: Partial<Segment> = {}): Segment =>
  ({ file: start + '.mp4', start, end, size: 1, recording: false, motion: false, ...extra }) as Segment

// Local day 2026-12-20; the segment dates are built in the same time zone as the test.
const at = (h: number, m = 0, s = 0) => new Date(2026, 11, 20, h, m, s).toISOString()

describe('parseClock', () => {
  it('accepts hh:mm and hh:mm:ss', () => {
    expect(parseClock('14:32')).toBe(14 * 3600 + 32 * 60)
    expect(parseClock('14:32:07')).toBe(14 * 3600 + 32 * 60 + 7)
    expect(parseClock(' 9:05 ')).toBe(9 * 3600 + 5 * 60)
  })
  it('rejects invalid times', () => {
    for (const bad of ['', '25:00', '12:60', '12:30:61', 'abc', '12', '12:3x']) expect(parseClock(bad)).toBeNull()
  })
})

describe('segmentAt', () => {
  const segs = [seg(at(10, 5), at(10, 10)), seg(at(10, 0), at(10, 5)), seg(at(9, 55), at(10, 0), { recording: true })]
  it('finds the file containing the instant and the point inside it', () => {
    const hit = segmentAt(segs, new Date(at(10, 7, 30)).getTime())
    expect(hit?.seg.start).toBe(at(10, 5))
    expect(hit?.offset).toBe(150)
  })
  it('returns null in a gap or in a file still being recorded', () => {
    expect(segmentAt(segs, new Date(at(9, 57)).getTime())).toBeNull()
    expect(segmentAt(segs, new Date(at(11, 0)).getTime())).toBeNull()
  })
})

describe('nextSegment', () => {
  const segs = [seg(at(10, 10), at(10, 15)), seg(at(10, 5), at(10, 10)), seg(at(10, 0), at(10, 5))]
  it('returns the next file in time, even with the list in descending order', () => {
    expect(nextSegment(segs, segs[2])?.start).toBe(at(10, 5))
    expect(nextSegment(segs, segs[1])?.start).toBe(at(10, 10))
  })
  it('returns null for the last one and ignores what is still being recorded', () => {
    expect(nextSegment(segs, segs[0])).toBeNull()
    expect(nextSegment([seg(at(10, 0), at(10, 5)), seg(at(10, 5), at(10, 10), { recording: true })], seg(at(10, 0), at(10, 5)))).toBeNull()
  })
})

describe('barSpans', () => {
  it('converts files into percentage spans of the day, marking motion', () => {
    const day = dayStartMs('2026-12-20')
    const spans = barSpans([seg(at(6), at(12), { motion: true }), seg(at(18), at(19))], day)
    expect(spans[0]).toMatchObject({ left: 25, width: 25, motion: true })
    expect(spans[1]).toMatchObject({ left: 75, motion: false })
    expect(spans[1].width).toBeCloseTo(100 / 24, 5)
  })
  it('clips what runs past midnight', () => {
    const day = dayStartMs('2026-12-20')
    const [s] = barSpans([seg(at(23, 30), new Date(2026, 11, 21, 0, 30).toISOString())], day)
    expect(s.left + s.width).toBeCloseTo(100, 5)
  })
})

describe('previousSegment', () => {
  const a = seg(at(10, 0), at(10, 5)), b = seg(at(10, 5), at(10, 10)), live = seg(at(10, 10), at(10, 12), { recording: true })
  const segs = [live, b, a] // the API list comes newest first
  it('returns the file just before, ignoring the one still being written', () => {
    expect(previousSegment(segs, b)?.file).toBe(a.file)
    expect(previousSegment(segs, live)?.file).toBe(b.file)
  })
  it('returns null for the first file', () => {
    expect(previousSegment(segs, a)).toBeNull()
  })
})

describe('stepSpeed', () => {
  it('moves through the speed list and stops at both ends', () => {
    expect(stepSpeed(1, 1)).toBe(1.5)
    expect(stepSpeed(1, -1)).toBe(0.5)
    expect(stepSpeed(SPEEDS[SPEEDS.length - 1], 1)).toBe(SPEEDS[SPEEDS.length - 1])
    expect(stepSpeed(SPEEDS[0], -1)).toBe(SPEEDS[0])
  })
  it('snaps an unknown speed to the nearest step before moving', () => {
    expect(stepSpeed(1.2, 1)).toBe(1.5)
  })
})

describe('relativeSeek', () => {
  const a = seg(at(10, 0), at(10, 5)) // 300 s
  const b = seg(at(10, 5), at(10, 10))
  const segs = [b, a]
  it('stays inside the file when the target is inside it', () => {
    expect(relativeSeek(segs, a, 100, 10)).toEqual({ seg: a, offset: 110 })
    expect(relativeSeek(segs, a, 100, -10)).toEqual({ seg: a, offset: 90 })
  })
  it('crosses into the next file when going past the end', () => {
    expect(relativeSeek(segs, a, 295, 10)).toEqual({ seg: b, offset: 5 })
  })
  it('crosses into the previous file when going before the start', () => {
    expect(relativeSeek(segs, b, 4, -10)).toEqual({ seg: a, offset: 294 })
  })
  it('clamps at the very start and the very end of the day', () => {
    expect(relativeSeek(segs, a, 4, -10)).toEqual({ seg: a, offset: 0 })
    expect(relativeSeek(segs, b, 296, 10)).toEqual({ seg: b, offset: 300 })
  })
})
