import { describe, expect, it } from 'vitest'

import type { JournalEntry, Position, PriceBarRow, PriceInstrument, PriceRangeRow } from '@/lib/types'

import {
  allowedIntervals,
  barClock,
  barTime,
  barTimeIso,
  daysBetween,
  defaultInterval,
  groupInstruments,
  instrumentLabel,
  intervalLabel,
  MAX_BUCKETS,
  momentOf,
  priceDecimals,
  RANGE,
  rangeCandles,
  rangeIndexLine,
  rowCandle,
  shiftDay,
  signalMarkers,
  sizeOf,
  stepRange,
  ticksOf,
  todayIn,
  toCandles,
  toLine,
  tradeMarkers,
  valueDecimals,
  zoneOffsetSeconds,
} from './chartData'

const PARIS = 'Europe/Paris'
const utc = (iso: string) => Date.parse(iso) / 1000
/** A moment as the chart takes it: milliseconds. */
const ms = (iso: string) => Date.parse(iso)

/** A bar at `iso` whose bid goes 8.40 / 8.52 / 8.36 / 8.45 and whose ask is five cents above. */
function bar(iso: string, changes: Partial<Record<number, number | null>> = {}): PriceBarRow {
  const row: PriceBarRow = [utc(iso), 8.4, 8.52, 8.36, 8.45, 8.45, 8.57, 8.41, 8.5, 3]
  for (const [index, value] of Object.entries(changes)) (row as (number | null)[])[Number(index)] = value as number | null
  return row
}

describe('intervals', () => {
  it('names a bar length the way it is said', () => {
    expect([10, 30, 60, 300, 900, 3600].map(intervalLabel)).toEqual(['10 s', '30 s', '1 min', '5 min', '15 min', '1 h'])
    // Lengths the Technical Analysis pages may ask for.
    expect([45, 90, 5400, 14_400].map(intervalLabel)).toEqual(['45 s', '90 s', '90 min', '4 h'])
  })

  it('starts a period on the shortest bars that fit one chart', () => {
    expect(defaultInterval(1)).toBe(10)
    expect(defaultInterval(2)).toBe(30)
    expect(defaultInterval(7)).toBe(60)
    expect(defaultInterval(30)).toBe(300)
    expect(defaultInterval(90)).toBe(900)
    expect(defaultInterval(366)).toBe(3600)
    for (const days of [1, 2, 7, 30, 90, 366]) {
      expect((days * 86_400) / defaultInterval(days)).toBeLessThanOrEqual(MAX_BUCKETS)
    }
  })

  it('offers only the bar lengths the period can be shown at', () => {
    expect(allowedIntervals(1)).toEqual([10, 30, 60, 300, 900, 3600])
    expect(allowedIntervals(7)).toEqual([60, 300, 900, 3600])
  })
})

describe('days', () => {
  it('counts a period with both its ends', () => {
    expect(daysBetween('2026-10-12', '2026-10-12')).toBe(1)
    expect(daysBetween('2026-10-06', '2026-10-12')).toBe(7)
    expect(daysBetween('2026-10-24', '2026-10-26')).toBe(3)
  })

  it('knows the date it is in the trading timezone, not in the browser', () => {
    // 23:30 UTC on the 12th is already the 13th in Paris, and still the 12th in New York.
    const late = new Date('2026-10-12T23:30:00Z')
    expect(todayIn(PARIS, late)).toBe('2026-10-13')
    expect(todayIn('America/New_York', late)).toBe('2026-10-12')
  })

  it('moves a day across a month end', () => {
    expect(shiftDay('2026-10-01', -1)).toBe('2026-09-30')
    expect(shiftDay('2026-12-31', 1)).toBe('2027-01-01')
  })
})

