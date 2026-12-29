// Market days answers (GET /api/market-days and /days/{day}) for the tests: a week of November 2026 of
// capital/US100, two configurations picked, New York's hours against Paris's.

import type {
  MarketDayAlike,
  MarketDayCell,
  MarketDayConfiguration,
  MarketDayDetail,
  MarketDayEarly,
  MarketDayFeatures,
  MarketDayMatrix,
  MarketDays,
  MarketDaySession,
  MarketDaySettings,
  MarketDaySkill,
  MarketDayToday,
  MarketDayTwin,
  MarketDayType,
  MarketDayCalibration,
} from '@/lib/types'

export const NIGHTLY: MarketDayConfiguration = {
  id: '2bb6f8514b16', name: 'Kernel VWAP v6', run: '20261119-180000-aaaaaa', from: '2026-10-16', to: '2026-11-06',
  stale: false, nightly: true, indice: 'us100', total_percent: 12.4, distinct: [],
}

export const OTHER: MarketDayConfiguration = {
  id: '9f0c1d2e3a4b', name: 'Kernel VWAP v5', run: '20261118-090000-bbbbbb', from: '2026-10-16', to: '2026-11-06',
  stale: true, nightly: false, indice: 'us100', total_percent: -3.1, distinct: ['stoploss_percent'],
}

// A live rule's own rows: its real trades and its days on paper.
export const RULE = 'f13986be5e9b'
export const REAL: MarketDayConfiguration = {
  id: `real-${RULE}`, kind: 'real', rule: RULE, name: 'Kernel VWAP R60, real trades', run: null, from: '2026-10-30T12:00:00Z', to: null,
  stale: false, nightly: false, indice: 'us100', total_percent: null, distinct: [],
}
export const PAPER: MarketDayConfiguration = { ...REAL, id: `paper-${RULE}`, kind: 'paper', name: 'Kernel VWAP R60, on paper', stale: true }

export function session(day: string, changes: Partial<MarketDaySession> = {}): MarketDaySession {
  return {
    day, weekday: 'Monday', us: 'open', us_name: null, status: 'typed', shape: 'mixed', direction: 'up', size: 'normal',
    gap: 'flat', before: 'normal', label: 'mixed', matches: true, borrowed: false, lockbox: false, range_percent: 1.4,
    relative_range: 1.0, change_percent: 0.2, releases: [], release: 'without', release_places: {}, look: null,
    results: {}, best: null,
    ...changes,
  }
}

export const SESSIONS: MarketDaySession[] = [
  session('2026-11-02', {
    weekday: 'Monday', shape: 'trend_up', label: 'trend_up', size: 'expansion', range_percent: 2.6, relative_range: 1.62,
    results: { [NIGHTLY.id]: { percent: 1.24, trades: 2, wins: 1, partial: false }, [OTHER.id]: { percent: -0.5, trades: 1, wins: 0, partial: false } },
    best: { configuration: NIGHTLY.id, tied: false },
  }),
  session('2026-11-03', {
    weekday: 'Tuesday', shape: 'range', label: 'range', direction: null, size: 'quiet', range_percent: 0.8, relative_range: 0.55,
    results: { [NIGHTLY.id]: { percent: 0.5, trades: 1, wins: 1, partial: false }, [OTHER.id]: { percent: 0.52, trades: 1, wins: 1, partial: false } },
    best: { configuration: null, tied: true },
  }),
  session('2026-11-04', {
    weekday: 'Wednesday', shape: 'reversal', label: 'reversal', direction: 'up', releases: ['FOMC'], release: 'with',
    release_places: { FOMC: 'inside' },
  }),
  session('2026-11-05', {
    weekday: 'Thursday', shape: 'trend_down', label: 'trend_down', direction: 'down', size: 'expansion', range_percent: 6.2,
    relative_range: 3.1, results: { [NIGHTLY.id]: { percent: -2, trades: 1, wins: 0, partial: true } },
  }),
  session('2026-11-06', {
    weekday: 'Friday', status: 'thin', shape: null, direction: null, size: null, label: null, matches: false, range_percent: null,
    relative_range: null,
  }),
]

export function cell(column: string, changes: Partial<MarketDayCell> = {}): MarketDayCell {
  return { column, n: 0, mean: null, median: null, up: 0, down: 0, days: [], few: true, p: null, marked: false, ...changes }
}

