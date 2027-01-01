import { formatDay, formatPercent } from 'ioiti-ui'

import { mainTrack, VERDICT_LABEL, VERDICT_TONE } from '@/features/edgeWatch/edgeWatch'
import { paperReportHref, paperTradingHref, reportLine } from '@/features/backtests/paperModel'
import { plural } from '@/lib/plural'
import type { BacktestPaper, EdgeOwner } from '@/lib/types'

/** What a rule's days traded on paper say, and what Edge Watch says of its trades against its reference. Pure. */

type PaperEntry = BacktestPaper['rules'][string] | undefined

export interface PaperLine {
  /** "4 days, +1.20%" */
  total: string
  /** "Since 14 Oct: +1.18% in 9 trades": its report, one run of every day since it was made; null before the first. */
  report: string | null
  /** "Last, 19 Oct: +0.40% in 2 trades" */
  last: string | null
}

/** Its days on paper added up: how many were traded, and their results. */
function daysSaid(entry: NonNullable<PaperEntry>): string {
  const results = entry.days.filter((day) => day.day_percent !== null)
  return `${plural(results.length, 'day')}, ${formatPercent(results.reduce((sum, day) => sum + (day.day_percent ?? 0), 0), true)}`
}

const nothingYet = (entry: PaperEntry): entry is undefined => !entry || (entry.days.length === 0 && !entry.report)

export function paperLine(entry: PaperEntry, mode: string): PaperLine | null {
  if (nothingYet(entry)) return mode === 'shadow' ? { total: 'Each finished day, once the market is closed', report: null, last: null } : null
  const last = entry.days.find((day) => day.day_percent !== null)
  return {
    total: daysSaid(entry),
    report: entry.report ? reportLine(entry.report) : null,
    last: last
      ? `Last, ${formatDay(last.day, false)}: ${formatPercent(last.day_percent, true)}${last.trades !== null ? ` in ${plural(last.trades, 'trade')}` : ''}`
      : null,
  }
}

/** A rule on paper in the list of rules, two lines at most: its result, leading to what it is made of, and Edge Watch's word on it. */
export interface PaperCell {
  /** "+1.18% in 9 trades", its report's; its days added up before the first report. */
  result: string
  /** Its report, or its days on Paper trading. */
  href: string
  /** "Edge Watch: as expected"; a live rule's is of its real trades, and one with no reference has none to be judged by. */
  verdict: string | null
  /** Something to be seen to: broken, or worth watching. */
  warning: boolean
}

export function paperCell(id: string, entry: PaperEntry, mode: string, edge?: EdgeOwner): PaperCell | null {
  if (nothingYet(entry)) return null
  const headline = entry.report?.headline
  const track = edge && mainTrack(edge)
  const word = track && VERDICT_LABEL[track.verdict].toLowerCase()
  return {
    result: headline?.total_percent != null
      ? `${formatPercent(headline.total_percent, true)}${headline.trades != null ? ` in ${plural(headline.trades, 'trade')}` : ''}`
      : daysSaid(entry),
    href: entry.report ? paperReportHref(id) : paperTradingHref(id),
    verdict: word
      ? `Edge Watch${edge.main === 'real' ? ', its real trades' : ''}: ${word}`
      : mode === 'live' && !entry.reference ? 'No reference run' : null,
    warning: track ? VERDICT_TONE[track.verdict] === 'danger' || VERDICT_TONE[track.verdict] === 'warning' : false,
  }
}
