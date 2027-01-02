// A run on bars of other sizes (internal/admin/barsizes), in words and as its charts take it. Pure.

import { formatDay, formatNumber, formatPercent } from 'ioiti-ui'

import { compareColor, MAX_COMPARED } from '@/components/charts/compare'
import type { NamedCurve } from '@/components/charts/PerformanceCharts'
import { timeframeOf } from '@/features/ta/engine/timeframes'
import { barsLabel } from '@/features/ta/signals/ruleModel'
import type { BacktestCurvePoint, OpenExperimentBody, SizeChoice, SizeCount, SizeFigures, SizeOffered, SizeRow, SizeSameTrades, SizesCompared, SizesOffer, TaRuleBars } from '@/lib/types'

import { horizonLabel } from './edge'

export const sizesPath = (runId: string): string => `/backtests/${encodeURIComponent(runId)}/sizes`

/** A size as it is read: R60 for a range, its length for bars of time. */
export function sizeName(bars: TaRuleBars): string {
  return bars.type === 'range' ? `R${bars.ticks}` : barsLabel(bars)
}

/** The sizes' names by the labels the server knows them by. */
export function namesOf(sizes: readonly Pick<SizeRow, 'label' | 'bars'>[]): (label: string) => string {
  const names = new Map(sizes.map((size) => [size.label, sizeName(size.bars)]))
  return (label) => names.get(label) ?? label
}

const several = (count: number, thing: string) => `${formatNumber(count)} ${thing}${count === 1 ? '' : 's'}`

// ── before a size is run ──

/** How many bars a day it makes, and against the run's own: half a range makes about four times the bars. */
export function barsSaid(size: SizeOffered, own: SizeOffered | undefined): string {
  const { counted } = size
  if (counted.sessions === 0) return 'Its bars could not be counted: no price is kept of its last sessions.'
  const made = `About ${formatNumber(Math.round(counted.bars_a_day))} bars a day`
  if (size.own || !own || own.counted.bars_a_day <= 0) return made
  return `${made}, ${formatNumber(counted.bars_a_day / own.counted.bars_a_day, 1)} times ${sizeName(own.bars)}`
}

/** How long a range's end waits for the end of its ten seconds, where the quotes kept say it; a length of time ends with them. */
export function waitSaid(bars: TaRuleBars, count: Pick<SizeCount, 'wait_seconds'>): string | null {
  if (bars.type !== 'range' || count.wait_seconds === null) return null
  return `From the breakout to its signal: ${formatNumber(count.wait_seconds, 1)} s, the median of the quotes kept.`
}

/** Said once under the sizes, when no quote of the run's last sessions was kept. */
export function waitUnknown(sizes: readonly Pick<SizeOffered, 'bars' | 'counted'>[]): string | null {
  if (!sizes.some((size) => size.bars.type === 'range' && size.counted.sessions > 0 && size.counted.wait_seconds === null)) return null
  return 'How long a range waits from the breakout to its signal is not known here, for want of the quotes of those days: 10 s at most.'
}

export function durationSaid(seconds: number): string {
  if (seconds < 60) return 'under a minute'
  const minutes = Math.round(seconds / 60)
  return minutes < 90 ? `about ${minutes} min` : `about ${formatNumber(minutes / 60, 1)} h`
}

/** What a size costs, before it is run; or why it cannot be. */
export function offeredSaid(size: SizeOffered, own: SizeOffered | undefined): string {
  if (size.counted.refused) return size.counted.refused.endsWith('.') ? size.counted.refused : `${size.counted.refused}.`
  if (size.counted.sessions === 0) return barsSaid(size, own)
  const run = size.seconds === null || size.own ? '' : `; its run, ${durationSaid(size.seconds)}`
  return [`${barsSaid(size, own)}${run}.`, waitSaid(size.bars, size.counted)].filter(Boolean).join(' ')
}