describe('trading timezone', () => {
  it('shifts a time by the offset of its own date', () => {
    expect(zoneOffsetSeconds(utc('2026-07-01T10:00:00Z'), PARIS)).toBe(7200)
    expect(zoneOffsetSeconds(utc('2026-12-01T10:00:00Z'), PARIS)).toBe(3600)
    expect(zoneOffsetSeconds(utc('2026-07-01T10:00:00Z'), 'America/New_York')).toBe(-4 * 3600)
    expect(zoneOffsetSeconds(utc('2026-07-01T10:00:00Z'), 'Asia/Kolkata')).toBe(5.5 * 3600)
  })

  it('writes 08:00 UTC as ten in the morning in Paris in summer, as the chart does', () => {
    const t = utc('2026-10-12T08:00:10Z')
    expect(barTime(t, PARIS)).toBe('12 Oct, 10:00:10')
    expect(barClock(t, PARIS)).toBe('10:00:10')
    expect(barTimeIso(t, PARIS)).toBe('2026-10-12 10:00:10')
  })

  it('changes offset at the minute the clocks change', () => {
    // The clocks go back on 25 Oct 2026 at 01:00 UTC.
    expect(zoneOffsetSeconds(utc('2026-10-25T00:59:50Z'), PARIS)).toBe(7200)
    expect(zoneOffsetSeconds(utc('2026-10-25T01:00:00Z'), PARIS)).toBe(3600)
    // And forward on 29 Mar 2026 at 01:00 UTC.
    expect(zoneOffsetSeconds(utc('2026-03-29T00:59:50Z'), PARIS)).toBe(3600)
    expect(zoneOffsetSeconds(utc('2026-03-29T01:00:00Z'), PARIS)).toBe(7200)
  })
})

describe('candles', () => {
  it('takes the side asked for, at its real moment, the quote changes as its volume and its row with it', () => {
    const row = bar('2026-10-12T08:00:00Z')

    expect(toCandles([row], 'bid', 10)).toEqual([
      { t: ms('2026-10-12T08:00:00Z'), open: 8.4, high: 8.52, low: 8.36, close: 8.45, volume: 3, row },
    ])
    expect(toCandles([row], 'ask', 10)).toEqual([
      { t: ms('2026-10-12T08:00:00Z'), open: 8.45, high: 8.57, low: 8.41, close: 8.5, volume: 3, row },
    ])
  })

  it('leaves a short stretch without bars empty, one slot per missing bar', () => {
    const bars = [bar('2026-10-12T08:00:00Z'), bar('2026-10-12T08:00:40Z')]

    const points = toCandles(bars, 'bid', 10)

    expect(points.map((point) => Number(point.t) - ms('2026-10-12T08:00:00Z'))).toEqual([0, 10_000, 20_000, 30_000, 40_000])
    expect(points.map((point) => 'open' in point)).toEqual([true, false, false, false, true])
  })

  it('closes up a night instead of drawing ten empty hours', () => {
    const bars = [bar('2026-10-12T19:59:50Z'), bar('2026-10-13T06:00:00Z')]

    expect(toCandles(bars, 'bid', 10)).toHaveLength(2)
  })

  it('counts a hole in the bars of the interval shown, not in ten-second ones', () => {
    const bars = [bar('2026-10-12T08:00:00Z'), bar('2026-10-12T08:15:00Z')]

    const points = toCandles(bars, 'bid', 300)

    expect(points).toHaveLength(4)
    expect(points.filter((point) => !('open' in point))).toHaveLength(2)
  })

  it('leaves out a bar with no ask when the ask is shown, and keeps it for the bid', () => {
    const bars = [bar('2026-10-12T08:00:00Z'), bar('2026-10-12T08:00:10Z', { 5: null, 6: null, 7: null, 8: null })]

    expect(toCandles(bars, 'ask', 10)).toHaveLength(1)
    expect(toCandles(bars, 'bid', 10)).toHaveLength(2)
    expect(rowCandle(bars[1], 'ask')).toBeNull()
  })

  it('is empty for no bars', () => {
    expect(toCandles([], 'bid', 10)).toEqual([])
  })
})

describe('what is drawn', () => {
  it('shows prices with the decimals they are quoted in, two at least', () => {
    expect(priceDecimals([bar('2026-10-12T08:00:00Z')])).toBe(2)
    expect(priceDecimals([bar('2026-10-12T08:00:00Z', { 4: 0.855 })])).toBe(3)
    expect(priceDecimals([bar('2026-10-12T08:00:00Z', { 4: 25000, 8: 25000 })])).toBe(2)
    expect(priceDecimals([bar('2026-10-12T08:00:00Z', { 4: 1.123456789 })])).toBe(5)
    expect(priceDecimals([bar('2026-10-12T08:00:00Z', { 8: null })])).toBe(2)
    expect(priceDecimals([])).toBe(2)
  })

})

describe('the index line', () => {
  it('follows the close of the bid, with the same holes as the candles', () => {
    const bars = [bar('2026-10-12T08:00:00Z', { 4: 24150.5 }), bar('2026-10-12T08:00:30Z', { 4: 24152 })]

    const points = toLine(bars, 10)

    expect(points.map((point) => point.t)).toEqual(toCandles(bars, 'bid', 10).map((point) => point.t))
    expect(points.map((point) => point.value)).toEqual([24150.5, null, null, 24152])
  })
})

