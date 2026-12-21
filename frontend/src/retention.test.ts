import { describe, expect, it } from 'vitest'
import { shortensRetention } from './retention'

const base = { default_days: 0, config_days: 7, cameras: [{ name: 'a', days: 0 }, { name: 'b', days: 30 }] }

describe('shortensRetention', () => {
  it('is false when nothing changes or retention grows', () => {
    expect(shortensRetention(base, { default_days: 0, cameras: { a: 0, b: 30 } })).toBe(false)
    expect(shortensRetention(base, { default_days: 10, cameras: { a: 8, b: 60 } })).toBe(false)
  })
  it('is true when a camera ends up with fewer days', () => {
    expect(shortensRetention(base, { default_days: 3, cameras: { a: 0, b: 30 } })).toBe(true)
    expect(shortensRetention(base, { default_days: 0, cameras: { a: 0, b: 0 } })).toBe(true)
    expect(shortensRetention(base, { default_days: 0, cameras: { a: 2, b: 30 } })).toBe(true)
  })
  it('counts the default even with no camera yet', () => {
    expect(shortensRetention({ default_days: 14, config_days: 7, cameras: [] }, { default_days: 0, cameras: {} })).toBe(true)
  })
})
