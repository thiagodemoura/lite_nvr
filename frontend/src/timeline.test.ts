import { describe, expect, it } from 'vitest'
import { barSpans, dayStartMs, nextSegment, parseClock, segmentAt } from './timeline'
import type { Segment } from './api'

const seg = (start: string, end: string, extra: Partial<Segment> = {}): Segment =>
  ({ file: start + '.mp4', start, end, size: 1, recording: false, motion: false, ...extra }) as Segment

// Dia local 2026-12-20; as datas dos segmentos são montadas no mesmo fuso do teste.
const at = (h: number, m = 0, s = 0) => new Date(2026, 11, 20, h, m, s).toISOString()

describe('parseClock', () => {
  it('aceita hh:mm e hh:mm:ss', () => {
    expect(parseClock('14:32')).toBe(14 * 3600 + 32 * 60)
    expect(parseClock('14:32:07')).toBe(14 * 3600 + 32 * 60 + 7)
    expect(parseClock(' 9:05 ')).toBe(9 * 3600 + 5 * 60)
  })
  it('recusa horas inválidas', () => {
    for (const bad of ['', '25:00', '12:60', '12:30:61', 'abc', '12', '12:3x']) expect(parseClock(bad)).toBeNull()
  })
})

describe('segmentAt', () => {
  const segs = [seg(at(10, 5), at(10, 10)), seg(at(10, 0), at(10, 5)), seg(at(9, 55), at(10, 0), { recording: true })]
  it('acha o arquivo que contém o instante e o ponto dentro dele', () => {
    const hit = segmentAt(segs, new Date(at(10, 7, 30)).getTime())
    expect(hit?.seg.start).toBe(at(10, 5))
    expect(hit?.offset).toBe(150)
  })
  it('devolve null numa lacuna ou em arquivo ainda gravando', () => {
    expect(segmentAt(segs, new Date(at(9, 57)).getTime())).toBeNull()
    expect(segmentAt(segs, new Date(at(11, 0)).getTime())).toBeNull()
  })
})

describe('nextSegment', () => {
  const segs = [seg(at(10, 10), at(10, 15)), seg(at(10, 5), at(10, 10)), seg(at(10, 0), at(10, 5))]
  it('devolve o arquivo seguinte no tempo, mesmo com a lista em ordem decrescente', () => {
    expect(nextSegment(segs, segs[2])?.start).toBe(at(10, 5))
    expect(nextSegment(segs, segs[1])?.start).toBe(at(10, 10))
  })
  it('devolve null no último e ignora o que ainda está gravando', () => {
    expect(nextSegment(segs, segs[0])).toBeNull()
    expect(nextSegment([seg(at(10, 0), at(10, 5)), seg(at(10, 5), at(10, 10), { recording: true })], seg(at(10, 0), at(10, 5)))).toBeNull()
  })
})

describe('barSpans', () => {
  it('converte os arquivos em faixas percentuais do dia, marcando movimento', () => {
    const day = dayStartMs('2026-12-20')
    const spans = barSpans([seg(at(6), at(12), { motion: true }), seg(at(18), at(19))], day)
    expect(spans[0]).toMatchObject({ left: 25, width: 25, motion: true })
    expect(spans[1]).toMatchObject({ left: 75, motion: false })
    expect(spans[1].width).toBeCloseTo(100 / 24, 5)
  })
  it('corta o que passa da meia-noite', () => {
    const day = dayStartMs('2026-12-20')
    const [s] = barSpans([seg(at(23, 30), new Date(2026, 11, 21, 0, 30).toISOString())], day)
    expect(s.left + s.width).toBeCloseTo(100, 5)
  })
})