function trade(changes: Partial<Position> = {}): Position {
  return {
    position_id: '5001',
    action: 'long',
    position_open_price: 8.42,
    position_close_price: 8.52,
    position_total_performance_percent: 1.19,
    execution_time_open: '2026-10-12T08:00:07Z',
    execution_time_close: '2026-10-12T08:00:33Z',
    instrument_currency: 'EUR',
    ...changes,
  } as Position
}

describe('a moment', () => {
  it('is what the server wrote, or none', () => {
    expect(momentOf('2026-10-12T08:00:07Z')).toBe(ms('2026-10-12T08:00:07Z'))
    expect(momentOf(null)).toBeNull()
    expect(momentOf('')).toBeNull()
    expect(momentOf('soon')).toBeNull()
  })
})

describe('trade markers', () => {
  it('puts the entry and the exit at their prices, at their moments', () => {
    const [entry, exit] = tradeMarkers([trade()], true)

    expect(entry).toMatchObject({
      t: ms('2026-10-12T08:00:07Z'), position: 'below', price: 8.42, shape: 'arrowUp', tone: 'info', label: 'Buy €8.42',
    })
    expect(exit).toMatchObject({
      t: ms('2026-10-12T08:00:33Z'), position: 'above', price: 8.52, shape: 'arrowDown', tone: 'success', label: '+1.19%',
    })
  })

  it('says a loss with its sign, not with its colour alone', () => {
    const [, exit] = tradeMarkers([trade({ position_total_performance_percent: -3.59 })], true)

    expect(exit).toMatchObject({ tone: 'danger', label: '−3.59%' })
  })

  it('only says when on the index chart, whose prices are not the turbo\'s', () => {
    const [entry, exit] = tradeMarkers([trade({ action: 'short' })], false)

    expect(entry).toMatchObject({ position: 'below', label: 'Short' })
    expect(entry).not.toHaveProperty('price')
    expect(exit).toMatchObject({ position: 'above', label: 'Short +1.19%' })
  })

  it('has no exit for a position that is still open', () => {
    const marks = tradeMarkers([trade({ execution_time_close: null, position_close_price: null })], true)

    expect(marks.map((mark) => mark.id)).toEqual(['5001-in'])
  })
})

describe('signal markers', () => {
  const signal = (changes: Partial<JournalEntry>): JournalEntry =>
    ({ signal_uuid: 'a', action: 'long', outcome: 'executed', decided_at: '2026-10-12T08:00:11Z', ...changes }) as JournalEntry

  it('names the signal, and what the trader did when it did not act on it', () => {
    const marks = signalMarkers([
      signal({ signal_uuid: 'a' }),
      signal({ signal_uuid: 'b', action: 'short', outcome: 'refused', decided_at: '2026-10-12T08:00:21Z' }),
      signal({ signal_uuid: 'c', action: 'close-position', outcome: 'ignored', decided_at: '2026-10-12T08:00:01Z' }),
    ])

    expect(marks.map((mark) => [mark.label, mark.tone, mark.position, mark.shape])).toEqual([
      ['Long', 'neutral', 'above', 'circle'],
      ['Short refused', 'warning', 'above', 'circle'],
      ['Close all ignored', 'warning', 'above', 'circle'],
    ])
    expect(marks[0].t).toBe(ms('2026-10-12T08:00:11Z'))
  })

  it('leaves out a signal with no time', () => {
    expect(signalMarkers([signal({ decided_at: null, received_timestamp: null })])).toEqual([])
  })
})

