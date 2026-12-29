import { describe, expect, it } from 'vitest'

import type { PriceBarRow } from '@/lib/types'
import { SETTINGS, trade } from '@/test/backtests'
import { limit, PARTED } from '@/test/twins'

import { exitSettings, tradeLevels, tradeLines, tradePath, trailingLevel } from './tradeChart'

const utc = (iso: string) => Date.parse(iso) / 1000

/** A ten-second bar of the turbo's bid (the ask five cents above). */
function bar(iso: string, open: number, high: number, low: number, close: number): PriceBarRow {
  return [utc(iso), open, high, low, close, open + 0.05, high + 0.05, low + 0.05, close + 0.05, 4]
}

// The trade was bought at 10.48 at 06:51:04 and sold at 10.66 at 07:07:10.
const BARS: PriceBarRow[] = [
  bar('2026-10-14T06:50:40Z', 10.4, 10.42, 10.38, 10.4),
  bar('2026-10-14T06:51:00Z', 10.43, 10.5, 10.4, 10.45),
  bar('2026-10-14T06:51:10Z', 10.45, 11.1, 10.45, 11),
  bar('2026-10-14T06:51:20Z', 11, 11.02, 10.9, 10.95),
  bar('2026-10-14T07:07:10Z', 10.66, 10.7, 10.6, 10.66),
  bar('2026-10-14T07:07:20Z', 10.7, 10.9, 10.7, 10.8),
]

describe('the exit settings of a run', () => {
  it('reads them from its settings, with the live defaults for what is missing', () => {
    expect(exitSettings(SETTINGS)).toEqual({
      stoploss_percent: -15,
      max_profit_percent: 60,
      trailing_enabled: true,
      trailing_activation_percent: 5,
      trailing_drawdown_percent: 8,
      day_profit_target: 1.7,
      first_target_percent: 0,
      rest_stop: null,
      rest_stop_percent: 0,
    })
    expect(exitSettings({ stoploss_percent: '-3' }).stoploss_percent).toBe(-15)
    expect(exitSettings({}).trailing_enabled).toBe(false)
  })
})

describe('the levels of a trade', () => {
  it('puts its stop, take-profit and the day\'s target on the price it paid', () => {
    const levels = tradeLevels(trade(), exitSettings(SETTINGS))
    expect(levels.map((level) => [level.id, Number(level.price.toFixed(4)), Number(level.percent.toFixed(4))])).toEqual([
      ['stop', 8.908, -15],
      ['take_profit', 16.768, 60],
      ['day_target', 10.6582, 1.7],
    ])
    expect(levels[2].label).toBe("Day's target (+1.70 % for this trade)")
  })

  it('lowers the day\'s target by what the day had already made', () => {
    const [, , target] = tradeLevels(trade({ day_percent_before: 1 }), exitSettings(SETTINGS))
    // 1.017 / 1.01: the day reaches 1.7 % when this trade makes 0.69 %.
    expect(target.percent).toBeCloseTo(0.6931, 4)
    expect(target.label).toBe("Day's target (+0.69 % for this trade)")
  })
})

describe('a trade sold in two parts, or bought with a limit', () => {
  const settings = exitSettings({ ...SETTINGS, first_target_percent: 4, rest_stop: 'price_paid' })
  const t = (iso: string) => Date.parse(iso)

  it('says the first target and where the stop of the rest went', () => {
    expect(tradeLevels(PARTED, settings).slice(0, 2).map((level) => [level.id, Number(level.price.toFixed(4)), level.percent])).toEqual([
      ['first_target', 10.8992, 4],
      ['rest_stop', 10.48, 0],
    ])
    // Not sold in two: its stop never moved.
    expect(tradeLevels(trade(), settings).map((level) => level.id)).toEqual(['first_target', 'stop', 'take_profit', 'day_target'])
  })

  it('draws each stop where it stood: its own until the first sale, then the rest’s', () => {
    // The stop at −15 % is out of the turbo's prices here: one of −1 % is drawn.
    const lines = tradeLines(PARTED, BARS, { ...settings, stoploss_percent: -1 })
    const spans = Object.fromEntries(lines.map((line) => [line.key, [line.points[0].t, line.points.at(-1)!.t]]))
    expect(spans.stop).toEqual([t('2026-10-14T06:51:00Z'), t('2026-10-14T06:51:10Z')])
    expect(spans.rest_stop).toEqual([t('2026-10-14T06:51:20Z'), t('2026-10-14T07:07:10Z')])
  })

  it('draws the limit while it waited', () => {
    const bought = trade({ entry: { ...trade().entry, limit: limit() } })
    expect(tradeLines(bought, BARS, settings).find((line) => line.key === 'limit')).toMatchObject({
      label: 'Limit, on the ask', points: [{ t: t('2026-10-14T06:50:40Z'), value: 10.45 }, { t: t('2026-10-14T06:51:00Z'), value: 10.45 }],
    })
    expect(tradeLines(trade(), BARS, settings).some((line) => line.key === 'limit')).toBe(false)
  })
})

describe('the trailing stop', () => {
  it('follows the best the trade reached once armed, the drawdown under it', () => {
    const points = trailingLevel(trade(), BARS, exitSettings(SETTINGS))
    // Armed at 06:51:10, when the bid's high made +5.92 %: 8 points under it from then on, until the sale.
    const level = Number((10.48 * (1 + (5.92 - 8) / 100)).toFixed(6))
    expect(points.map((point) => [point.t, Number(point.value?.toFixed(6))])).toEqual([
      [Date.parse('2026-10-14T06:51:10Z'), level],
      [Date.parse('2026-10-14T06:51:20Z'), level],
      [Date.parse('2026-10-14T07:07:10Z'), level],
    ])
  })

  it('is not drawn when the run had none', () => {
    expect(trailingLevel(trade(), BARS, { ...exitSettings(SETTINGS), trailing_enabled: false })).toEqual([])
  })
})

describe('the lines over the turbo', () => {
  it('draws the price paid, the stop and the target while the trade was held, the take-profit only when near', () => {
    const lines = tradeLines(trade(), BARS, exitSettings(SETTINGS))
    expect(lines.map((line) => [line.key, line.label, line.kind])).toEqual([
      ['bought', 'Bought', 'level'],
      ['stop', 'Stop-loss', 'band'],
      ['day_target', "Day's target", 'band'],
      ['trailing', 'Trailing stop', undefined],
    ])
    // From the bar before the fill to the bar of the sale.
    expect(lines[0].points.map((point) => point.t)).toEqual([
      Date.parse('2026-10-14T06:51:00Z'),
      Date.parse('2026-10-14T06:51:10Z'),
      Date.parse('2026-10-14T06:51:20Z'),
      Date.parse('2026-10-14T07:07:10Z'),
    ])
    const near = tradeLines(trade(), BARS, { ...exitSettings(SETTINGS), max_profit_percent: 5 })
    expect(near.map((line) => line.key)).toContain('take_profit')
  })

  it('draws nothing without a bar of the trade', () => {
    expect(tradeLines(trade(), BARS.slice(0, 1), exitSettings(SETTINGS))).toEqual([])
  })

  it('gives its result at each ten seconds it was held', () => {
    expect(tradePath(trade(), BARS)).toEqual([
      { t: utc('2026-10-14T06:51:00Z'), value: -0.29 },
      { t: utc('2026-10-14T06:51:10Z'), value: 4.96 },
      { t: utc('2026-10-14T06:51:20Z'), value: 4.48 },
      { t: utc('2026-10-14T07:07:10Z'), value: 1.72 },
    ])
  })
})