export const MATRIX: MarketDayMatrix = {
  columns: ['trend_up', 'trend_down', 'reversal', 'range', 'mixed'],
  rows: [
    {
      configuration: NIGHTLY.id, name: NIGHTLY.name, n: 12, mean: 0.31,
      cells: [
        cell('trend_up', { n: 7, mean: 1.2, median: 1.1, up: 5, down: 2, days: ['2026-11-02'], few: false, p: 0.004, q: 0.02, marked: true, apart: 1.6 }),
        cell('trend_down', { n: 1, mean: -2, median: -2, up: 0, down: 1, days: ['2026-11-05'] }),
        cell('reversal'),
        cell('range', { n: 5, mean: -0.4, median: -0.3, up: 2, down: 3, days: ['2026-11-03'], few: false, p: 0.4, q: 0.6 }),
        cell('mixed'),
      ],
    },
    {
      configuration: OTHER.id, name: OTHER.name, n: 2, mean: 0.01,
      cells: [
        cell('trend_up', { n: 1, mean: -0.5, median: -0.5, up: 0, down: 1, days: ['2026-11-02'] }),
        cell('trend_down'),
        cell('reversal'),
        cell('range', { n: 1, mean: 0.52, median: 0.52, up: 1, down: 0, days: ['2026-11-03'] }),
        cell('mixed'),
      ],
    },
  ],
  minimum: 5, permutations: 2000, q: 0.1, tested: 2, marked: 1,
}

export function marketDays(changes: Partial<MarketDays> = {}): MarketDays {
  return {
    asset: 'capital/US100',
    assets: [
      { ref: 'capital/US100', provider: 'capital', key: 'US100', description: 'US Tech 100', bars: true, sessions: 5, first: '2026-11-02', last: '2026-11-06', pending: 0 },
      { ref: 'dukascopy/us100', provider: 'dukascopy', key: 'us100', description: 'Nasdaq 100', bars: true, sessions: 190, first: '2026-02-16', last: '2026-11-06', pending: 0 },
    ],
    window: 'day',
    windows: [
      { name: 'day', label: 'Whole session', start: '02:00', end: '16:00', timezone: 'America/New_York', end_timezone: null },
      { name: 'before_us', label: 'Before the US open', start: '02:00', end: '09:30', timezone: 'America/New_York', end_timezone: null },
      { name: 'us', label: 'US session', start: '09:30', end: '16:00', timezone: 'America/New_York', end_timezone: null },
    ],
    by: 'shape',
    views: ['shape', 'size', 'gap', 'before', 'early_size', 'early_shape', 'release', 'release_kind'],
    early_cut: 60,
    releases: 'all',
    release_kinds: ['FOMC', 'CPI', 'NFP', 'PCE'],
    release_kinds_known: ['FOMC', 'CPI', 'NFP', 'PCE', 'PPI', 'RETAIL', 'GDP', 'JOLTS'],
    market_timezone: 'America/New_York',
    trading_timezone: 'Europe/Paris',
    from: '2026-11-02', to: '2026-11-06', first: '2026-11-02', last: '2026-11-06',
    sessions: SESSIONS,
    configurations: [NIGHTLY, OTHER],
    picked: [NIGHTLY.id, OTHER.id],
    rules: [],
    real: true,
    outside: { [NIGHTLY.id]: 2, [OTHER.id]: 0 },
    matrix: MATRIX,
    frequencies: { typed: 4, shapes: { trend_up: 1, trend_down: 1, reversal: 1, range: 1, mixed: 0 }, sizes: { quiet: 1, normal: 1, expansion: 2 } },
    noted: {},
    settings: { revision: 0, changed_at: null, minimum_days: 5, custom_windows: false, thresholds_changed: [] },
    lockbox: null,
    backtests: true,
    ...changes,
  }
}

export const FEATURES: MarketDayFeatures = {
  start: '2026-11-02T07:00:00Z', end: '2026-11-02T21:00:00Z', minutes: 840, bars: 836, coverage: 0.995, longest_hole: 2,
  open: 25000, high: 25650, low: 24990, close: 25600, high_minute: 800, low_minute: 5, change_percent: 2.4, range_percent: 2.64,
  volatility_percent: 1.9, steps: 168, efficiency: 0.19, efficiency_walk: 2.46, close_location: 0.92, body_share: 0.91,
  updates: 310000, average_price: 25310.5, average_weighted: true, average_crosses: 3, above_average_share: 0.81,
  gap_percent: 0.21, gap_touched_minute: 42, first_hour: { range_percent: 0.4, share: 0.15, change_percent: 0.3 },
  reversals: { '0.3': 2 }, major_turns: 0,
}