/** What a reader names a size by, as the server takes it: "r45" is R45, "45 s" 45S, "2m" 2. Null for what is none. */
export function sizeAsked(text: string): string | null {
  const range = /^r\s*([1-9]\d{0,5})$/i.exec(text.trim())
  return range ? `R${range[1]}` : (timeframeOf(text.trim())?.pine ?? null)
}

/** Why a size offered cannot be ticked. */
export function notOffered(size: SizeOffered): string | null {
  if (size.own) return 'The run’s own'
  if (size.taken) return 'There already'
  return size.counted.refused
}

/** What the sizes chosen will do: how many runs, about how long, and what they count for. */
export function askingSaid(chosen: readonly SizeOffered[]): string | null {
  if (chosen.length === 0) return null
  const known = chosen.every((size) => size.seconds !== null)
  const seconds = chosen.reduce((sum, size) => sum + (size.seconds ?? 0), 0)
  return `${several(chosen.length, 'run')}, one after the other${known ? `: ${durationSaid(seconds)}` : ''}. Each counts as a try.`
}

/** Why the sizes chosen cannot be asked. */
export function askingProblem(offer: Pick<SizesOffer, 'held' | 'most' | 'refused'>, chosen: number): string | null {
  if (offer.refused) return offer.refused
  if (chosen === 0) return 'Choose a size'
  const room = offer.most - offer.held
  if (chosen > room) return `${offer.most} sizes at most, the run’s own included: room for ${room} more`
  return null
}

/** An experiment to count the sizes in, to be filled in: what it expects of them is the operator's to say. */
export function sizesExperiment(name: string): OpenExperimentBody {
  return { title: `Bar sizes of ${name}`.slice(0, 200), hypothesis: '', family: 'bar-sizes', plan: '', motivated_by: [] }
}

// ── the sizes side by side ──

const ORDINAL = ['', '1st', '2nd', '3rd', '4th', '5th', '6th']

/** What the sizes of one kind say: the one that did best on the earlier days, what it made after them, and its neighbours. */
export function choiceSentences(choice: SizeChoice, compared: Pick<SizesCompared, 'held_out_from' | 'held_out_days' | 'days'>, name: (label: string) => string): string[] {
  const kind = choice.bars === 'range' ? 'range sizes' : 'lengths of time'
  const best = name(choice.best)
  const earlier = compared.days - compared.held_out_days
  const said = [`Of the ${choice.of} ${kind}, ${best} did best on the first ${several(earlier, 'day')}: ${formatPercent(choice.best_earlier, true)}.`]
  if (choice.best_later !== null && choice.later_place !== null && compared.held_out_from) {
    said.push(
      `On the ${several(compared.held_out_days, 'day')} held out, from ${formatDay(compared.held_out_from)}, it made ${formatPercent(choice.best_later, true)}: ${ORDINAL[choice.later_place] ?? choice.later_place} of the ${choice.of}.`,
    )
  }
  if (choice.best_earlier <= 0) said.push('It lost even there: no size of these is worth choosing.')
  else if (choice.neighbours_median !== null) {
    said.push(
      choice.knife_edge
        ? `The sizes beside it made ${formatPercent(choice.neighbours_median, true)} at the median: a knife edge, most likely chance.`
        : `The sizes beside it made ${formatPercent(choice.neighbours_median, true)} at the median: a plateau, not that one size alone.`,
    )
  }
  return said
}

/** What it takes for one size to be chosen, said once under the sentences. */
export function trialsSaid(compared: Pick<SizesCompared, 'trials' | 'days'>): string {
  return `${compared.trials} sizes over the ${several(compared.days, 'session')} they all tested. The best of ${compared.trials} is partly luck: each size counts as a try in the last column.`
}

/** The edge of its entries, as the run's page judges it. */
export function edgeSaid(edge: SizeFigures['edge']): { label: string; detail: string | null } {
  if (edge.tone === 'unknown' || edge.minutes === null) return { label: 'Not known', detail: 'Too few signals' }
  return {
    label: edge.tone === 'edge' ? 'An edge' : 'No edge',
    detail: `t ${formatNumber(edge.t, 2)} at ${horizonLabel(edge.minutes)}, ${formatPercent(edge.beaten, false, 0)} of draws beaten`,
  }
}

