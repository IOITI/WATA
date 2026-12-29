// @vitest-environment node
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

import { beforeAll, describe, expect, it } from 'vitest'

import { leftBy, PINE_SCRIPTS, pineCandles, pineProvider } from '../src/test/pineRuns.ts'
import { fasterPinets, PINETS_FASTER_PATCHES, pinetsFaster } from './pinetsFaster.ts'
import { patchPinets } from './pinetsZoneFormat.ts'

const PINETS = join(dirname(createRequire(import.meta.url).resolve('pinets')), 'pinets.min.es.js')

type Moment = Record<'year' | 'month' | 'day' | 'hour' | 'minute' | 'second' | 'dayOfWeek', number>
type Fields = Record<string, unknown>

interface PineModule {
  PineTS: new (...given: unknown[]) => { run: (indicator: unknown) => Promise<unknown>; setAlertMode: (mode: string) => void }
  Indicator: new (source: string) => unknown
  Context: new (given: Fields) => Fields
  Series: new (...given: unknown[]) => Fields
  momentOf: (at: number, zone: string) => Moment
}

/** A build of PineTS for Node, two of its own things given with the rest, imported from a file of its own. */
async function pinetsOf(code: string): Promise<PineModule> {
  const folder = join(dirname(fileURLToPath(import.meta.url)), '..', 'node_modules', '.vite-temp')
  mkdirSync(folder, { recursive: true })
  const own = mkdtempSync(join(folder, 'pinets-'))
  const path = join(own, 'pinets.mjs')
  writeFileSync(path, `${code}\nexport{Bi as momentOf,y as Series};\n`)
  try {
    return (await import(/* @vite-ignore */ path)) as PineModule
  } finally {
    rmSync(own, { recursive: true, force: true })
  }
}

/** PineTS as every other copy of the admin has it, and as the runner alone has it. */
let before: PineModule
let after: PineModule

beforeAll(async () => {
  const build = patchPinets(readFileSync(PINETS, 'utf8'))
  before = await pinetsOf(build)
  after = await pinetsOf(fasterPinets(build))
})

describe('PineTS doing the same with less work', () => {
  it('has each change made once', () => {
    const build = patchPinets(readFileSync(PINETS, 'utf8'))
    const faster = fasterPinets(build)
    for (const patch of PINETS_FASTER_PATCHES) {
      expect(build).not.toContain(patch.replace)
      expect(faster).toContain(patch.replace)
    }
    // The runner's bundle is given both this and what every copy has.
    expect(pinetsFaster()).toMatchObject({ name: 'wata-pinets-faster' })
  })

  it('stops the build when PineTS is not the one these were written for', () => {
    const build = patchPinets(readFileSync(PINETS, 'utf8'))
    for (const patch of PINETS_FASTER_PATCHES) {
      expect(() => fasterPinets(build.replace(patch.find, ''))).toThrow(`pinets changed: "${patch.what}" expects its code once, found 0 times.`)
    }
    // Made twice, it would be made on its own work.
    expect(() => fasterPinets(fasterPinets(build))).toThrow('expects its code once')
  })

  // The scripts read together most of what PineTS runs; the bars go over Europe's clock change of 25 October 2026.
  it.each(Object.entries(PINE_SCRIPTS))('leaves at every bar what PineTS left: %s', { timeout: 30_000 }, async (_, source) => {
    const candles = pineCandles(300)
    const left = async ({ PineTS, Indicator }: PineModule) => {
      const pine = new PineTS(pineProvider(candles), 'US100', '15')
      pine.setAlertMode('all')
      return leftBy(await pine.run(new Indicator(source)))
    }
    const expected = await left(before)
    expect(Object.keys(expected).length).toBeGreaterThan(15)
    expect(await left(after)).toEqual(expected)
  })
})

describe('a context and a series', () => {
  const given = { marketData: [], source: null, tickerId: 'US100', timeframe: '5', limit: 10, inputs: { Length: 3 } }

  it('have the fields PineTS gives them, in its order, with its values', () => {
    const contexts = [before, after].map(({ Context }) => new Context({ ...given }))
    const series = [before, after].map(({ Series }) => [new Series([1, 2]), new Series([1, 2], 1), new Series(undefined)])

    expect(Object.keys(contexts[1])).toEqual(Object.keys(contexts[0]))
    expect(Object.keys(contexts[0]).length).toBeGreaterThan(40)
    for (const [name, value] of Object.entries(contexts[0])) {
      expect(typeof contexts[1][name], name).toBe(typeof value)
      if (value === null || typeof value !== 'object') expect(contexts[1][name], name).toBe(value)
      else expect(shape(contexts[1][name]), name).toEqual(shape(value))
      expect(Object.getOwnPropertyDescriptor(contexts[1], name), name).toMatchObject({ enumerable: true, configurable: true, writable: true })
    }
    expect(series[1].map(shape)).toEqual(series[0].map(shape))
    expect(Object.keys(series[1][0])).toEqual(['data', 'offset', 'beforeStart', 'varip'])
  })

  /** An object's own keys and plain values; what is an object, a function or asked for as it is read, by its kind alone. */
  function shape(value: unknown): unknown {
    if (value === null || typeof value !== 'object') return value
    return Object.entries(Object.getOwnPropertyDescriptors(value)).map(([key, held]) => {
      if (held.get) return [key, 'read when asked']
      return [key, held.value !== null && ['object', 'function'].includes(typeof held.value) ? typeof held.value : held.value]
    })
  }
})

