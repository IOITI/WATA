// Where WATA sells an open position, in words: what its card, the top bar's pill and its chart say of the exits the
// server works out (internal/admin/trading/exits.go). Pure, so that what can be said wrong is tested.

import { formatDateTime, formatDay, formatDuration, formatMoney, formatNumber, formatPercent } from 'ioiti-ui'

import type { ExitLevel, ExitWhy, PositionExits } from '@/lib/types'

/** What sells it, as it reads after a level. */
export const EXIT_NAMES: Record<ExitWhy, string> = {
  stop_loss: 'stop-loss',
  take_profit: 'take-profit',
  trailing: 'trailing stop',
  day_target: 'the day’s target',
}

/** The two results one of which sells it, the lower one first; fewer where one cannot be met. */
export function sellingLevels(exits: PositionExits): ExitLevel[] {
  return [exits.falls_to, exits.rises_to].filter((level): level is ExitLevel => level !== null)
}

/** What comes before the results it is sold at: that they are the ones saved, where what the position monitor runs with is not known. */
export function soldAtWords(exits: PositionExits): string {
  return exits.saved_since === null ? 'Exits saved:' : 'Sold at'
}

/** In a few words, for where there is no room for more: "Sold at −15.00% or +0.89%". */
export function soldAtLine(exits: PositionExits): string | null {
  const levels = sellingLevels(exits)
  return levels.length === 0 ? null : `${soldAtWords(exits)} ${levels.map((level) => formatPercent(level.percent, true)).join(' or ')}`
}

const dayIn = (at: number, timeZone: string) => new Intl.DateTimeFormat('en-CA', { timeZone }).format(at)

/** A time of the trading day: "21:55", with its day when it is another one: "21:55 on 18 Dec 2026". */
export function timeOfDay(at: number, timeZone: string, now: number): string {
  const time = new Intl.DateTimeFormat('en-GB', { timeZone, hour: '2-digit', minute: '2-digit', hour12: false }).format(at)
  const day = dayIn(at, timeZone)
  return day === dayIn(now, timeZone) ? time : `${time} on ${formatDay(day)}`
}

/** How long it has been held: "held since 16:24 (18 min)". */
export function heldLine(openedAt: string, timeZone: string, now: number): string {
  const opened = Date.parse(openedAt)
  return `held since ${timeOfDay(opened, timeZone, now)} (${formatDuration(Math.max(0, now - opened))})`
}

/** The next sale whatever its price: at the end of the day, or before a US release. */
export function byClockLine(clock: PositionExits['by_clock'], timeZone: string, now: number): string | null {
  if (!clock) return null
  const when = timeOfDay(Date.parse(clock.at), timeZone, now)
  const why = clock.why === 'release' ? `before the ${clock.release ?? 'US'} release` : 'the end of the day'
  return clock.due ? `To be sold since ${when}, ${why}` : `Sold at ${when} whatever its price, ${why}`
}

/** How far the index is from the level at which the turbo is worth nothing. About: the index is Capital.com's price of it. */
export function knockOutLine(knockOut: PositionExits['knock_out']): string | null {
  if (!knockOut) return null
  const level = `Knock-out at ${formatNumber(knockOut.level)}`
  if (knockOut.points === null || knockOut.percent === null) return `${level}; how far the index is from it is not known now`
  if (knockOut.points <= 0) return `${level}: the index has reached it`
  return `${level}, about ${formatNumber(knockOut.points, 0)} points away (${formatPercent(knockOut.percent)})`
}

/** "+0.89% · €9.54". */
function levelText(level: Pick<ExitLevel, 'percent' | 'price'> | null, currency: string | null): string | null {
  return level && `${formatPercent(level.percent, true)} · ${formatMoney(level.price, currency)}`
}

/** Every exit, each alone, whether it is the next one met or not. */
export function exitRows(exits: PositionExits, currency: string | null, timeZone: string): { term: string; details: string }[] {
  const { trailing, day_target: target, by_clock: clock, knock_out: knockOut } = exits
  const armed = levelText(trailing.sells_at, currency)
  const atSaxo = levelText(exits.stop_at_saxo, currency)
  const rows = [
    { term: 'Stop-loss', details: levelText(exits.stop_loss, currency) ?? 'None' },
    ...(atSaxo ? [{ term: 'Stop at Saxo', details: atSaxo }] : []),
    {
      term: 'Trailing stop',
      details: !trailing.on
        ? 'Off'
        : armed
          ? `${armed}, ${formatNumber(trailing.drawdown_percent)} points under its best`
          : `Not armed: from ${formatPercent(trailing.activation_percent, true)}, then ${formatNumber(trailing.drawdown_percent)} points under its best`,
    },
    { term: 'Take-profit', details: levelText(exits.take_profit, currency) ?? 'None' },
    {
      term: target.target_percent === null ? 'Day’s target' : `Day’s target, ${formatPercent(target.target_percent, true)}`,
      details: levelText(target.sells_at, currency) ?? 'None',
    },
  ]
  if (clock) {
    rows.push({ term: clock.why === 'release' ? `Before the ${clock.release ?? 'US'} release` : 'End of the day', details: formatDateTime(clock.at, timeZone, false) })
  }
  if (knockOut) rows.push({ term: 'Knock-out', details: `Index at ${formatNumber(knockOut.level)}` })
  return rows
}
