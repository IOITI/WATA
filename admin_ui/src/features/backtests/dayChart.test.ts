import { describe, expect, it } from 'vitest'

import { signal, trade } from '@/test/backtests'
import { PARTED } from '@/test/twins'

import { dayPlayed, signalMarkers, signalMoment, tradeFocus, tradeMarkers } from './dayChart'

/** A moment as the chart takes it: milliseconds. */
const at = (iso: string) => Date.parse(iso)

describe('signals on the chart of the day', () => {
  it('puts a signal at the bar it was raised on, else when it reached the trader', () => {
    expect(signalMoment(signal())).toBe(at('2026-10-14T06:50:00Z'))
    expect(signalMoment(signal({ bar_time: undefined }))).toBe(at('2026-10-14T06:51:03Z'))
    expect(signalMoment(signal({ bar_time: undefined, arrived_at: null, bar_closed_at: undefined }))).toBeNull()
  })

  it('marks entries by their direction and fate, and a close of the day only when it closed something', () => {
    const marks = signalMarkers([
      signal({ id: 3, action: 'long', fate: 'refused', bar_time: '2026-10-14T07:10:00Z' }),
      signal(),
      signal({ id: 20, source: 'schedule', action: 'close-position', fate: 'ignored', bar_time: undefined, arrived_at: '2026-10-14T07:30:00Z' }),
      signal({ id: 21, source: 'schedule', action: 'close-position', fate: 'closed', bar_time: undefined, arrived_at: '2026-10-14T07:40:00Z' }),
    ])
    expect(marks).toEqual([
      { id: 'signal-12', t: at('2026-10-14T06:50:00Z'), shape: 'arrowDown', tone: 'info', label: 'Short', position: 'above' },
      { id: 'signal-3', t: at('2026-10-14T07:10:00Z'), shape: 'arrowUp', tone: 'neutral', label: 'Long ✕', position: 'below' },
      { id: 'signal-21', t: at('2026-10-14T07:40:00Z'), shape: 'circle', tone: 'neutral', label: 'Close', position: 'above' },
    ])
  })

  it('tells a signal with no recorded turbo from one the rules refused', () => {
    const [mark] = signalMarkers([signal({ fate: 'unpriced' })])
    expect(mark).toMatchObject({ tone: 'warning', label: 'Short ✕' })
  })
})

describe('trades on the chart', () => {
  it('marks the purchase by its direction and the sale by what it made', () => {
    expect(tradeMarkers([trade(), trade({ id: 2, direction: 'long', performance_percent: -3.1, exit: { ...trade().exit, filled_at: '2026-10-14T07:20:05Z' } })])).toEqual([
      { id: 'buy-1', t: at(trade().entry.filled_at), shape: 'arrowDown', tone: 'info', label: '#1 short', position: 'above' },
      { id: 'sell-1', t: at(trade().exit.filled_at), shape: 'circle', tone: 'success', label: '+1.72 %', position: 'above' },
      { id: 'buy-2', t: at(trade().entry.filled_at), shape: 'arrowUp', tone: 'info', label: '#2 long', position: 'below' },
      { id: 'sell-2', t: at('2026-10-14T07:20:05Z'), shape: 'circle', tone: 'danger', label: '-3.10 %', position: 'above' },
    ])
  })

  it('marks them at their prices on the chart of the turbo', () => {
    expect(tradeMarkers([trade()], true)).toEqual([
      { id: 'buy-1', t: at(trade().entry.filled_at), shape: 'arrowUp', tone: 'info', label: 'Bought 10.48', position: 'below', price: 10.48 },
      { id: 'sell-1', t: at(trade().exit.filled_at), shape: 'arrowDown', tone: 'success', label: 'Sold 10.66 (+1.72 %)', position: 'above', price: 10.66 },
    ])
  })

  it('marks both sales of a position sold in two parts', () => {
    expect(tradeMarkers([PARTED]).map((mark) => [mark.id, mark.t, mark.label])).toEqual([
      ['buy-1', at(PARTED.entry.filled_at), '#1 short'],
      ['part-1', at('2026-10-14T06:51:20Z'), '4 sold (+4.96 %)'],
      ['sell-1', at('2026-10-14T07:07:10Z'), '+3.01 %'],
    ])
    // On the turbo's chart, each at its price with its own result.
    expect(tradeMarkers([PARTED], true).slice(1)).toMatchObject([{ label: '4 sold 11 (+4.96 %)', price: 11, tone: 'success' }, { label: '6 sold 10.66 (+1.72 %)', price: 10.66 }])
  })

  it('brings a trade into view with a margin either side', () => {
    const early = trade({ entry: { ...trade().entry, filled_at: '2026-10-14T06:05:00Z' }, exit: { ...trade().exit, filled_at: '2026-10-14T06:20:00Z' } })
    expect(tradeFocus(early, 300)).toEqual({ from: at('2026-10-14T06:00:00Z'), to: at('2026-10-14T06:25:00Z') })
    expect(tradeFocus(early)).toEqual({ from: at('2026-10-14T05:50:00Z'), to: at('2026-10-14T06:35:00Z') })
    expect(tradeFocus(trade({ entry: { ...trade().entry, filled_at: '' } }))).toBeNull()
  })
})

describe('what the day plays again', () => {
  const bars = ['06:00', '06:45', '07:30', '20:00'].map((time) => ({ t: at(`2026-10-14T${time}:00Z`) }))

  it('is the day, from its first bar to its last', () => {
    expect(dayPlayed(bars, null)).toEqual({ from: at('2026-10-14T06:00:00Z'), to: at('2026-10-14T20:00:00Z') })
    expect(dayPlayed(bars.slice(0, 1), null)).toBeNull()
    expect(dayPlayed([], null)).toBeNull()
  })

  it('is the trade the chart shows, kept within the day', () => {
    // Bought at 06:51:04, sold at 07:07:10: a quarter of an hour either side, as it is brought into view.
    expect(dayPlayed(bars, trade())).toEqual({ from: at('2026-10-14T06:36:04Z'), to: at('2026-10-14T07:22:10Z') })
    const first = trade({ entry: { ...trade().entry, filled_at: '2026-10-14T06:05:00Z' }, exit: { ...trade().exit, filled_at: '2026-10-14T06:20:00Z' } })
    expect(dayPlayed(bars, first)).toEqual({ from: at('2026-10-14T06:00:00Z'), to: at('2026-10-14T06:35:00Z') })
    const elsewhere = trade({ entry: { ...trade().entry, filled_at: '2026-10-15T06:05:00Z' }, exit: { ...trade().exit, filled_at: '2026-10-15T06:20:00Z' } })
    expect(dayPlayed(bars, elsewhere)).toEqual(dayPlayed(bars, null))
  })
})