export const TREND_UP: MarketDayType = {
  shape: 'trend_up', direction: 'up', size: 'expansion',
  rules: [
    { shape: 'reversal', direction: 'up', checks: [
      { name: 'first_move_share', value: 0.015, bound: 'at_least', limit: 0.35, met: false },
      { name: 'major_turns', value: 0, bound: 'at_most', limit: 1, met: true },
    ] },
    { shape: 'trend_up', direction: 'up', checks: [
      { name: 'efficiency_walk', value: 2.46, bound: 'at_least', limit: 2, met: true },
      { name: 'body_share', value: 0.91, bound: 'at_least', limit: 0.6, met: true },
      { name: 'close_toward', value: 0.92, bound: 'at_least', limit: 0.7, met: true },
      { name: 'change_percent', value: 2.4, bound: 'at_least', limit: 0, met: true },
    ] },
  ],
}

/** Minute bars from 07:00 UTC on: `count` of them, rising a point a minute. */
export function minuteBars(start: string, count: number, from = 25000): MarketDayDetail['bars'] {
  const t0 = Date.parse(start) / 1000
  return Array.from({ length: count }, (_, index) => [t0 + index * 60, from + index, from + index + 2, from + index - 1, from + index + 1])
}

export function marketDay(changes: Partial<MarketDayDetail> = {}): MarketDayDetail {
  const bars = minuteBars('2026-11-02T07:00:00Z', 840)
  return {
    day: '2026-11-02', weekday: 'Monday', asset: 'capital/US100', us: 'open', us_name: null,
    previous: { close: 24947.5, session: '2026-10-30' },
    market_timezone: 'America/New_York', trading_timezone: 'Europe/Paris',
    windows: [
      {
        name: 'day', label: 'Whole session', status: 'typed', features: FEATURES,
        context: { median_range_percent: 1.63, relative_range: 1.62, relative_activity: null, reversals: 2, reversal_size_percent: 0.4, gap: 'flat', borrowed: false, sessions_before: 10 },
        type: TREND_UP, before: { day: '2026-10-30', shape: 'range', size: 'quiet' },
        start: '2026-11-02T07:00:00Z', end: '2026-11-02T21:00:00Z',
        average: bars.slice(0, 5).map(([t, , , , close]) => [t, close]),
      },
      {
        name: 'us', label: 'US session', status: 'no_context', features: { ...FEATURES, start: '2026-11-02T14:30:00Z' }, context: null, type: null, before: null,
        start: '2026-11-02T14:30:00Z', end: '2026-11-02T21:00:00Z', average: [],
      },
    ],
    us_open: '2026-11-02T14:30:00Z',
    bars,
    releases: [{ event: 'ISM', time_new_york: '10:00', at: '2026-11-02T15:00:00Z' }],
    lockbox: false,
    ranking: {
      day: [
        { configuration: NIGHTLY.id, name: NIGHTLY.name, run: NIGHTLY.run, run_day: '2026-11-02', stale: false, partial: false, percent: 1.24, profit_loss: 12.4, trades: 2, wins: 1, drawdown: -0.8, worst_within: -2.1, carried: false, rank: 1, tied: false, best: true, worst: false },
        { configuration: OTHER.id, name: OTHER.name, run: OTHER.run, run_day: '2026-11-02', stale: true, partial: false, percent: -0.5, profit_loss: -5, trades: 1, wins: 0, drawdown: -0.5, worst_within: -1, carried: false, rank: 2, tied: false, best: false, worst: true },
      ],
      us: [],
    },
    untested: [],
    every: false,
    earlier: '2026-10-30',
    later: '2026-11-03',
    thresholds: { trend_walk: 2 },
    ...changes,
  }
}

export function marketDaySettings(changes: Partial<MarketDaySettings> = {}): MarketDaySettings {
  return {
    revision: 3, changed_at: '2026-11-20T10:00:00Z',
    windows: marketDays().windows,
    custom_windows: false,
    thresholds: [
      { name: 'trend_walk', value: 2, default: 2, low: 0.5, high: 10, what: 'A trend went at least this straight', whole: false, changed: false },
      { name: 'range_reversals', value: 4, default: 3, low: 0, high: 50, what: 'A range turned at least this many times', whole: true, changed: true },
    ],
    minimum_days: 5, minimum_days_bounds: [2, 60], min_coverage: 0.9, min_coverage_bounds: [0.5, 1],
    ...changes,
  }
}

export function marketDayCalibration(changes: Partial<MarketDayCalibration> = {}): MarketDayCalibration {
  const frequencies = { typed: 190, shapes: { trend_up: 30, trend_down: 25, reversal: 20, range: 40, mixed: 75 }, sizes: { quiet: 40, normal: 110, expansion: 40 } }
  return {
    asset: 'dukascopy/us100', window: 'day', least: 40, revision: 3,
    current: { thresholds: { trend_walk: 2, range_reversals: 4 }, frequencies },
    suggested: {
      thresholds: { trend_walk: 1.8, range_reversals: 4 },
      changes: { trend_walk: 1.8 },
      frequencies: { ...frequencies, shapes: { ...frequencies.shapes, trend_up: 36, mixed: 69 } },
    },
    ...changes,
  }
}

