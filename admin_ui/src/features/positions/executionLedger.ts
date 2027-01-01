import { formatDay, formatPercent } from 'ioiti-ui'

import type { DateRangeParams } from '@/lib/api'
import type { ExecutionLedger, LedgerFigures, LedgerGroup } from '@/lib/types'

/**
 * What the Orders page says of the execution ledger (internal/admin/ledger): what the real trades lost between their
 * signal and their fills. Costs are points of a trade's result, a cost positive.
 */

export type Tone = 'negative' | 'positive' | 'neutral'

export interface LedgerTile {
  key: string
  label: string
  value: string
  hint: string
  tone: Tone
}

/** A result in points: "+0.42 pt", "−0.10 pt", "—" when none was measured. */
export function pointsText(value: number | null | undefined): string {
  const said = costText(value)
  return value != null && Math.round(value * 100) > 0 ? `+${said}` : said
}

/** A cost in points of a result, "0.42 pt": no plus, which reads as a gain beside a result. One that gave back is "−0.10 pt". */
export function costText(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return '—'
  const rounded = Math.round(value * 100) / 100
  return `${rounded < 0 ? '−' : ''}${Math.abs(rounded).toFixed(2)} pt`
}

const DAY_MS = 86_400_000

/** The days the ledger covers: those chosen, else the last ones alone, which "All time" on the page does not say. */
export function coveredText({ from, to }: Pick<ExecutionLedger, 'from' | 'to'>, chosen: DateRangeParams): string {
  const days = Math.round((Date.parse(to) - Date.parse(from)) / DAY_MS) + 1
  const opened = chosen.from ? 'opened' : `opened in the last ${days} days,`
  return `The trades ${opened} from ${formatDay(from)} to ${formatDay(to)}, and closed since`
}

/** A time in seconds: "0.25 s", "14 s", "2 min 5 s", "—". */
export function secondsText(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return '—'
  const sign = value < 0 ? '−' : ''
  const seconds = Math.abs(value)
  if (seconds < 10) return `${sign}${seconds.toFixed(seconds < 1 ? 2 : 1)} s`
  if (seconds < 120) return `${sign}${Math.round(seconds)} s`
  const minutes = Math.floor(seconds / 60)
  return `${sign}${minutes} min ${Math.round(seconds - 60 * minutes)} s`
}

/** A cost above a tenth of a point is said as one; below minus a tenth, as a gain. */
export function costTone(value: number | null | undefined): Tone {
  if (value == null || !Number.isFinite(value)) return 'neutral'
  if (value > 0.1) return 'negative'
  if (value < -0.1) return 'positive'
  return 'neutral'
}

function measured(figures: LedgerFigures | undefined): string {
  if (!figures || figures.count === 0) return 'Not measured yet'
  return `Typical of ${figures.count} trade${figures.count === 1 ? '' : 's'}; mean ${costText(figures.mean)}, 1 in 10 above ${costText(figures.p90)}`
}

/** The four tiles: what a trade lost in all, and to each of its three causes. */
export function ledgerTiles(ledger: ExecutionLedger): LedgerTile[] {
  const { summary } = ledger
  const cost = summary.cost_percent
  return [
    {
      key: 'cost',
      label: 'Lost to execution',
      value: costText(cost.median),
      hint:
        cost.count === 0
          ? 'Not measured yet'
          : `Per trade, typical. ${costText(cost.sum)} over ${cost.count} trade${cost.count === 1 ? '' : 's'}, mean ${costText(cost.mean)}`,
      tone: costTone(cost.median),
    },
    {
      key: 'delay',
      label: 'Signal to order',
      value: costText(summary.delay_percent.median),
      hint:
        summary.delay_percent.count === 0
          ? 'The turbo’s recorded ask from the signal to the order: not measured yet'
          : `The turbo dearer when the order left than when the signal was raised. ${measured(summary.delay_percent)}`,
      tone: costTone(summary.delay_percent.median),
    },
    {
      key: 'entry',
      label: 'Entry slippage',
      value: costText(summary.entry_slippage_percent.median),
      hint:
        summary.entry_slippage_percent.count === 0
          ? 'Paid above the ask the order was sized on: not measured yet'
          : `Paid above the ask the order was sized on. ${measured(summary.entry_slippage_percent)}`,
      tone: costTone(summary.entry_slippage_percent.median),
    },
    {
      key: 'exit',
      label: 'Exit slippage',
      value: costText(summary.exit_slippage_percent.median),
      hint:
        summary.exit_slippage_percent.count === 0
          ? 'Sold under the price the sale was decided on: not measured yet'
          : `Sold under the price the sale was decided on. ${measured(summary.exit_slippage_percent)}`,
      tone: costTone(summary.exit_slippage_percent.median),
    },
  ]
}

export interface LedgerLine {
  group: string
  trades: number
  result: string
  cost: string
  costTone: Tone
  exit: string
  exitTone: Tone
}

/** The trades by how they ended: each group's typical result, cost and exit slippage. */
export function ledgerLines(groups: LedgerGroup[]): LedgerLine[] {
  return groups.map((group) => ({
    group: group.group,
    trades: group.trades,
    result: formatPercent(group.result_percent.median, true),
    cost: costText(group.cost_percent.median),
    costTone: costTone(group.cost_percent.median),
    exit: costText(group.exit_slippage_percent.median),
    exitTone: costTone(group.exit_slippage_percent.median),
  }))
}

/** How long signals took to reach WATA, by where they were raised: "TradingView 14 s, WATA's engine 1.0 s". */
export function deliveryText(groups: LedgerGroup[]): string | null {
  const said = groups
    .filter((group) => group.signal_to_received.count > 0)
    .map((group) => `${group.group} ${secondsText(group.signal_to_received.median)}`)
  return said.length ? said.join(', ') : null
}

/** Saxo's side, typical: its acceptance of a purchase and the fill after it, then a sale's attempts and fill. */
export function saxoText(ledger: ExecutionLedger): string {
  const { summary } = ledger
  return [
    `Saxo accepted a purchase in ${secondsText(summary.order_to_accepted.median)}`,
    `filled it ${secondsText(summary.accepted_to_fill.median)} later by its own clock`,
    `a sale was sent ${secondsText(summary.sale_attempts.median)} after it was first tried`,
    `and filled ${secondsText(summary.sale_to_fill.median)} after it left`,
  ].join(', ')
}
