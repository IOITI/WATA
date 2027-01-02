// The two rules that a backtest can trade by and WATA does not: a position sold in two parts, an entry bought with a limit.
// What their settings are called, which of them the form shows, and what a trade and a signal say of them. Pure.

import { formatNumber, formatPercent } from 'ioiti-ui'
import type { StatusTone } from 'ioiti-ui'

import { typedPercent } from '@/lib/percent'
import type { BacktestField, BacktestLimit, BacktestTrade, BacktestValue, OwnRule } from '@/lib/types'

export const RULE_TITLE: Record<OwnRule, string> = { two_parts: 'Exits in two parts', limit: 'Entries with a limit' }

/** The setting that puts each rule on, and the others, which say nothing without it. */
const SETTINGS: Record<OwnRule, readonly [string, ...string[]]> = {
  two_parts: ['first_target_percent', 'first_share_percent', 'rest_stop', 'rest_stop_percent'],
  limit: ['limit_reference', 'limit_percent', 'limit_wait_seconds', 'limit_unfilled', 'limit_paid'],
}

/** How far over the ask a limit is has no value of its own: whoever puts the rule on says it. */
export const MUST_BE_SAID = 'limit_percent'

const CHOICES: Record<string, Record<string, string>> = {
  limit_reference: { off: 'Off: bought at the market', ask: 'From the ask when it is sent', index: 'From the ask the index says' },
  limit_unfilled: { nothing: 'Buys nothing', market: 'Buys at the market' },
  limit_paid: { live: 'The live price', limit: 'Its limit' },
  rest_stop: { price_paid: 'To the price paid', result: 'To a result', unchanged: 'Stays where it is' },
}

/** A choice of a setting in words, or as the server names it. */
export function choiceLabel(name: string, choice: string): string {
  return CHOICES[name]?.[choice] ?? choice
}

type Values = (name: string) => string

export function ruleOf(name: string): OwnRule | null {
  return (Object.keys(SETTINGS) as OwnRule[]).find((rule) => SETTINGS[rule].includes(name)) ?? null
}

/** The rules these settings are of, each once. */
export function ownRulesOf(names: readonly string[]): OwnRule[] {
  return (Object.keys(SETTINGS) as OwnRule[]).filter((rule) => names.some((name) => ruleOf(name) === rule))
}

/** Whether a rule is on with these values, as typed. */
export function ruleOn(rule: OwnRule, value: Values): boolean {
  return rule === 'two_parts' ? Number(value('first_target_percent')) > 0 : ['ask', 'index'].includes(value('limit_reference'))
}

/** Whether the form shows a setting: one of a rule that is off says nothing, but the one that puts it on. */
export function settingShown(name: string, value: Values): boolean {
  const rule = ruleOf(name)
  if (!rule || name === SETTINGS[rule][0]) return true
  return ruleOn(rule, value) && (name !== 'rest_stop_percent' || value('rest_stop') === 'result')
}

/** What stops a request with these rules, the server's own refusals said before it is sent. */
export function ruleProblems(value: Values, said: ReadonlySet<string>, swept: readonly string[]): string[] {
  const problems: string[] = []
  if ((ruleOn('limit', value) || swept.includes('limit_reference')) && !said.has(MUST_BE_SAID) && !swept.includes(MUST_BE_SAID)) {
    problems.push('Say the limit: how far over the ask, in percent (0 for the ask itself).')
  }
  for (const rule of Object.keys(SETTINGS) as OwnRule[]) {
    const [first, ...others] = SETTINGS[rule]
    if (ruleOn(rule, value) || swept.includes(first)) continue
    if (others.some((name) => swept.includes(name))) problems.push(`${RULE_TITLE[rule]}: put the rule on before trying several of its values.`)
  }
  return problems
}

