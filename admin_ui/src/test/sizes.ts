// A run on three ranges and two lengths of time, as GET /api/backtests/<run>/sizes gives it. Every figure is made up.

import type { BacktestRunListed, MarketDayMatrix, RunSizes, SizeCompared, SizeOffered, SizeRow, SizesOffer, TaRuleBars } from '@/lib/types'

export const BASE = '20261102-090000-aaaaaa'

const bars = (label: string): TaRuleBars => (label.startsWith('R') ? { type: 'range', ticks: Number(label.slice(1)) } : { type: 'time', timeframe: label })

export const matrix = (columns: string[], labels: string[]): MarketDayMatrix => ({
  columns,
  rows: labels.map((label) => ({
    configuration: label, name: label, n: 30, mean: 0.4,
    cells: columns.map((column, index) => ({
      column, n: index === 0 ? 12 : 3, mean: 1.2 - index, median: 1, up: 2, down: 1, days: [], few: index > 0, p: index === 0 ? 0.3 : null, q: null, marked: false,
    })),
  })),
  minimum: 5, permutations: 2000, q: 0.1, tested: labels.length, marked: 0,
})

export function sizeRun(id: string, label: string, state = 'done'): BacktestRunListed {
  return {
    id, kind: 'run', name: label === 'R60' ? 'Cross' : `${label}: Cross`, tags: [], favourite: false, from: '2026-10-01', to: '2026-10-30', indice: 'us100',
    source: { kind: 'pine', script: { id: 's', version: 3, name: 'Cross' }, from_rule: null, signals: null },
    chart: { asset: { provider: 'capital', key: 'US100' }, side: 'bid', bars: bars(label) }, changes: {},
    status: { state, created_at: '2026-11-02T09:00:00Z', error: null }, headline: null, position: null, sizes_of: id === BASE ? null : BASE,
  } as unknown as BacktestRunListed
}

const counted = (a_day: number, under = false) => ({ sessions: 10, bars_a_day: a_day, loaded: a_day * 2, shared_rows_percent: under ? 61 : 8, under_data: under, wait_seconds: 4.2, refused: null })

export function sizeRow(label: string, total: number, more: Partial<SizeRow> = {}): SizeRow {
  const id = label === 'R60' ? BASE : `20261102-1000${label.padStart(2, '0').slice(-2)}-bbbbbb`
  const under = label === 'R30'
  return {
    label, bars: bars(label), base: label === 'R60', run: sizeRun(id, label), counted: counted(under ? 3600 : 900, under),
    assumed: under ? [{ id: 'bars_under_data', name: "Bars under the data's resolution", said: 'More than half of these bars end in the same ten seconds as another.' }] : [],
    figures: {
      edge: { tone: label === 'R60' ? 'edge' : 'none', minutes: 30, t: label === 'R60' ? 3.1 : 0.8, beaten: 97 }, days: 30, bars_a_day: 900, signals_a_day: 6.4, trades: 64,
      total_percent: total, per_trade_percent: 0.21, worst_drawdown: -9.4, random_beaten: 96, costs: { spread_percent: 0.42, over_ask_percent: 0.11, commission_percent: 0, commission: 0 },
    },
    judged: { checks: [], verdict: { tone: label === 'R60' ? 'pass' : 'fail', sentence: 'Said by the bar.' } },
    ...more,
  }
}

const sized = (label: string, earlier: number, later: number, own = false): SizeCompared => ({
  label, total_percent: earlier + later, earlier_percent: earlier, later_percent: later,
  deflated_sharpe: { probability: 0.71, sharpe_daily: 0.1, expected_max_sharpe_daily: 0.08, trials: 5, days: 30, sentence: '' },
  same_trades: own ? null : { paired: 40, of: 64, share_percent: 63, within_seconds: 300, paired_mean: { against: 0.3, own: 0.2 }, alone: { against: 24, against_mean: 0.1, own: 31, own_mean: -0.4 } },
})

export function runSizes(more: Partial<RunSizes> = {}): RunSizes {
  const labels = ['R30', 'R60', 'R90', '1', '5']
  return {
    base: BASE, name: 'Cross', from: '2026-10-01', to: '2026-10-30', asset: { provider: 'capital', key: 'US100' }, most: 6, held: 5, experiment: null,
    sizes: [sizeRow('R30', -12.5), sizeRow('R60', 14.2), sizeRow('R90', 6.1), sizeRow('1', 2.2), sizeRow('5', -3)],
    compared: {
      days: 30, first: '2026-10-01', last: '2026-10-30', held_out_from: '2026-10-22', held_out_days: 9, trials: 5, against: 'R60',
      sizes: [sized('R30', -10, -2.5), sized('R60', 11, 3.2, true), sized('R90', 4, 2.1), sized('1', 1, 1.2), sized('5', -2, -1)],
      choices: [
        { bars: 'range', of: 3, best: 'R60', best_earlier: 11, best_later: 3.2, later_place: 1, neighbours_median: -3, knife_edge: true, robust: 'R90' },
        { bars: 'time', of: 2, best: '1', best_earlier: 1, best_later: 1.2, later_place: 1, neighbours_median: 0.8, knife_edge: false, robust: '1' },
      ],
      by_day: Array.from({ length: 20 }, (_, index) => ({ day: `2026-10-${String(index + 1).padStart(2, '0')}`, shape: index % 2 ? 'range' : null, size: index % 2 ? 'quiet' : null, values: [-1, 1, 0.5, 0, 0] })),
      by_shape: matrix(['trend_up', 'range'], labels), by_size: matrix(['quiet', 'normal'], labels),
    },
    ...more,
  }
}

const offered = (label: string, a_day: number, more: Partial<SizeOffered> = {}): SizeOffered => ({
  label, bars: bars(label), own: false, taken: false, counted: counted(a_day), seconds: a_day / 5, ...more,
})

export function sizesOffer(more: Partial<SizesOffer> = {}): SizesOffer {
  return {
    base: BASE, name: 'Cross', asset: 'capital/US100', held: 1, most: 6, experiment: null, refused: null,
    sizes: [
      offered('R60', 900, { own: true, taken: true }), offered('R30', 3600, { counted: counted(3600, true) }), offered('R45', 1600), offered('R90', 400),
      offered('R5', 0, { seconds: null, counted: { ...counted(0), refused: 'This engine day has more than 40,000 bars of R5 on capital/US100' } }),
    ],
    ...more,
  }
}