describe('the date and time of a moment in a zone', () => {
  const ZONES = [
    'Europe/Paris', 'America/New_York', 'Asia/Kolkata', 'UTC', 'Etc/UTC', 'GMT', 'UTC+2', 'GMT-5:30', 'utc+13:45', 'Etc/GMT+5',
    // Half an hour of summer time; three quarters of an hour from its neighbours; west to east of the date line.
    'Australia/Lord_Howe', 'Asia/Kathmandu', 'Pacific/Apia', 'Pacific/Chatham',
    // What PineTS does not know is read as UTC.
    'Nowhere/At_All', '', ' Europe/Paris ',
  ]
  const MINUTE = 60_000

  const expectSame = (zone: string, moments: Iterable<number>) => {
    for (const at of moments) {
      const [said, expected] = [after.momentOf(at, zone), before.momentOf(at, zone)]
      if (JSON.stringify(said) !== JSON.stringify(expected)) expect({ zone, at, ...said }).toEqual({ zone, at, ...expected })
    }
  }

  function* every(step: number, from: number, to: number) {
    for (let at = from; at < to; at += step) yield at
  }

  it.each(ZONES)('is what PineTS says, every 150 minutes of two years: "%s"', { timeout: 30_000 }, (zone) => {
    expectSame(zone, every(150 * MINUTE + 1_001, Date.UTC(2025, 11, 1), Date.UTC(2027, 11, 1)))
  })

  it.each([
    ['Europe/Paris', Date.UTC(2026, 2, 29, 1)],
    ['Europe/Paris', Date.UTC(2026, 9, 25, 1)],
    ['America/New_York', Date.UTC(2026, 2, 8, 7)],
    ['America/New_York', Date.UTC(2026, 10, 1, 6)],
    ['Australia/Lord_Howe', Date.UTC(2026, 3, 4, 15)],
    // At one minute past midnight, inside a quarter of an hour.
    ['America/St_Johns', Date.UTC(2010, 2, 14, 3, 31)],
    ['America/St_Johns', Date.UTC(2010, 10, 7, 2, 31)],
    // From 44 minutes and 30 seconds behind; and a day that never was.
    ['Africa/Monrovia', Date.UTC(1972, 0, 7, 0, 44, 30)],
    ['Pacific/Apia', Date.UTC(2011, 11, 30, 10)],
  ])('is what PineTS says at each quarter of a minute around a change of the clocks: %s, %d', (zone, change) => {
    const around = [...every(15_000, change - 40 * MINUTE, change + 40 * MINUTE)]
    expectSame(zone, around)
    const ahead = (at: number) => {
      const is = after.momentOf(at, zone)
      return Date.UTC(is.year, is.month - 1, is.day, is.hour, is.minute, is.second) - at
    }
    // The clocks did change there.
    expect(ahead(change)).not.toBe(ahead(change - 1_000))
    // Asked again, from the last to the first, and each one twice.
    expectSame(zone, around.toReversed().flatMap((at) => [at, at]))
  })

  it('is what PineTS says of what is no whole millisecond, or of another century', () => {
    const moments = [
      0, -0, -1, -1_000, 999, 1_000, 0.5, 999.5, 20_999.9, 17_999_999.5, 1_797_000_000_123.75, 1_797_000_000_999.75, Date.UTC(1969, 11, 31, 23, 59, 59), Date.UTC(1890, 0, 1), Date.parse('0050-07-01T00:00:00Z'),
      Date.UTC(2099, 11, 31, 23, 59, 59, 999), Date.UTC(2100, 0, 1), Date.UTC(2150, 6, 1), 8.64e15, 8.64e15 + 1, NaN, Infinity, -Infinity,
    ]
    for (const zone of ZONES) expectSame(zone, moments)
    // A price given for a moment, behind UTC: 20.9999 seconds of 1970 are the 20th second there too.
    expect(after.momentOf(20_999.9, 'America/New_York')).toMatchObject({ year: 1969, hour: 19, minute: 0, second: 20 })
  })

  it('is what PineTS says of what is no number', () => {
    const given = [new Date(Date.UTC(2026, 11, 11, 14, 40)), '', '1797000000000', null, undefined, true] as unknown as number[]
    for (const zone of ZONES) expectSame(zone, given)
    // One that is changed is read anew.
    const date = new Date(Date.UTC(2026, 6, 1))
    expectSame('Europe/Paris', [date as unknown as number])
    date.setUTCHours(5)
    expectSame('Europe/Paris', [date as unknown as number])
  })

  it('goes on being right once it has kept as many quarters of an hour as it may', { timeout: 30_000 }, () => {
    // Fifty days, then the first again: a zone keeps forty-two.
    const from = Date.UTC(2026, 9, 1)
    expectSame('Europe/London', every(15 * MINUTE, from, from + 50 * 24 * 60 * MINUTE))
    expectSame('Europe/London', every(15 * MINUTE, from, from + 60 * MINUTE))
  })

  it('is one answer for all who ask it, which nobody may change', () => {
    const at = Date.UTC(2026, 9, 15, 12, 34, 56)
    expect(after.momentOf(at, 'Europe/Paris')).toBe(after.momentOf(at, 'Europe/Paris'))
    expect(Object.isFrozen(after.momentOf(at, 'Europe/Paris'))).toBe(true)
  })
})