/** What to know of a rule before asking for a run with it. */
export function ruleHints(rule: OwnRule, value: Values): { tone: StatusTone; text: string }[] {
  if (!ruleOn(rule, value)) return []
  const hints: { tone: StatusTone; text: string }[] = []
  if (rule === 'two_parts') {
    const first = Number(value('first_target_percent'))
    for (const [name, called] of [['day_profit_target', 'day’s profit target'], ['max_profit_percent', 'take-profit']]) {
      const level = Number(value(name))
      if (level > 0 && level <= first) {
        hints.push({ tone: 'warning', text: `The ${called} (${typedPercent(level)}) is not above the first target (${typedPercent(first)}): it sells the whole position first, so the rule has little to do.` })
      }
    }
    hints.push({ tone: 'neutral', text: 'With one turbo there is no first part. The second sale costs its own delay, slippage and commission. WATA does not sell in two parts: such a run cannot be a rule’s reference.' })
    return hints
  }
  hints.push({ tone: 'warning', text: 'How a limit is filled is a model: WATA has never sent Saxo one. It is filled here when a market order would have paid no more than the limit.' })
  if (Number(value('limit_wait_seconds')) === 0) {
    hints.push({ tone: 'warning', text: 'Filled at once or not at all exists here only: Saxo took no such order on the turbos. Live, WATA would have to send it and take it back.' })
  }
  hints.push({
    tone: 'neutral',
    text: `${value('limit_reference') === 'ask' ? 'Saxo sends a turbo a new quote about every 30 s, so a limit also leaves out entries because their quote was old. ' : ''}An entry sells the other side first: one that is not filled leaves the account without a position.`,
  })
  return hints
}

// ── a rule's values, said ──

const over = (percent: number, of: string) => (percent === 0 ? `at ${of}` : `${formatPercent(Math.abs(percent), false)} ${percent > 0 ? 'over' : 'under'} ${of}`)

/** A rule as it was put on, in one line. */
export function valuesSaid(rule: OwnRule, values: Record<string, BacktestValue>, fields: readonly BacktestField[] = []): string {
  const value = (name: string) => values[name] ?? fields.find((field) => field.name === name)?.value
  const number = (name: string) => Number(value(name) ?? 0)
  if (rule === 'two_parts') {
    const stop = value('rest_stop')
    const rest = stop === 'unchanged' ? 'the rest keeps its stop' : `the rest’s stop then goes to ${stop === 'result' ? formatPercent(number('rest_stop_percent'), true) : 'the price paid'}`
    return `${formatPercent(number('first_share_percent') || 50, false, 0)} of the turbos sold at ${formatPercent(number('first_target_percent'), true)}, ${rest}.`
  }
  const wait = number('limit_wait_seconds')
  const then = value('limit_unfilled') === 'market' ? 'bought at the market then' : 'nothing bought then'
  const paid = value('limit_paid') === 'limit' ? ', every fill paid at the limit' : ''
  const limit = over(number('limit_percent'), value('limit_reference') === 'index' ? 'the ask the index says' : 'the ask')
  return `A limit ${limit}, ${wait > 0 ? `waited for ${formatNumber(wait)} s` : 'filled at once or not at all'}, ${then}${paid}.`
}

// ── a trade's ──

/** What became of an entry's limit, in one line. */
export function limitSaid(limit: BacktestLimit): string {
  const price = `Limit ${limit.price}, counted from ${limit.reference === 'index' ? 'the ask the index says' : 'the ask'} ${limit.counted_from}`
  if (limit.filled === 'on_arrival') return `${price}: filled as it reached Saxo`
  if (limit.filled === 'later') return `${price}: filled while it waited`
  const ended = {
    wait: 'its wait was over',
    signal: 'another signal came',
    hours: 'the hours of entries were over',
    release: 'a US release was near',
    day: 'the day’s prices ended',
  }[limit.ended ?? 'wait']
  const least = limit.least !== null ? `, the least offered ${limit.least}` : ', nothing offered'
  return `${price}: not reached when ${ended}${least}${limit.then === 'market' ? '; bought at the market then' : ''}`
}

/** The stop that the rest of a position had once its first part was sold, null when it kept its own. */
export function restStop(
  trade: BacktestTrade,
  settings: { stoploss_percent: number; rest_stop: string | null; rest_stop_percent: number },
): { from: string; price: number; percent: number } | null {
  if (!trade.parts?.length || settings.rest_stop === 'unchanged') return null
  const percent = settings.rest_stop === 'result' ? settings.rest_stop_percent : 0
  // Never lower than the position's own.
  if (percent <= settings.stoploss_percent) return null
  return { from: trade.parts[0].filled_at, price: trade.entry.price * (1 + percent / 100), percent }
}