describe('range bars', () => {
  const T0 = utc('2026-10-12T08:00:00Z')
  /** A range bar that began `after` seconds past ten in the morning (Paris) and lasted `seconds`. */
  const range = (after: number, seconds: number, changes: Partial<Record<keyof typeof RANGE, unknown>> = {}): PriceRangeRow => {
    const row: PriceRangeRow = [T0 + after, 8.4, 8.5, 8.4, 8.5, T0 + after, T0 + after + seconds, true, false, 25000 + after]
    for (const [name, value] of Object.entries(changes)) (row as unknown[])[RANGE[name as keyof typeof RANGE]] = value
    return row
  }
  const after = (point: { t: unknown }) => Number(point.t) / 1000 - T0

  it('are given at their place on the axis, with when they really began and ended', () => {
    // Two bars born in the same ten seconds: the server gives them 10:00:20 and 10:00:21 for places.
    const rows = [range(0, 30), range(20, 10), range(21, 30, { began: T0 + 20, ended: T0 + 50 })]

    const bars = rangeCandles(rows)

    expect(bars.map(after)).toEqual([0, 20, 21])
    expect(bars[2]).toEqual({
      t: (T0 + 21) * 1000, open: 8.4, high: 8.5, low: 8.4, close: 8.5,
      period: { from: (T0 + 20) * 1000, to: (T0 + 50) * 1000 }, row: rows[2],
    })
  })

  it('leave one empty slot where the data paused', () => {
    const points = rangeCandles([range(0, 30), range(3600, 10, { afterPause: true }), range(3620, 10)])

    expect(points.map((point) => [after(point), 'open' in point])).toEqual([[0, true], [3599, false], [3600, true], [3620, true]])
  })

  it('force no empty slot where there is no room for one', () => {
    // A bar flagged as following a pause, one second after the bar before.
    expect(rangeCandles([range(0, 10), range(1, 10, { afterPause: true })]).map(after)).toEqual([0, 1])
  })

  it('carry the index as it was at the end of each bar, at the same times as the candles', () => {
    const rows = [range(0, 30), range(3600, 10, { afterPause: true, index: null }), range(3620, 10)]

    const line = rangeIndexLine(rows)

    expect(line.map((point) => point.t)).toEqual(rangeCandles(rows).map((point) => point.t))
    expect(line.map((point) => point.value)).toEqual([25000, null, null, 28620])
  })

  it('counts a range in ticks and back, without a hair of rounding', () => {
    expect(ticksOf(0.6, 0.01)).toBe(60)
    expect(ticksOf(15, 0.01)).toBe(1500)
    expect(ticksOf(0.07, 0.001)).toBe(70)
    expect(sizeOf(60, 0.01, 2)).toBe(0.6)
    expect(sizeOf(7, 0.01, 2)).toBe(0.07)
    expect(sizeOf(3, 0.001, 3)).toBe(0.003)
  })

  it('steps a range along 1, 2, 5, 10, 20, 50…, never under one tick', () => {
    const up = (ticks: number) => stepRange(ticks, 1)
    const down = (ticks: number) => stepRange(ticks, -1)

    expect([1, 2, 5, 10, 20, 50, 100].map(up)).toEqual([2, 5, 10, 20, 50, 100, 200])
    expect([200, 100, 50, 20, 10, 5, 2, 1].map(down)).toEqual([100, 50, 20, 10, 5, 2, 1, 1])
    // From a size that is not on a rung, to the nearest rung on that side.
    expect([up(60), down(60), up(3), down(3), up(1500), down(1500)]).toEqual([100, 50, 5, 2, 2000, 1000])
    expect(up(0)).toBe(2)
  })

  it('reads the decimals of a list of values, two at least, the missing ones aside', () => {
    expect(valueDecimals([25000, 25000.5, null])).toBe(2)
    expect(valueDecimals([0.855])).toBe(3)
    expect(valueDecimals([])).toBe(2)
  })
})

describe('instruments', () => {
  const instrument = (changes: Partial<PriceInstrument>): PriceInstrument =>
    ({ id: 1, uic: 1, role: 'turbo', direction: 'long', barrier: 24150, issuer: 'SG', symbol: 'S', description: 'D', ...changes }) as PriceInstrument

  it('names a turbo by its direction, knock-out level and issuer, and an index by its name', () => {
    expect(instrumentLabel(instrument({}))).toBe('Long 24,150 · SG')
    expect(instrumentLabel(instrument({ direction: 'short', barrier: 25900.5, issuer: null }))).toBe('Short 25,900.5')
    expect(instrumentLabel(instrument({ role: 'underlying', description: 'NASDAQ 100' }))).toBe('NASDAQ 100')
    expect(instrumentLabel(instrument({ role: 'underlying', description: null, symbol: null, uic: 1909050 }))).toBe('Index 1909050')
  })

  it('lists the index, then each direction from the nearest knock-out level', () => {
    const groups = groupInstruments([
      instrument({ id: 2, barrier: 24150 }),
      instrument({ id: 3, barrier: 24450 }),
      instrument({ id: 5, direction: 'short', barrier: 26200 }),
      instrument({ id: 6, direction: 'short', barrier: 25900 }),
      instrument({ id: 1, role: 'underlying', direction: null, barrier: null }),
    ])

    expect(groups.index.map((item) => item.id)).toEqual([1])
    expect(groups.long.map((item) => item.barrier)).toEqual([24450, 24150])
    expect(groups.short.map((item) => item.barrier)).toEqual([25900, 26200])
  })
})
