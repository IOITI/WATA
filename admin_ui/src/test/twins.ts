// A run beside its twins, as GET /api/backtests/<run>/twins gives them. Every figure is made up.

import type { BacktestField, BacktestLimit, BacktestRunListed, BacktestTradePart, RuleOffered, RunTwins, SwitchedRule, TwinFigures, TwinRow, TwinsBeside, TwinSide } from '@/lib/types'

import { listedRun, RUN_ID, trade } from './backtests'

export const TWIN_ID = '20261102-110000-dddddd'

const field = (name: string, group: string, kind: BacktestField['kind'], value: BacktestField['value'], more: Partial<BacktestField> = {}): BacktestField => ({
  name, group, kind, label: name.replaceAll('_', ' '), value, unit: null, least: null, most: null, choices: [], source: null, ...more,
}) as BacktestField

export const PARTS_FIELDS: BacktestField[] = [
  field('first_target_percent', 'exits', 'number', 0, { unit: '%', least: 0, most: 10000 }),
  field('first_share_percent', 'exits', 'number', 50, { unit: '%', least: 1, most: 99 }),
  field('rest_stop', 'exits', 'choice', 'price_paid', { choices: ['price_paid', 'result', 'unchanged'] }),
  field('rest_stop_percent', 'exits', 'number', 0, { unit: '%', least: -100, most: 1000 }),
]
export const LIMIT_FIELDS: BacktestField[] = [
  field('limit_reference', 'entries', 'choice', 'off', { choices: ['off', 'ask', 'index'] }),
  field('limit_percent', 'entries', 'number', 0, { unit: '%', least: -10, most: 10 }),
  field('limit_wait_seconds', 'entries', 'number', 0, { unit: 's', least: 0, most: 120 }),
  field('limit_unfilled', 'entries', 'choice', 'nothing', { choices: ['nothing', 'market'] }),
  field('limit_paid', 'entries', 'choice', 'live', { choices: ['live', 'limit'] }),
]

export function twinRun(switched: SwitchedRule, more: Partial<BacktestRunListed> = {}): BacktestRunListed {
  return listedRun({ id: TWIN_ID, name: 'In two parts: Cross', switched_of: RUN_ID, switched, own_rules: switched.as === 'off' ? undefined : [switched.rule], ...more })
}

export const IN_PARTS: SwitchedRule = { rule: 'two_parts', as: 'on', values: { first_target_percent: 4, first_share_percent: 50, rest_stop: 'price_paid' } }
export const LIMITED: SwitchedRule = { rule: 'limit', as: 'on', values: { limit_reference: 'ask', limit_percent: 0.5, limit_wait_seconds: 20, limit_unfilled: 'nothing', limit_paid: 'live' } }

export function runTwins(more: Partial<RunTwins> = {}, rules: Partial<Record<RuleOffered['rule'], Partial<RuleOffered>>> = {}): RunTwins {
  return {
    run: RUN_ID, of: null, twins: [], experiment: null,
    rules: [
      { rule: 'two_parts', on: false, harsher: false, fields: PARTS_FIELDS, ...rules.two_parts },
      { rule: 'limit', on: false, harsher: false, fields: LIMIT_FIELDS, ...rules.limit },
    ],
    ...more,
  }
}

const side = (run: BacktestRunListed, total: number, trades: number): TwinSide => ({
  run, total_percent: total, profit_loss: total * 10, worst_drawdown: -6.2, trades, random_beaten: 88, repetitions: 100,
})

export function twinFigures(more: Partial<TwinFigures> = {}): TwinFigures {
  return {
    trades: {
      both: { trades: 24, points: 0.4, euros: 12.5 },
      in_two_parts: { trades: 9, points: 1.1, euros: 12.5 },
      helped: { trades: 6, points: 3.2, euros: 21 },
      cost: { trades: 3, points: -3.1, euros: -8.5 },
      after: { with: { trades: 2, percent: 1, euros: 4, won: 1, lost: 1 }, without: { trades: 1, percent: -2, euros: -3, won: 0, lost: 1 } },
    },
    edge: null,
    days: {
      days: 18, first: '2026-10-01', last: '2026-10-26', better_days: 9, worse_days: 4, with_percent: 8, without_percent: 5, mean_difference: 0.17,
      interval: [-0.08, 0.41], sign_p: 0.27, verdict: 'even', parted: 2,
    },
    ...more,
  }
}

export function twinRow(at: string, points: number | null, more: Partial<TwinRow> = {}): TwinRow {
  const made = (percent: number, id: number) => ({ trade: id, price: 10.5, units: 9, percent, euros: percent, exit: 'Stop-loss', in_two_parts: false })
  return { group: 'both', day: at.slice(0, 10), at, action: 'long', with: made(points ?? 1, 1), without: made(0, 2), points, euros: points, ...more }
}

export function twinsBeside(switched: SwitchedRule = IN_PARTS, more: Partial<TwinsBeside> = {}): TwinsBeside {
  const [base, twin] = [listedRun({ id: RUN_ID, name: 'Cross' }), twinRun(switched)]
  return {
    ...switched, ...twinFigures(), base: RUN_ID, twin: TWIN_ID, from: '2026-10-01', to: '2026-10-26',
    with: side(twin, 8, 26), without: side(base, 5, 25), other_rule: null, assumed: [], notes: [],
    list: [{ day: '2026-10-01', with: 1.2, without: 0.4, difference: 0.8, parted_at: null }, { day: '2026-10-02', with: -1, without: 0.3, difference: -1.3, parted_at: '2026-10-02T14:00:00Z' }],
    rows: [twinRow('2026-10-01T14:00:00Z', 3.2), twinRow('2026-10-01T15:00:00Z', 0), twinRow('2026-10-02T14:10:00Z', null, { group: 'after', without: null })],
    without_motivating: null,
    ...more,
  }
}

export const LIMIT_FILL = { id: 'limit_fill', name: 'A limit order’s fill', said: 'WATA has never sent Saxo an order with a limit on a turbo.' }

export function limit(more: Partial<BacktestLimit> = {}): BacktestLimit {
  return {
    reference: 'ask', counted_from: 10.4, price: 10.45, arrived_at: '2026-10-14T06:50:40Z', offered: 10.5, least: 10.44, filled: 'later', ended: null,
    over_at: '2026-10-14T06:51:04Z', then: null, ...more,
  }
}

const part = (units: number, filled_at: string, bid: number, percent: number, group: string): BacktestTradePart => ({
  units, filled_at, bid, group, reason: `${group} hit`, kind: 'first_target', performance_percent: percent, commission: 0,
})

/** The shared trade, sold in two parts: 4 of its 10 turbos at 11.00, the rest where the whole was. */
export const PARTED = trade({
  units: 10, performance_percent: 3.01,
  parts: [part(4, '2026-10-14T06:51:20Z', 11, 4.96, 'First target'), part(6, '2026-10-14T07:07:10Z', 10.66, 1.72, 'Stop of the rest')],
})