export function skill(changes: Partial<MarketDaySkill> = {}): MarketDaySkill {
  return { guesses: 120, right: 70, usual_right: 62, better: 14, worse: 6, p: 0.115, least: 30, verdict: 'no_better', ...changes }
}

/** A session's look after its first minutes: quiet and a range, of which most ended quiet. */
export function early(minutes = 60, changes: Partial<MarketDayEarly> = {}): MarketDayEarly {
  return {
    minutes,
    look: { shape: 'range', size: 'quiet', direction: 'up', range_percent: 0.3, relative_range: 0.6, median_range_percent: 0.5, change_percent: 0.05, reversals: 3, sessions_before: 10 },
    final: { shape: 'trend_up', size: 'expansion', direction: 'up', rest: 'up' },
    sessions: 150, borrowed: 120,
    endings: {
      size: { looked: 'quiet', sessions: 9, ended: { quiet: 7, normal: 2, expansion: 0 }, most: 'quiet', most_count: 7 },
      shape: { looked: 'range', sessions: 12, ended: { trend_up: 2, trend_down: 1, reversal: 0, range: 5, mixed: 4 }, most: 'range', most_count: 5 },
      direction: { looked: 'up', sessions: 80, ended: { up: 43, down: 37 }, most: 'up', most_count: 43 },
    },
    skill: {
      size: skill({ right: 81, usual_right: 62, better: 24, worse: 5, p: 0.0005, verdict: 'better' }),
      shape: skill(),
      direction: skill({ guesses: 12, right: 6, usual_right: 6, better: 2, worse: 2, p: 1, verdict: 'too_few' }),
    },
    ...changes,
  }
}

export function twin(day: string, changes: Partial<MarketDayTwin> = {}): MarketDayTwin {
  return {
    day, distance: 0.42, standing: 0.03, closeness: 'very_alike', shares: ['size', 'direction'], differs: ['gap'],
    weekday: 'Tuesday', shape: 'trend_up', direction: 'up', size: 'expansion', borrowed: false, asset: null, lockbox: false,
    results: { [NIGHTLY.id]: { percent: 0.8, trades: 1, wins: 1 } },
    ...changes,
  }
}

export function marketDayAlike(changes: Partial<MarketDayAlike> = {}): MarketDayAlike {
  return {
    day: '2026-11-02', asset: 'capital/US100', window: 'day', status: 'typed', lockbox: false,
    reference: { sessions: 190, borrowed: 160, first: '2026-02-16' },
    early: [early(30, { look: { ...early().look, shape: 'mixed', size: 'normal' } }), early(60)],
    twins: {
      whole: {
        way: 'whole', minutes: null, known: true, compared: 189, enough: true,
        twins: [
          twin('2026-10-20'),
          twin('2026-09-08', { distance: 0.71, standing: 0.14, closeness: 'alike', shares: ['size'], differs: [], borrowed: true, asset: 'dukascopy/us100', results: {} }),
        ],
        nearest: twin('2026-10-20'),
        means: { [NIGHTLY.id]: { n: 1, mean: null }, [OTHER.id]: { n: 0, mean: null } },
      },
      start: {
        way: 'start', minutes: 60, known: true, compared: 150, enough: true, twins: [],
        nearest: twin('2026-08-11', { distance: 1.9, standing: 0.71, closeness: null }),
        means: {},
      },
    },
    most: 5,
    rows: [{ id: NIGHTLY.id, name: NIGHTLY.name }, { id: OTHER.id, name: OTHER.name }],
    ...changes,
  }
}

export function marketDayToday(changes: Partial<MarketDayToday> = {}): MarketDayToday {
  return {
    day: '2026-11-06', asset: 'capital/US100', market_timezone: 'America/New_York', session: 'under_way', us: 'open', us_name: null,
    current: 'before_us',
    windows: [
      { name: 'day', label: 'Whole session', start: '2026-11-06T07:00:00Z', end: '2026-11-06T21:00:00Z', state: 'under_way', minutes_in: 75, status: 'in_progress', type: null, early: early(60) },
      { name: 'before_us', label: 'Before the US open', start: '2026-11-06T07:00:00Z', end: '2026-11-06T14:30:00Z', state: 'under_way', minutes_in: 75, status: 'in_progress', type: null, early: early(60) },
      { name: 'us', label: 'US session', start: '2026-11-06T14:30:00Z', end: '2026-11-06T21:00:00Z', state: 'not_started', minutes_in: null, status: null, type: null, early: null },
    ],
    at: '2026-11-06T08:15:00Z',
    ...changes,
  }
}