/** What its trades paid for being made, a line each, in percent of what they bought: costs, so without a plus. */
export function costsSaid(costs: SizeFigures['costs']): { total: string; detail: string } | null {
  if (!costs) return null
  const total = costs.spread_percent + costs.over_ask_percent + costs.commission_percent
  const commission = costs.commission_percent > 0 ? `, commissions ${formatPercent(costs.commission_percent, false)}` : ''
  return { total: formatPercent(total, false), detail: `Spread ${formatPercent(costs.spread_percent, false)}, paid over the ask ${formatPercent(costs.over_ask_percent, false)}${commission}` }
}

/** Whether a size takes the same trades as the run it was made from. */
export function sameSaid(same: SizeSameTrades): { label: string; detail: string } {
  if (same.of === 0) return { label: 'No trade to compare', detail: '' }
  const label = (same.share_percent ?? 0) >= 80 ? 'Mostly the same' : (same.share_percent ?? 0) >= 50 ? 'Half the same or more' : 'Mostly others'
  return { label, detail: `${same.paired} of ${same.of} entries within ${formatNumber(same.within_seconds / 60)} min, the same way` }
}

// ── the chart ──

export interface SizeCurve extends NamedCurve {
  color: string
  base: boolean
}

/** Every size done as a curve: the run's own in the colour of the text, the others in the colours that stay apart. */
export function sizeCurves(sizes: readonly SizeRow[], curves: ReadonlyMap<string, readonly BacktestCurvePoint[]>): SizeCurve[] {
  let others = 0
  return sizes.flatMap((size) => {
    const points = curves.get(size.run.id)
    if (!points) return []
    return [{
      id: size.run.id,
      name: sizeName(size.bars),
      points: points.map((point) => ({ day: point.day, value: point.cumulative })),
      base: size.base,
      color: size.base ? 'var(--foreground)' : compareColor(others++),
    }]
  })
}

/** Which are drawn: the run's own, then as many others as there are colours. With a fifth, it waits in the legend. */
export function drawnFirst(curves: readonly SizeCurve[]): string[] {
  const others = curves.filter((curve) => !curve.base).slice(0, MAX_COMPARED)
  return curves.filter((curve) => curve.base || others.includes(curve)).map((curve) => curve.id)
}

/**
 * The curves drawn once one is pressed in the legend. One more than there are colours takes the place, and the
 * colour, of the first of the others; the last one drawn stays.
 */
export function toggled(curves: readonly SizeCurve[], drawn: readonly string[], id: string): string[] {
  if (drawn.includes(id)) return drawn.length > 1 ? drawn.filter((one) => one !== id) : [...drawn]
  const own = new Set(curves.filter((curve) => curve.base).map((curve) => curve.id))
  const others = drawn.filter((one) => !own.has(one))
  const kept = own.has(id) || others.length < MAX_COMPARED ? drawn : drawn.filter((one) => one !== others[0])
  return [...kept, id]
}

/** Each curve with its colour: one drawn keeps the first of the four that no other drawn curve has. */
export function coloured(curves: readonly SizeCurve[], drawn: readonly string[]): SizeCurve[] {
  const taken = new Set<string>()
  const colours = new Map<string, string>()
  // Its own colour first for each, in the order they were drawn: the curve that came last takes the one left free.
  for (const id of drawn) {
    const curve = curves.find((one) => one.id === id)
    if (!curve) continue
    const colour = curve.base || !taken.has(curve.color) ? curve.color : Array.from({ length: MAX_COMPARED }, (_, index) => compareColor(index)).find((one) => !taken.has(one))
    if (!colour) continue
    taken.add(colour)
    colours.set(id, colour)
  }
  return curves.map((curve) => ({ ...curve, color: colours.get(curve.id) ?? 'var(--muted-foreground)' }))
}
