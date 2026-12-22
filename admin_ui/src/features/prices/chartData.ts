import { formatMoney, formatPercent } from 'ioiti-ui'
import type { Candle, CandleGap, CandleLinePoint, CandleMarker } from 'ioiti-ui/candles'

import { actionLabel } from '@/lib/labels'
import type { JournalEntry, Position, PriceBarRow, PriceInstrument, PriceRangeRow } from '@/lib/types'

/**
 * From what the server sends to what the chart draws: ioiti-ui's
 * CandlestickChart (`ioiti-ui/candles`).
 *
 * Bars, lines and marks are given at their real moments, in milliseconds. The
 * chart writes them on the clock of the trading timezone (its `timeZone`) and
 * puts each mark on the bar that holds its moment, or nowhere. Nothing here
 * touches it, so all of it can be tested.
 */

/** Bar lengths the server offers, in seconds. */
export const INTERVALS = [10, 30, 60, 300, 900, 3600] as const
/** What the server gives one chart at most. */
export const MAX_BUCKETS = 12_000
/** A stretch without bars up to this long is drawn as empty time; a longer one (a night) is closed up. */
export const MAX_HOLE_SECONDS = 2 * 3600

export type Side = 'bid' | 'ask'

export function intervalLabel(seconds: number): string {
  if (seconds % 3600 === 0) return `${seconds / 3600} h`
  if (seconds % 60 === 0) return `${seconds / 60} min`
  return `${seconds} s`
}

/** The shortest bar at which a period of `days` days fits in one chart. */
export function defaultInterval(days: number): number {
  return INTERVALS.find((interval) => (days * 86_400) / interval <= MAX_BUCKETS) ?? INTERVALS[INTERVALS.length - 1]
}

/** The bar lengths a period of `days` days can be shown at. */
export function allowedIntervals(days: number): number[] {
  const shortest = defaultInterval(days)
  return INTERVALS.filter((interval) => interval >= shortest)
}

/** Whole days from one ISO day to another, both included. */
export function daysBetween(from: string, to: string): number {
  const span = Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)
  return Number.isFinite(span) ? Math.max(1, Math.round(span / 86_400_000) + 1) : 1
}

/** Today's date in a timezone, as an ISO day. */
export function todayIn(timeZone: string, now: Date = new Date()): string {
  // The Canadian format is the ISO one.
  return new Intl.DateTimeFormat('en-CA', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(now)
}

export function shiftDay(day: string, days: number): string {
  const date = new Date(`${day}T00:00:00Z`)
  date.setUTCDate(date.getUTCDate() + days)
  return date.toISOString().slice(0, 10)
}

// ── timezone ──

const formatters = new Map<string, Intl.DateTimeFormat>()
const offsets = new Map<string, number>()
/** An offset only changes on a quarter of an hour: one computation serves the fifteen minutes. */
const OFFSET_STEP = 900

function formatterFor(timeZone: string): Intl.DateTimeFormat {
  let formatter = formatters.get(timeZone)
  if (!formatter) {
    formatter = new Intl.DateTimeFormat('en-US', {
      timeZone,
      hourCycle: 'h23',
      year: 'numeric',
      month: 'numeric',
      day: 'numeric',
      hour: 'numeric',
      minute: 'numeric',
      second: 'numeric',
    })
    formatters.set(timeZone, formatter)
  }
  return formatter
}

/** Seconds to add to a UTC instant to read it as the wall-clock time of `timeZone`. */
export function zoneOffsetSeconds(t: number, timeZone: string): number {
  const step = Math.floor(t / OFFSET_STEP)
  const key = `${timeZone}|${step}`
  const known = offsets.get(key)
  if (known !== undefined) return known

  const instant = step * OFFSET_STEP
  const parts: Record<string, number> = {}
  for (const part of formatterFor(timeZone).formatToParts(new Date(instant * 1000))) {
    if (part.type !== 'literal') parts[part.type] = Number(part.value)
  }
  const wallClock = Date.UTC(parts.year, parts.month - 1, parts.day, parts.hour, parts.minute, parts.second) / 1000
  const offset = wallClock - instant
  offsets.set(key, offset)
  return offset
}

/** A moment (epoch seconds) on the wall clock of `timeZone`, held as if it were UTC's. */
function wallClock(t: number, timeZone: string): Date {
  return new Date((t + zoneOffsetSeconds(t, timeZone)) * 1000)
}

const barTimeFormat = new Intl.DateTimeFormat('en-GB', {
  timeZone: 'UTC',
  day: '2-digit',
  month: 'short',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
})

/** When a bar was, as the chart writes it: "12 Oct, 10:00:10", on the clock of the trading timezone. */
export function barTime(t: number, timeZone: string): string {
  return barTimeFormat.format(wallClock(t, timeZone))
}

/** Its clock, without its day: "10:00:20". */
export function barClock(t: number, timeZone: string): string {
  return wallClock(t, timeZone).toISOString().slice(11, 19)
}

/** The same moment, as a spreadsheet takes it: "2026-10-12 10:00:10". */
export function barTimeIso(t: number, timeZone: string): string {
  return wallClock(t, timeZone).toISOString().slice(0, 19).replace('T', ' ')
}

// ── series ──

/** A bar of a fixed length as the chart takes it, with the row it was made of: what is said of it besides its prices. */
export interface QuotedCandle extends Candle {
  t: number
  row: PriceBarRow
}

/**
 * The moments without a bar between two of them (epoch seconds), in the chart's
 * milliseconds: a short stretch is drawn as empty time, a longer one closed up.
 */
export function momentsBetween(previous: number, next: number, interval: number): number[] {
  const missing = next - previous - interval
  if (missing <= 0 || missing > MAX_HOLE_SECONDS) return []
  return Array.from({ length: Math.ceil(missing / interval) }, (_, index) => (previous + (index + 1) * interval) * 1000)
}

function build<T, E>(
  bars: readonly PriceBarRow[],
  interval: number,
  point: (row: PriceBarRow) => T | null,
  empty: (t: number) => E,
): (T | E)[] {
  const points: (T | E)[] = []
  let previous: number | null = null
  for (const row of bars) {
    const item = point(row)
    if (item === null) continue
    if (previous !== null) points.push(...momentsBetween(previous, row[0], interval).map(empty))
    points.push(item)
    previous = row[0]
  }
  return points
}

/** A bar as a candle of one side, its quote changes standing for its volume; null for the ask of a bar without one. */
export function rowCandle(row: PriceBarRow, side: Side): QuotedCandle | null {
  const first = side === 'bid' ? 1 : 5
  const [open, high, low, close] = [row[first], row[first + 1], row[first + 2], row[first + 3]]
  if (open === null || high === null || low === null || close === null) return null
  return { t: row[0] * 1000, open, high, low, close, volume: row[9], row }
}

/** Candles of one side. A bar without that side (an instrument with no ask) is left out. */
export function toCandles(bars: readonly PriceBarRow[], side: Side, interval: number): (QuotedCandle | CandleGap)[] {
  return build(bars, interval, (row) => rowCandle(row, side), (t) => ({ t }))
}

/** The close of the bid, as a line: the index under a turbo. */
export function toLine(bars: readonly PriceBarRow[], interval: number): CandleLinePoint[] {
  return build(bars, interval, (row) => ({ t: row[0] * 1000, value: row[4] }), (t) => ({ t, value: null }))
}

const MIN_DECIMALS = 2
const MAX_DECIMALS = 5

/** Decimals the prices are quoted with (a turbo under one euro has three), read from the first bars. */
export function priceDecimals(bars: readonly PriceBarRow[]): number {
  let decimals = MIN_DECIMALS
  for (const row of bars.slice(0, 200)) {
    for (const value of [row[4], row[8]]) {
      if (value === null) continue
      const text = String(value)
      const point = text.indexOf('.')
      if (point !== -1 && !text.includes('e')) decimals = Math.max(decimals, text.length - point - 1)
    }
  }
  return Math.min(decimals, MAX_DECIMALS)
}

/** The same for a plain list of values (the index beside range bars). */
export function valueDecimals(values: Iterable<number | null>): number {
  let decimals = MIN_DECIMALS
  for (const value of values) {
    if (value === null) continue
    const text = String(value)
    const point = text.indexOf('.')
    if (point !== -1 && !text.includes('e')) decimals = Math.max(decimals, text.length - point - 1)
    if (decimals >= MAX_DECIMALS) return MAX_DECIMALS
  }
  return decimals
}

// ── marks ──

/** A mark on a chart: the chart's own, at its real moment (milliseconds), with a name to tell it by. */
export interface ChartMark extends CandleMarker {
  id: string
  t: number
}

/** A moment the server wrote, in the chart's milliseconds; null for none, or for what is not one. */
export function momentOf(iso: string | null | undefined): number | null {
  const t = iso ? Date.parse(iso) : Number.NaN
  return Number.isFinite(t) ? t : null
}

/**
 * Where WATA bought and sold. On the turbo's own chart the marks sit at the
 * prices paid and received; on the index chart, whose prices are another
 * thing altogether, they only say when.
 */
export function tradeMarkers(trades: readonly Position[], atPrice: boolean): ChartMark[] {
  const marks: ChartMark[] = []
  for (const trade of trades) {
    const direction = actionLabel(trade.action)
    const opened = momentOf(trade.execution_time_open)
    if (opened !== null) {
      const paid = atPrice ? trade.position_open_price : null
      marks.push({
        id: `${trade.position_id}-in`,
        t: opened,
        position: 'below',
        shape: 'arrowUp',
        tone: 'info',
        ...(paid === null ? { label: direction } : { label: `Buy ${formatMoney(paid, trade.instrument_currency)}`, price: paid }),
      })
    }
    const closed = momentOf(trade.execution_time_close)
    if (closed !== null) {
      const percent = trade.position_total_performance_percent
      const result = percent === null ? 'Sold' : formatPercent(percent, true)
      const received = atPrice ? trade.position_close_price : null
      marks.push({
        id: `${trade.position_id}-out`,
        t: closed,
        position: 'above',
        shape: 'arrowDown',
        tone: percent === null || percent === 0 ? 'neutral' : percent > 0 ? 'success' : 'danger',
        ...(received === null ? { label: `${direction} ${result}` } : { label: result, price: received }),
      })
    }
  }
  return marks
}

const SIGNAL_OUTCOME: Record<string, string> = {
  executed: '',
  closed: '',
  refused: ' refused',
  failed: ' failed',
  ignored: ' ignored',
}

/** The signals the trader handled, labelled with what it did when that was not simply to act on them. */
export function signalMarkers(signals: readonly JournalEntry[]): ChartMark[] {
  return signals.flatMap((signal) => {
    const t = momentOf(signal.decided_at ?? signal.received_timestamp)
    if (t === null) return []
    const acted = signal.outcome === 'executed' || signal.outcome === 'closed'
    return [
      {
        id: `signal-${signal.signal_uuid}`,
        t,
        position: 'above',
        shape: 'circle',
        tone: acted ? 'neutral' : 'warning',
        label: `${actionLabel(signal.action)}${SIGNAL_OUTCOME[signal.outcome] ?? ` ${signal.outcome}`}`,
      } satisfies ChartMark,
    ]
  })
}

// ── range bars ──

/** Where each figure of a range bar is in the row the server sends. */
export const RANGE = { t: 0, open: 1, high: 2, low: 3, close: 4, began: 5, ended: 6, complete: 7, afterPause: 8, index: 9 } as const

/**
 * A range bar as the chart takes it. The server's `t` is a place on the axis,
 * no other bar's; when the bar really began and ended is its period, which the
 * chart says in its place.
 */
export interface RangeCandle extends Candle {
  t: number
  row: PriceRangeRow
}

function withPauses<T, E>(rows: readonly PriceRangeRow[], point: (row: PriceRangeRow) => T, empty: (t: number) => E): (T | E)[] {
  return rows.flatMap((row, index) => {
    // One empty slot where the data paused: the bars on either side do not follow one another.
    const slot = row[RANGE.t] - 1
    const paused = row[RANGE.afterPause] && slot > (rows[index - 1]?.[RANGE.t] ?? Number.NEGATIVE_INFINITY)
    return paused ? [empty(slot * 1000), point(row)] : [point(row)]
  })
}

export function rangeCandles(rows: readonly PriceRangeRow[]): (RangeCandle | CandleGap)[] {
  return withPauses(
    rows,
    (row) => ({
      t: row[RANGE.t] * 1000,
      open: row[RANGE.open],
      high: row[RANGE.high],
      low: row[RANGE.low],
      close: row[RANGE.close],
      period: { from: row[RANGE.began] * 1000, to: row[RANGE.ended] * 1000 },
      row,
    }),
    (t) => ({ t }),
  )
}

/** The index as it was at the end of each bar: one point per bar, so both panels have the same times. */
export function rangeIndexLine(rows: readonly PriceRangeRow[]): CandleLinePoint[] {
  return withPauses(rows, (row) => ({ t: row[RANGE.t] * 1000, value: row[RANGE.index] }), (t) => ({ t, value: null }))
}

/** What a range is in ticks, for a price move, and the other way round. */
export function ticksOf(size: number, tick: number): number {
  return Math.round(size / tick)
}

export function sizeOf(ticks: number, tick: number, decimals: number): number {
  return Number((ticks * tick).toFixed(decimals))
}

/**
 * The next range up or down along 1, 2, 5, 10, 20, 50…, in ticks: what the −
 * and + beside the range step through. Never under one tick.
 */
export function stepRange(ticks: number, direction: 1 | -1): number {
  const from = Math.max(Math.round(ticks), 1)
  const magnitude = 10 ** Math.floor(Math.log10(from))
  const rungs = [magnitude / 2, magnitude, 2 * magnitude, 5 * magnitude, 10 * magnitude].filter(
    (rung) => rung >= 1 && Number.isInteger(rung),
  )
  if (direction === 1) return rungs.find((rung) => rung > from) ?? 10 * magnitude
  return [...rungs].reverse().find((rung) => rung < from) ?? 1
}

// ── instruments ──

/** How an instrument is named in the picker and above the chart. */
export function instrumentLabel(instrument: PriceInstrument): string {
  if (instrument.role === 'underlying') return instrument.description ?? instrument.symbol ?? `Index ${instrument.uic}`
  const direction = actionLabel(instrument.direction)
  const level = instrument.barrier === null ? '' : ` ${new Intl.NumberFormat('en-GB').format(instrument.barrier)}`
  return `${direction}${level}${instrument.issuer ? ` · ${instrument.issuer}` : ''}`
}

export interface InstrumentGroups {
  index: PriceInstrument[]
  long: PriceInstrument[]
  short: PriceInstrument[]
}

/**
 * The index, then the turbos by direction, each nearest knock-out level first:
 * the highest for the longs, the lowest for the shorts, as the trader ranks them.
 */
export function groupInstruments(instruments: readonly PriceInstrument[]): InstrumentGroups {
  const turbos = (direction: string, order: 1 | -1) =>
    instruments
      .filter((instrument) => instrument.role === 'turbo' && instrument.direction === direction)
      .sort((a, b) => order * ((a.barrier ?? 0) - (b.barrier ?? 0)))
  return {
    index: instruments.filter((instrument) => instrument.role === 'underlying'),
    long: turbos('long', -1),
    short: turbos('short', 1),
  }
}
