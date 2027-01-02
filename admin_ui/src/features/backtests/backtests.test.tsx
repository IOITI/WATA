import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ThemeProvider, ToastProvider } from 'ioiti-ui'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryRouter, RouterProvider, useLocation } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import type {
  BacktestBreakdowns,
  BacktestConfiguration,
  BacktestConfigurationChange,
  BacktestConfigurationPage,
  BacktestDayIndicator,
  BacktestEdge,
  BacktestOptions,
  BacktestReconciliation,
  BacktestRemaking,
  BacktestRun,
  BacktestSweep,
  BacktestTrade,
  BacktestTurboMeasure,
  BacktestTurboModel,
  DataAsset,
  PriceBarRow,
  Session,
  TaRule,
  TaScriptSummary,
} from '@/lib/types'
import {
  configuration,
  CONFIGURATION_ID,
  configurationPage,
  configurationRun,
  day,
  listedRun,
  OPTIONS,
  PAPER_REPORT_ID,
  paperReport,
  run,
  RUN_ID,
  SETTINGS,
  signal,
  SUMMARY,
  trade,
} from '@/test/backtests'
import { charts, resetCharts, seriesOf } from '@/test/fakeCharts'
import { engines, resetVela, velas } from '@/test/fakeVela'
import { findPart } from '@/test/parts'
import { stubSystemTheme } from '@/test/systemTheme'
import { limit, LIMIT_FILL, LIMITED, PARTED } from '@/test/twins'
import { WithTrail } from '@/test/WithTrail'

import { BacktestsPage } from './BacktestsPage'
import { ConfigurationPage } from './ConfigurationPage'
import { ComparePage } from './ComparePage'
import { ExperimentsPage } from './ExperimentsPage'
import { DayPage } from './DayPage'
import { NewBacktestPage } from './NewBacktestPage'
import { PendingRemovalsProvider } from './PendingRemovalsProvider'
import { RunPage } from './RunPage'

vi.mock('lightweight-charts', async () => (await import('@/test/fakeCharts')).fakeLightweightCharts)
vi.mock('@luxalgo/vela', async () => (await import('@/test/fakeVela')).fakeVelaCore)
vi.mock('@luxalgo/vela-pinets', async () => (await import('@/test/fakeVela')).fakeVelaPinets)
// The script's inputs, as PineTS reads them in the page's worker.
vi.mock('@/features/ta/engine/pineWorkerClient', () => ({
  PineWorkerClient: class {
    compile = async () => ({
      id: 1,
      ok: true,
      op: 'compile',
      declaration: 'indicator',
      inputs: [{ id: 'in_0', name: 'Fast length', title: 'Fast length', varId: 'fastLength', type: 'int', defval: 9, minval: 1 }],
    })
    terminate() {}
  },
}))

const SESSION: Session = {
  authenticated: true,
  version: '0.20.0',
  timezone: 'Europe/Paris',
  actions_enabled: true,
  config_edit_enabled: true,
  backtests_enabled: true,
  totp_enabled: false,
  restart_required: false,
}

const SOURCE = `//@version=6
indicator("EMA cross")
fastLength = input.int(9, "Fast length", minval = 1)
fast = ta.ema(close, fastLength)
alertcondition(ta.crossover(close, fast), title = "Cross up", message = '{"action": "long"}')
alertcondition(ta.crossunder(close, fast), title = "Cross down", message = '{"action": "short"}')
`

const SCRIPT: TaScriptSummary = {
  id: '8c2df05570d5',
  name: 'EMA cross',
  kind: 'indicator',
  description: '',
  pine_version: 6,
  library_name: null,
  imports: [],
  version: 1,
  versions: [{ number: 1, saved_at: '2026-10-19T10:00:00+00:00', size: 300, sha256: 'x' }],
  created_at: '2026-10-19T10:00:00+00:00',
  updated_at: '2026-10-19T10:00:00+00:00',
}

// A second script, at its second version: what a script's page asks the form for.
const OTHER: TaScriptSummary = {
  ...SCRIPT,
  id: 'aaaabbbbcccc',
  name: 'Breakout',
  version: 2,
  versions: [SCRIPT.versions[0], { number: 2, saved_at: '2026-10-20T10:00:00+00:00', size: 320, sha256: 'y' }],
}

const RULE: TaRule = {
  id: 'r00000000001',
  name: 'EMA cross on US100',
  asset: { provider: 'capital', key: 'US100' },
  side: 'bid',
  bars: { type: 'range', ticks: 40 },
  script: { id: SCRIPT.id, version: 1, sha256: 'x' },
  libraries: [],
  inputs: [{ id: 'in_0', var: 'fastLength', title: 'Fast length', value: 12 }],
  alerts: [{ title: 'Cross up', action: 'long' }],
  alert_calls: 'ignore',
  confidence_plot: null,
  indice: 'us100',
  mode: 'shadow',
  created_at: '2026-10-19T10:00:00+00:00',
  updated_at: '2026-10-19T10:00:00+00:00',
  mode_changed_at: '2026-10-19T10:00:00+00:00',
  script_name: 'EMA cross',
  latest: { script: 1, libraries: {} },
}

function asset(changes: Partial<DataAsset>): DataAsset {
  return {
    provider: 'capital', key: 'US100', ref: 'capital/US100', id: null, uic: null, asset_type: 'INDICES', symbol: 'US100',
    description: 'US Tech 100', currency: 'USD', role: 'underlying', indice: 'us100', underlying_uic: null, direction: null,
    barrier: null, issuer: null, first_t: null, last_t: null, last_bid: null, last_ask: null, status: 'recording', ...changes,
  }
}

const ASSETS: DataAsset[] = [
  asset({}),
  asset({ provider: 'dukascopy', key: 'us100', ref: 'dukascopy/us100', description: 'US Tech 100 (Dukascopy)', status: 'downloaded' }),
  asset({ provider: 'saxo', key: '1', ref: 'saxo/1', id: 1, description: 'NASDAQ 100' }),
  // A turbo: not something a strategy reads.
  asset({ provider: 'saxo', key: '5', ref: 'saxo/5', id: 5, role: 'turbo', description: 'NASDAQ 100 Turbo Short 25900 SG' }),
]

const BREAKDOWNS: BacktestBreakdowns = {
  trades: 3,
  groups: {
    hour: [], weekday: [], direction: [], exit: [], confidence: [], holding: [], turbo_price: [], issuer: [],
    weekday_hour: [
      { weekday: 2, hour: 9, trade_count: 2, win_count: 1, loss_count: 1, win_rate: 50, profit_loss: 5, average_percent: 0.5, average_best_percent: 1 },
      { weekday: 3, hour: 15, trade_count: 1, win_count: 0, loss_count: 1, win_rate: 0, profit_loss: -2, average_percent: -0.4, average_best_percent: 0.2 },
    ],
  },
  given_back: { average_given_back: null, turned_negative_count: 0, turned_negative_percent: null },
}

const utc = (iso: string) => Date.parse(iso) / 1000

/** Bars of an instrument on 14 October from 08:40 to 09:20 in Paris, `interval` seconds apart. */
function bars(first: number, interval: number): PriceBarRow[] {
  const rows: PriceBarRow[] = []
  for (let t = utc('2026-10-14T06:40:00Z'); t < utc('2026-10-14T07:20:00Z'); t += interval) {
    const bid = first + ((t / interval) % 7) * 0.01
    rows.push([t, bid, bid + 0.02, bid - 0.02, bid + 0.01, bid + 0.05, bid + 0.07, bid + 0.03, bid + 0.06, 3])
  }
  return rows
}

/** The day's minute bars as the script ran on them: [open ms, open, high, low, close, volume, close ms]. */
function windowBars(): BacktestDayIndicator['bars'] {
  return bars(24850, 60).map(([t, open, high, low, close]) => [t * 1000, open, high, low, close, 3, (t + 60) * 1000])
}

function indicatorOf(found: BacktestRun): BacktestDayIndicator {
  return {
    kind: 'pine',
    script: { id: '8c2df05570d5', version: 1, name: 'EMA cross', source: SOURCE },
    libraries: [],
    inputs: found.request.source.kind === 'pine' ? found.request.source.rule.inputs : [],
    inputs_version: 1,
    chart: found.request.chart,
    ticker: 'CAPITAL_US100',
    timeframe: '1',
    decimals: 2,
    window: { begin: '2026-10-13T21:15:00Z', end: '2026-10-14T21:15:00Z', anchor: '2026-10-12T21:15:00Z' },
    history_days: 1,
    restart_time: '21:15',
    bars: windowBars(),
    exact: true,
    notes: [],
  }
}

/** What the day's indicator route answers instead, for a run: a refusal of the server; or changed. */
let refusedIndicator: Record<string, string> = {}
let indicatorChanges: Partial<BacktestDayIndicator> = {}

let runs: Record<string, BacktestRun> = {}
let research = {
  enabled: false, keep_days: 30, state: 'off', exporting: null, days: 0, first: null, last: null, bytes: 0, error: null,
  location: 'research/days', limits: { keep_days: 365 },
}
let sent: { method: string; path: string; body: unknown }[] = []
let sweeps: Record<string, BacktestSweep> = {}
let edges: Record<string, BacktestEdge> = {}
let reconciliations: Record<string, BacktestReconciliation> = {}
let options: BacktestOptions = OPTIONS
let assets: DataAsset[] = ASSETS
/** Where the runs made again on today's code stand, as the list says it. */
let remaking: BacktestRemaking | null = null
// A nightly run the next one replaced: its old address names its configuration.
const REPLACED_ID = '20261019-213000-eeeeee'
// The configurations the server groups the runs into, and each one's page.
let configurations: BacktestConfiguration[] = []
let configurationPages: Record<string, BacktestConfigurationPage> = {}
const MEASURE: BacktestTurboMeasure = {
  made_at: '2026-10-20T01:00:00Z',
  underlying: { provider: 'dukascopy', key: 'us100', side: 'bid' },
  indice: 'us100',
  days: 6,
  first: '2026-10-13',
  last: '2026-10-20',
  few_days: false,
  directions: {
    long: { factor: 0.0086, offset: -2, spacing: 50, turbos: 40, bars: 9000, r2: 0.998, error_eur: 0.02, error_percent: 1.2 },
    short: { factor: 0.0085, offset: 2, spacing: 50, turbos: 38, bars: 8800, r2: 0.997, error_eur: 0.03, error_percent: 1.4 },
  },
  quoting: { first_minute: 480, last_minute: 1320 },
  issuer: 'SG',
}
let turboModel: BacktestTurboModel = { state: 'idle', error: null, asked: null, finished_at: null, measure: null, underlying: 'dukascopy/us100', max_days: 92 }
const STRESS_ID = '20261020-010000-dddddd'
const CHECK_ID = '20261020-020000-eeeeee'
const MODEL_CHECK = {
  recorded_trades: 34, modelled_trades: 41, paired: 31, mean_difference_percent: 0.42, median_absolute_difference_percent: 0.9,
  correlation: 0.91, same_exit_percent: 84, median_entry_price: { recorded: 5.04, modelled: 5.11 },
  recorded_total_percent: -67.42, modelled_total_percent: -66.43,
}

const AGENT_ON = {
  enabled: true, model: 'claude-opus-5-5', model_label: 'Claude Opus 5.5', effort: 'high', key: true, pause: null, started: true,
  month: { month: '2026-10', spent_usd: 1, budget_usd: 50 }, under_way: [], conversations: 0,
  limits: { tool_calls: 60, backtests: 8, request_usd: 5, running: 2 }, efforts: ['low', 'medium', 'high'], luxalgo: true,
  tasks: { usd: 20, backtests: 40, hours: 12 }, models: [],
}

function serve() {
  sent = []
  const json = (body: unknown, status = 200) =>
    new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init: RequestInit = {}) => {
      const method = init.method ?? 'GET'
      const url = new URL(path, 'http://admin.test')
      const body = typeof init.body === 'string' ? JSON.parse(init.body)
        : init.body instanceof FormData ? { file: (init.body.get('file') as File | null)?.name } : undefined
      sent.push({ method, path: `${url.pathname}${url.search}`, body })
      const route = url.pathname
      // The AI agent, asked about a day from its page: on, with nothing asked yet.
      if (route === '/api/agent') return json(AGENT_ON)
      if (route === '/api/agent/conversations' && method === 'GET') return json({ items: [] })
      if (route === '/api/agent/files' && method === 'POST') {
        return json({ kind: 'file', id: 'f0123456789', name: (body as { file: string }).file, type: 'image', media_type: 'image/png',
          size: 2048, masked: 0 }, 201)
      }
      if (route === '/api/backtests' && method === 'GET') {
        return json({ items: Object.values(runs).map(({ request: _r, settings: _s, summary: _m, progress: _p, lines: _l, ...listed }) => listed), storage: { runs: { count: 2, bytes: 52_000 }, former: { count: 7, bytes: 3_400_000 } }, remaking })
      }
      if (route === '/api/backtests/configurations' && method === 'GET') {
        return json({ items: configurations, day: '2026-10-20', market_open: false, most_days: 365, telegram: true })
      }
      const configurationRoute = /^\/api\/backtests\/configurations\/([0-9a-f]{12})(\/extend)?$/.exec(route)
      if (configurationRoute) {
        const page = configurationPages[configurationRoute[1]]
        if (!page) return json({ detail: 'No such configuration' }, 404)
        if (method === 'PATCH') {
          const change = body as BacktestConfigurationChange
          const shown = page.configuration
          const nightly = change.nightly && shown.nightly
            ? { ...shown.nightly, ...change.nightly, since: change.nightly.on ? '2026-10-20T08:00:00Z' : shown.nightly.since }
            : shown.nightly
          const name = change.name === undefined ? shown.name : (change.name ?? 'Smoke EMA cross')
          configurationPages[configurationRoute[1]] = { ...page, configuration: { ...shown, name, named: Boolean(change.name), nightly } }
        }
        if (method === 'POST' && configurationRoute[2]) {
          const shown = page.configuration
          configurationPages[configurationRoute[1]] = {
            ...page,
            configuration: {
              ...shown,
              runs: [configurationRun({ id: '20261020-080000-dddddd', to: '2026-10-20', state: 'queued', nightly: true }), ...shown.runs],
              nightly: shown.nightly && {
                ...shown.nightly,
                last: { day: '2026-10-20', run: '20261020-080000-dddddd', asked_at: '2026-10-20T08:00:00Z', state: 'queued', error: null,
                  seconds: null, by_hand: true },
                next: { ...shown.nightly.next, waits: 'under_way' },
              },
            },
          }
          return json(configurationPages[configurationRoute[1]], 202)
        }
        return json(configurationPages[configurationRoute[1]])
      }
      if (route === '/api/backtests/remake') {
        if (method === 'GET') return json({ runs: 1, claude: 0, seconds: 300 })
        if (method === 'POST') {
          remaking = { asked_at: '2026-10-31T10:00:00Z', total: 1, waiting: 1, under_way: [], made: 0, failed: [], stopped: 0 }
          return json({ remaking }, 202)
        }
        remaking = null
        return json({ remaking })
      }
      if (route === '/api/backtests' && method === 'POST') return json(run({ id: '20261019-230000-cccccc', status: { state: 'queued' } }), 202)
      if (route === '/api/backtests/options') return json(options)
      if (route === '/api/backtests/execution') {
        const spread = (median: number, count: number) => ({ median, p90: median * 1.5, count })
        return json({
          from: '2026-07-21', to: '2026-10-20', signals: 30, orders: 60, requests: 62,
          signal_delay_seconds: { from_signal: spread(2.6, 30), from_receipt: spread(0.6, 30) }, order_seconds: spread(0.4, 60),
          slippage: { buy: { ...spread(0.01, 30), median_ticks: 1 }, sell: { ...spread(0, 30), median_ticks: 0 }, all: { ...spread(0.005, 60), median_ticks: 0.5 } },
          refusals: { share_percent: 3.2, by_hour: [], codes: {} }, suggested: { signal_delay_seconds: 2.6, order_seconds: 0.4, slippage: 0.005 }, least: 10,
        })
      }
      if (route === '/api/backtests/turbo-model') {
        if (method === 'POST') turboModel = { ...turboModel, state: 'running', asked: body as { from: string; to: string } }
        return json(turboModel, method === 'POST' ? 202 : 200)
      }
      if (route === '/api/backtests/former' && method === 'DELETE') return json({ removed: 7 })
      if (route === '/api/backtests/remove' && method === 'POST') {
        const { ids } = body as { ids: string[] }
        runs = Object.fromEntries(Object.entries(runs).filter(([id]) => !ids.includes(id)))
        return json({ removed: ids, kept: [] })
      }
      if (route === '/api/backtests/favourites' && method === 'POST') {
        const { ids, favourite } = body as { ids: string[]; favourite: boolean }
        for (const id of ids) runs = { ...runs, [id]: { ...runs[id], favourite } }
        return json({ changed: ids, kept: [] })
      }
      if (route === '/api/research/experiments') return json({ experiments: [], lockbox: null })
      if (route === '/api/backtests/research') {
        if (method === 'PUT') research = { ...research, ...(body as object), state: 'waiting_for_close' }
        return json(research)
      }
      if (route === '/api/backtests/coverage') {
        return json({
          database: true,
          timezone: 'Europe/Paris',
          days: ['2026-10-14', '2026-10-15', '2026-10-16'].map((entry) => ({
            day: entry, turbos: { long: 3, short: 3 }, first: null, last: null, recorded_minutes: 831, asset_bars: 5000, signals: null,
          })),
        })
      }
      const match = /^\/api\/backtests\/([^/]+)(?:\/(.+))?$/.exec(route)
      if (match) {
        const found = runs[match[1]]
        if (!found && match[1] === REPLACED_ID) {
          return json({ detail: 'No such backtest', replaced: { configuration: CONFIGURATION_ID, name: 'Kernel room', to: '2026-10-19' } }, 404)
        }
        if (!found) return json({ detail: 'No such backtest' }, 404)
        const day14 = url.searchParams.get('day')
        switch (match[2]) {
          case undefined:
            return json(found)
          case 'days':
            return json({ items: [day(), day({ day: '2026-10-15', day_percent: 1.7 }), day({ day: '2026-10-16', status: 'no_recorded_turbos', trades: 0, recorded: null })] })
          case 'trades':
            return json({ items: day14 === null || day14 === '2026-10-14' ? made : [] })
          case 'projection':
            return json({ usable: false, why_not: '2 days to draw from: 5 at least are needed, and many more to believe it', run_id: match[1] })
          case 'signals':
            return json({
              items: [
                signal(),
                signal({ id: 13, action: 'long', fate: 'refused', rule: 'day_profit', reason: 'Day profit above 1.25%', trade_id: null, candidates: null, bar_time: '2026-10-14T07:10:00Z' }),
              ],
            })
          case 'baseline':
            return json({ repetitions: 20, seed: 1, entries: 113, hours: [0, 1439], totals: [1, 2, 6], trades: [3, 4, 3], histogram: [] })
          case 'breakdowns':
            return json(BREAKDOWNS)
          case 'sweep':
            return sweeps[match[1]] ? json(sweeps[match[1]]) : json({ detail: 'Not a finished sweep' }, 409)
          case 'edge':
            return json(edges[match[1]] ?? {})
          case 'reconciliation':
            return json(reconciliations[match[1]] ?? {})
          case 'stress':
            return json(run({ id: STRESS_ID, kind: 'sweep', name: `Stress: ${found.name}`, stress_of: found.id, status: { state: 'queued' } }), 202)
          case 'model-check':
            return json(run({ id: CHECK_ID, name: `Model check: ${found.name}`, model_check_of: found.id, turbos: 'modelled', status: { state: 'queued' } }), 202)
          case 'days/2026-10-14/indicator':
            if (refusedIndicator[found.id]) return json({ detail: refusedIndicator[found.id] }, 409)
            return found.request.source.kind === 'journal'
              ? json({ detail: "TradingView's alerts made this run's signals: no script of WATA to draw" }, 409)
              : json({ ...indicatorOf(found), ...indicatorChanges })
          default:
            if (method === 'POST' && /^cells\/\d+\/run$/.test(match[2] ?? '')) return json({ detail: 'Not made in this test' }, 409)
            return json({ detail: `Not served: ${route}` }, 404)
        }
      }
      if (route === '/api/ta/scripts') return json({ items: [SCRIPT, OTHER] })
      const version = /^\/api\/ta\/scripts\/([0-9a-f]+)\/versions\/(\d+)$/.exec(route)
      if (version) return json({ ...SCRIPT.versions[0], number: Number(version[2]), source: SOURCE })
      if (route === '/api/ta/rules') {
        return json({ revision: 'r1', rules: [RULE], indices: ['us100'], instruments: [{ epic: 'US100', label: 'us100' }], engine_history_days: 1, engine_restart_time: '21:15' })
      }
      if (route === '/api/data/assets') {
        return json({ timezone: 'Europe/Paris', seen: 'all', items: assets, truncated: false, max: 3000, saxo_error: null })
      }
      const bar = /^\/api\/data\/assets\/(capital|saxo|dukascopy)\/([^/]+)\/bars$/.exec(route)
      if (bar) {
        const interval = Number(url.searchParams.get('interval'))
        const instrument = ASSETS.find((entry) => entry.ref === `${bar[1]}/${bar[2]}`)
        return json({
          instrument, from: url.searchParams.get('from'), to: url.searchParams.get('to'), timezone: 'Europe/Paris', interval, columns: [],
          bars: bars(bar[1] === 'saxo' ? 10.4 : 24850, interval),
        })
      }
      return json({ detail: `Not served in this test: ${method} ${route}` }, 404)
    }),
  )
}

function Address() {
  const location = useLocation()
  return <output aria-label="address">{location.pathname + location.search}</output>
}

function renderAt(address: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const page = (element: React.ReactNode) => (
    <WithTrail>
      {element}
      <Address />
    </WithTrail>
  )
  const router = createMemoryRouter(
    [
      { path: '/backtests', element: page(<BacktestsPage />) },
      { path: '/backtests/new', element: page(<NewBacktestPage />) },
      { path: '/backtests/compare', element: page(<ComparePage />) },
      { path: '/backtests/experiments', element: page(<ExperimentsPage />) },
      { path: '/backtests/configurations/:configId', element: page(<ConfigurationPage />) },
      { path: '/backtests/:runId', element: page(<RunPage />) },
      { path: '/backtests/:runId/days/:day', element: page(<DayPage />) },
    ],
    { initialEntries: [address] },
  )
  render(
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <ToastProvider>
          <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
            <PendingRemovalsProvider duration={undoMs}>
              <RouterProvider router={router} />
            </PendingRemovalsProvider>
          </AuthContext.Provider>
        </ToastProvider>
      </ThemeProvider>
    </QueryClientProvider>,
  )
  return router
}

const address = () => screen.getByRole('status', { name: 'address' }).textContent

/** How long a removal waits for its Undo here: short, unless a test undoes it. */
let undoMs = 50

/** The links to a run in use: of one that leaves a list, the row fades for a moment as the others close up, out of reach. */
const linksTo = (name: string) => screen.queryAllByRole('link', { name }).filter((link) => !link.closest('[inert]'))

const removals = () => sent.filter((request) => request.method === 'POST' && request.path === '/api/backtests/remove')
const favourings = () => sent.filter((request) => request.method === 'POST' && request.path === '/api/backtests/favourites').map((request) => request.body)

let made: BacktestTrade[]

beforeEach(() => {
  made = [trade()]
  undoMs = 50
  resetCharts()
  resetVela()
  refusedIndicator = {}
  indicatorChanges = {}
  sweeps = {}
  edges = {}
  reconciliations = {}
  options = OPTIONS
  assets = ASSETS
  remaking = null
  configurations = [
    configuration({
      id: CONFIGURATION_ID, name: 'Kernel room', named: true, count: 2,
      runs: [
        configurationRun({ id: '20261020-213000-cccccc', from: '2026-10-14', to: '2026-10-20', nightly: true, seconds: 410 }),
        configurationRun(),
      ],
      nightly: {
        on: true, from: '2026-10-14', since: '2026-10-19T08:00:00Z', telegram: false, most_days: 365, last: null, up_to_date: true,
        next: { day: '2026-10-21', from: '2026-10-14', to: '2026-10-21', waits: 'market' },
      },
    }),
    configuration({ id: 'ba9876543210', name: 'Stop at 10', distinct: [{ name: 'stoploss_percent', value: -10 }],
      latest: listedRun({ id: '20261019-210000-bbbbbb', name: 'Stop at 10', configuration: 'ba9876543210' }),
      runs: [configurationRun({ id: '20261019-210000-bbbbbb', name: 'Stop at 10' })], removable: ['20261019-210000-bbbbbb'] }),
  ]
  configurationPages = { [CONFIGURATION_ID]: configurationPage({ configuration: configurations[0] }) }
  turboModel = { ...turboModel, state: 'idle', asked: null, measure: null }
  research = { ...research, enabled: false, keep_days: 30, state: 'off' }
  runs = {
    [RUN_ID]: run(),
    '20261019-210000-bbbbbb': run({
      id: '20261019-210000-bbbbbb',
      name: 'Stop at 10',
      changes: { stoploss_percent: -10 },
      settings: { settings: { ...SETTINGS, stoploss_percent: -10 }, changed: { stoploss_percent: -10 }, live_before: { stoploss_percent: -15 } },
    }),
  }
  serve()
})
afterEach(() => {
  vi.unstubAllGlobals()
})

describe('the configurations of the backtests', () => {
  it('lists each configuration with its latest result, opening on its runs and leading to its page', async () => {
    const user = userEvent.setup()
    renderAt('/backtests')

    const table = await screen.findByRole('table')
    const row = within(table).getByRole('link', { name: 'Kernel room' }).closest('tr')!
    expect(row).toHaveTextContent('Each evening')
    expect(within(table).getByRole('link', { name: 'Kernel room' })).toHaveAttribute('href', `/backtests/configurations/${CONFIGURATION_ID}`)
    // Set apart from the configurations of its strategy by what differs.
    expect(within(table).getByText(/stoploss percent -10/)).toBeInTheDocument()

    await user.click(within(row).getByText('2'))
    const opened = await screen.findByRole('link', { name: 'Open the configuration' })
    expect(opened).toHaveAttribute('href', `/backtests/configurations/${CONFIGURATION_ID}`)
    expect(screen.getByText('Nightly')).toBeInTheDocument()
    expect(screen.getAllByRole('link', { name: /^19 Oct|^20 Oct/ }).map((link) => link.getAttribute('href'))).toContain('/backtests/20261020-213000-cccccc')
  })

  it('narrows them to those made again each evening, and leads to every run with the same narrowing', async () => {
    const user = userEvent.setup()
    renderAt('/backtests')

    await screen.findByRole('link', { name: 'Stop at 10' })
    const narrow = screen.getByRole('group', { name: 'Narrow the list' })
    await user.selectOptions(within(narrow).getByRole('combobox', { name: 'Each evening' }), 'on')

    expect(address()).toBe('/backtests?nightly=on')
    expect(screen.queryByRole('link', { name: 'Stop at 10' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Kernel room' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Every run' })).toHaveAttribute('href', '/backtests?nightly=on&view=runs')
    expect(within(narrow).getByRole('link', { name: 'Clear filters' })).toHaveAttribute('href', '/backtests')
  })

  it("removes the chosen configurations' runs with an Undo", async () => {
    const user = userEvent.setup()
    renderAt('/backtests')

    const table = await screen.findByRole('table')
    const row = within(table).getByRole('link', { name: 'Stop at 10' }).closest('tr')!
    await user.click(within(row).getByRole('checkbox'))
    await user.click(await screen.findByRole('button', { name: 'Remove 1 run' }))

    await waitFor(() => expect(removals().map((request) => request.body)).toEqual([{ ids: ['20261019-210000-bbbbbb'] }]))
  })
})

describe('a configuration’s page', () => {
  const here = `/backtests/configurations/${CONFIGURATION_ID}`

  it('shows its latest result, its nightly re-run and every run, and brings it up to date', async () => {
    const user = userEvent.setup()
    const shown = configurations[0]
    configurationPages[CONFIGURATION_ID] = configurationPage({
      configuration: { ...shown, nightly: { ...shown.nightly!, up_to_date: false, next: { ...shown.nightly!.next, waits: null } } },
      history: [{ run: '20261019-213000-eeeeee', name: 'Kernel room', made_at: '2026-10-19T21:30:00Z', from: '2026-10-14', to: '2026-10-19',
        days: 4, trades: 6, total_percent: 3.2, profit_loss: 32, beaten: 91, worst_drawdown: -1.1, win_rate: 66, seconds: 400, version: '0.94.0',
        by_hand: false }],
    })
    renderAt(here)

    expect(await screen.findByRole('heading', { name: 'Kernel room', level: 1 })).toBeInTheDocument()
    expect(screen.getByText(/^Made again after each trading day, from 14 Oct 2026/)).toBeInTheDocument()
    expect(screen.getByText('Next: 14 Oct to 21 Oct, in a few minutes.')).toBeInTheDocument()
    expect(await screen.findByText('All days')).toBeInTheDocument()
    expect(screen.queryByText('All days, on the account')).not.toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Nightly results' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open the run' })).toHaveAttribute('href', `/backtests/${RUN_ID}`)
    expect(screen.getAllByRole('link', { name: /19 Oct/ }).map((link) => link.getAttribute('href'))).toContain('/backtests/20261020-213000-cccccc')

    await user.click(screen.getByRole('button', { name: 'Bring it up to date' }))

    await waitFor(() => expect(sent.some((request) => request.method === 'POST' && request.path === `${here.replace('/backtests', '/api/backtests')}/extend`)).toBe(true))
    expect(await screen.findByText('Its run to 20 Oct is being made.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Bring it up to date' })).toBeDisabled()
  })

  it('switches its nightly re-run on from its dialog, from a day and said on Telegram', async () => {
    const user = userEvent.setup()
    const shown = configuration({ id: CONFIGURATION_ID, name: 'Kernel room' })
    configurationPages[CONFIGURATION_ID] = configurationPage({ configuration: shown })
    renderAt(here)

    await user.click(await screen.findByRole('button', { name: 'Switch on' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('checkbox', { name: 'Make it again after each trading day' }))
    await user.click(within(dialog).getByRole('checkbox', { name: 'Tell me on Telegram once each nightly run ends' }))
    expect(within(dialog).getByText(/^Its next run: 14 Oct 2026 to 20 Oct 2026, 7 days/)).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: 'Save' }))

    await waitFor(() =>
      expect(sent.find((request) => request.method === 'PATCH')?.body).toEqual({ nightly: { on: true, from: '2026-10-14', telegram: true } }),
    )
    expect(await screen.findByText(/^Made again after each trading day, from 14 Oct 2026/)).toBeInTheDocument()
  })

  it('cannot say on Telegram without a bot', async () => {
    const user = userEvent.setup()
    configurationPages[CONFIGURATION_ID] = configurationPage({ configuration: configuration({ id: CONFIGURATION_ID }), telegram: false })
    renderAt(here)

    await user.click(await screen.findByRole('button', { name: 'Switch on' }))
    expect(within(await screen.findByRole('dialog')).getByRole('checkbox', { name: 'Tell me on Telegram once each nightly run ends' })).toBeDisabled()
  })

  it('is renamed in place', async () => {
    const user = userEvent.setup()
    renderAt(here)

    await user.click(await screen.findByRole('button', { name: /edit the name of the configuration/ }))
    const field = screen.getByRole('textbox', { name: 'Name of the configuration' })
    await user.clear(field)
    await user.type(field, 'Kernel with room{Enter}')

    await waitFor(() => expect(sent.find((request) => request.method === 'PATCH')?.body).toEqual({ name: 'Kernel with room' }))
  })

  it('lets go of its older runs at once, with an Undo that brings them back', async () => {
    undoMs = 10_000
    const user = userEvent.setup()
    const older = configurationRun({ id: '20261018-210000-aaaaaa', created_at: '2026-10-18T19:00:00Z' })
    configurationPages[CONFIGURATION_ID] = configurationPage({ configuration: { ...configurations[0], runs: [...configurations[0].runs, older], count: 3 } })
    renderAt(here)

    const part = (await screen.findByRole('heading', { name: 'Runs (3)' })).closest('section') as HTMLElement
    const lines = () => within(part).getAllByRole('listitem').filter((line) => !line.closest('[inert]'))
    expect(lines()).toHaveLength(3)
    await user.click(within(part).getByRole('button', { name: 'Remove the 1 older run' }))

    expect(lines()).toHaveLength(2)
    expect(screen.getByRole('heading', { name: 'Runs (2)' })).toBeInTheDocument()
    expect(within(part).queryByRole('button', { name: /older run/ })).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Undo' }))

    await waitFor(() => expect(lines()).toHaveLength(3))
    expect(lines()[2]).toHaveAttribute('data-landed')
    expect(removals()).toEqual([])
  })

  it('says none is there once its runs are gone', async () => {
    renderAt('/backtests/configurations/ffffffffffff')

    expect(await screen.findByRole('heading', { name: 'No such configuration' })).toBeInTheDocument()
  })

  it('is named on the page of each of its runs, which leads to it', async () => {
    runs = { ...runs, [RUN_ID]: run({ configuration: CONFIGURATION_ID }) }
    renderAt(`/backtests/${RUN_ID}`)

    const line = await screen.findByText(/^Of the configuration/)
    expect(within(line).getByRole('link', { name: 'Kernel room' })).toHaveAttribute('href', here)
    expect(line).toHaveTextContent('(2 runs), made again each evening.')
  })

  it('is where the old address of a nightly run replaced since leads', async () => {
    renderAt(`/backtests/${REPLACED_ID}`)

    expect(await screen.findByRole('heading', { name: 'Replaced by a newer nightly run' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Kernel room/ })).toHaveAttribute('href', here)
  })
})

describe('the list of backtests', () => {
  it('lists each run with what it ran and what it made, and compares two of them', async () => {
    const user = userEvent.setup()
    renderAt('/backtests?view=runs')

    expect(await screen.findByRole('link', { name: 'Smoke EMA cross' })).toHaveAttribute('href', `/backtests/${RUN_ID}`)
    expect(screen.getAllByText('EMA cross v1 · Capital.com US100 · 1 min')).toHaveLength(2)
    expect(screen.getAllByText('too few to conclude')).toHaveLength(2)
    expect(screen.getByText('2 runs take 52.0 kB on disk.')).toBeInTheDocument()

    // The basket comes with a first run chosen. Nowhere to go before two are; then a link, which can be opened in another tab.
    expect(screen.queryByRole('toolbar', { name: 'Bulk actions toolbar' })).not.toBeInTheDocument()
    await user.click(screen.getByRole('checkbox', { name: 'Select Smoke EMA cross' }))
    const basket = within(await screen.findByRole('toolbar', { name: 'Bulk actions toolbar' }))
    expect(basket.getByText('run selected')).toBeInTheDocument()
    expect(basket.getByRole('button', { name: 'Compare' })).toBeDisabled()
    await user.click(screen.getByRole('checkbox', { name: 'Select Stop at 10' }))
    expect(basket.getByText('runs selected')).toBeInTheDocument()
    expect(basket.getByRole('link', { name: 'Compare 2' })).toHaveAttribute('href', `/backtests/compare?runs=${RUN_ID},20261019-210000-bbbbbb`)
    expect(screen.getByRole('link', { name: 'New backtest' })).toHaveAttribute('href', '/backtests/new')
    await user.click(basket.getByRole('link', { name: 'Compare 2' }))
    expect(address()).toBe(`/backtests/compare?runs=${RUN_ID},20261019-210000-bbbbbb`)
  })

  it('selects every run that can be, empties the selection, and removes what is selected once asked', async () => {
    const user = userEvent.setup()
    runs = { ...runs, '20261019-220000-dddddd': run({ id: '20261019-220000-dddddd', name: 'Still running', status: { state: 'running' } }) }
    renderAt('/backtests?view=runs')

    // A run that waits or runs can neither be compared nor removed: no box.
    expect(await screen.findByRole('link', { name: 'Still running' })).toBeInTheDocument()
    expect(screen.queryByRole('checkbox', { name: 'Select Still running' })).not.toBeInTheDocument()
    await user.click(screen.getByRole('checkbox', { name: 'Select Stop at 10' }))
    const basket = within(await screen.findByRole('toolbar', { name: 'Bulk actions toolbar' }))
    await user.click(basket.getByRole('button', { name: 'All (2)' }))
    expect(screen.getByRole('checkbox', { name: 'Select Smoke EMA cross' })).toBeChecked()
    expect(basket.getByRole('button', { name: 'Select none' })).toBeInTheDocument()
    await user.click(basket.getByRole('button', { name: 'Select none' }))
    await waitFor(() => expect(screen.queryByRole('toolbar', { name: 'Bulk actions toolbar' })).not.toBeInTheDocument())
    expect(screen.getByRole('checkbox', { name: 'Select Stop at 10' })).not.toBeChecked()

    // No question first: gone from the list at once, with an Undo, then deleted.
    await user.click(screen.getByRole('checkbox', { name: 'Select Stop at 10' }))
    await user.click(within(await screen.findByRole('toolbar', { name: 'Bulk actions toolbar' })).getByRole('button', { name: 'Remove 1' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByText('“Stop at 10” removed')).toBeInTheDocument()
    expect(linksTo('Stop at 10')).toEqual([])
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Stop at 10' })).not.toBeInTheDocument())
    await waitFor(() => expect(removals().map((request) => request.body)).toEqual([{ ids: ['20261019-210000-bbbbbb'] }]))
  })

  it('keeps what is removed when its Undo is pressed in time, and deletes nothing', async () => {
    undoMs = 10_000
    const user = userEvent.setup()
    renderAt('/backtests?view=runs')

    await user.click(await screen.findByRole('checkbox', { name: 'Select Stop at 10' }))
    await user.click(within(await screen.findByRole('toolbar', { name: 'Bulk actions toolbar' })).getByRole('button', { name: 'Remove 1' }))
    expect(linksTo('Stop at 10')).toEqual([])
    await user.click(screen.getByRole('button', { name: 'Undo' }))

    // Back in its place, marked for a moment.
    await waitFor(() => expect(linksTo('Stop at 10')).toHaveLength(1))
    expect(linksTo('Stop at 10')[0].closest('tr')).toHaveAttribute('data-landed')
    expect(screen.getByText('Restored successfully')).toBeInTheDocument()
    expect(removals()).toEqual([])
  })

  it('puts a run among the favourites from its star, several from the selection, and narrows the list to them', async () => {
    const user = userEvent.setup()
    renderAt('/backtests?view=runs')

    // One from its row: its star is pressed at once.
    await user.click(await screen.findByRole('button', { name: 'Add “Stop at 10” to favourites' }))
    expect(screen.getByRole('button', { name: 'Remove “Stop at 10” from favourites' })).toHaveAttribute('aria-pressed', 'true')
    expect(favourings()).toEqual([{ ids: ['20261019-210000-bbbbbb'], favourite: true }])

    // Several from the selection: added while one of them is not in, taken out once all are.
    await user.click(screen.getByRole('checkbox', { name: 'Select Stop at 10' }))
    await user.click(screen.getByRole('checkbox', { name: 'Select Smoke EMA cross' }))
    const basket = within(await screen.findByRole('toolbar', { name: 'Bulk actions toolbar' }))
    await user.click(basket.getByRole('button', { name: 'Add 2 to favourites' }))
    expect(favourings().at(-1)).toEqual({ ids: expect.arrayContaining([RUN_ID, '20261019-210000-bbbbbb']), favourite: true })
    expect(await basket.findByRole('button', { name: 'Remove 2 from favourites' })).toBeInTheDocument()

    // The list narrowed to them, in its address.
    await user.click(screen.getByRole('button', { name: 'Remove “Smoke EMA cross” from favourites' }))
    const narrow = screen.getByRole('group', { name: 'Narrow the list' })
    await user.selectOptions(within(narrow).getByRole('combobox', { name: 'Favourites' }), 'yes')
    expect(address()).toBe('/backtests?view=runs&favourite=yes')
    expect(await screen.findByRole('link', { name: 'Stop at 10' })).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Smoke EMA cross' })).not.toBeInTheDocument())
  })

  it('narrows the list as its address says, and keeps what is chosen in the address', async () => {
    const user = userEvent.setup()
    runs = { ...runs, [RUN_ID]: run({ made_by: 'claude', experiment: '1a2b3c' }) }
    renderAt('/backtests?view=runs&by=claude')

    expect(await screen.findByRole('link', { name: 'Smoke EMA cross' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Stop at 10' })).not.toBeInTheDocument()
    const narrow = screen.getByRole('group', { name: 'Narrow the list' })
    expect(within(narrow).getByRole('combobox', { name: 'Made by' })).toHaveValue('claude')

    await user.selectOptions(within(narrow).getByRole('combobox', { name: 'Made by' }), 'me')
    expect(address()).toBe('/backtests?view=runs&by=me')
    expect(await screen.findByRole('link', { name: 'Stop at 10' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Smoke EMA cross' })).not.toBeInTheDocument()
    // Every run again: a link to the list whole.
    expect(within(narrow).getByRole('link', { name: 'Clear filters' })).toHaveAttribute('href', '/backtests?view=runs')
  })

  it('folds the failed attempts of a run under it, and removes them when asked', async () => {
    const user = userEvent.setup()
    const attempt = (id: string) =>
      run({ id, status: { state: 'failed', created_at: '2026-10-19T20:30:00Z', error: 'Traceback\nThe backtest failed: stopped by the kernel' }, summary: null, headline: null })
    runs = { ...runs, '20261019-203000-cccc01': attempt('20261019-203000-cccc01'), '20261019-202000-cccc02': attempt('20261019-202000-cccc02') }
    renderAt('/backtests?view=runs')

    const row = (await screen.findByRole('link', { name: 'Smoke EMA cross' })).closest('tr') as HTMLElement
    expect(within(row).getByText('2 earlier failed attempts')).toBeInTheDocument()
    expect(within(row).getAllByText('The backtest failed: stopped by the kernel')).toHaveLength(2)
    await user.click(within(row).getByText('2 earlier failed attempts'))
    await user.click(within(row).getByRole('button', { name: 'Remove them' }))

    expect(screen.getByText('2 backtests removed')).toBeInTheDocument()
    await waitFor(() => expect(removals().map((request) => request.body)).toEqual([
      { ids: ['20261019-203000-cccc01', '20261019-202000-cccc02'] },
    ]))
  })

  it('says in a column whether each run can be believed, and narrows the list to a verdict', async () => {
    const user = userEvent.setup()
    // As the server lists it: the figures its checks read (3 trades over 3 days, each priced at a recorded quote,
    // 85% of 20 random runs beaten).
    runs = {
      ...runs,
      [RUN_ID]: run({ headline: { ...listedRun().headline!, days: 3, repetitions: 20, edge: null, rests_on: SUMMARY.rests_on } }),
    }
    renderAt('/backtests?view=runs')

    const row = (await screen.findByRole('link', { name: 'Smoke EMA cross' })).closest('tr') as HTMLElement
    expect(within(row).getByRole('link', { name: /Fails/ })).toHaveAttribute('href', `/backtests/${RUN_ID}#trust`)
    expect(within(row).getByText('2 of 6 checks')).toBeInTheDocument()
    // A run listed without the figures its checks read is not judged here.
    const other = screen.getByRole('link', { name: 'Stop at 10' }).closest('tr') as HTMLElement
    expect(within(other).queryByText(/of \d+ checks/)).toBeNull()

    const narrow = screen.getByRole('group', { name: 'Narrow the list' })
    await user.selectOptions(within(narrow).getByRole('combobox', { name: 'Verdict' }), 'fail')
    expect(address()).toBe('/backtests?view=runs&verdict=fail')
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Stop at 10' })).toBeNull())
    expect(screen.getByRole('link', { name: 'Smoke EMA cross' })).toBeInTheDocument()
  })

  it('narrows the list to a tag from a row, the tag kept among the filters', async () => {
    const user = userEvent.setup()
    runs = { ...runs, [RUN_ID]: run({ tags: ['ema', 'october'] }) }
    renderAt('/backtests?view=runs')

    await user.click(await screen.findByRole('link', { name: 'Only the runs tagged october' }))
    expect(address()).toBe('/backtests?view=runs&tag=october')
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Stop at 10' })).toBeNull())
    expect(within(screen.getByRole('group', { name: 'Narrow the list' })).getByRole('combobox', { name: 'Tag' })).toHaveValue('october')
  })

  it('offers to make the runs of older code again, follows them, and stops them when asked', async () => {
    const user = userEvent.setup()
    runs = { ...runs, [RUN_ID]: run({ stale: true }) }
    renderAt('/backtests?view=runs')

    expect(await screen.findByText(/1 run was made with older code than today’s: what it found may come\s+out otherwise now\./)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Make it again' }))
    const dialog = await screen.findByRole('dialog', { name: 'Make the runs made with older code again?' })
    expect(await within(dialog).findByText(/Each is made again with its own settings, script and signals: only the code differs\. Their last makes took 5 min together\./))
      .toBeInTheDocument()
    expect(within(dialog).getByText(/a run you ask for goes first\. Nothing trades\. The old runs\s+stay/)).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: 'Make it again' }))

    await waitFor(() => expect(sent.filter((request) => request.method === 'POST' && request.path === '/api/backtests/remake').map((request) => request.body))
      .toEqual([{ stale: true }]))
    expect(await screen.findByText(/Making 1 run again on today’s code: 0 made, 0 under way, 1 to go\./)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Stop' }))
    await waitFor(() => expect(sent.some((request) => request.method === 'DELETE' && request.path === '/api/backtests/remake')).toBe(true))
  })

  it('folds a run made again under the run that made it, with what it found, and removes it when asked', async () => {
    const user = userEvent.setup()
    const remadeId = '20261020-090000-aaaaaa'
    runs = {
      [remadeId]: run({ id: remadeId, remade_from: RUN_ID, status: { state: 'done', created_at: '2026-10-20T09:00:00Z' } }),
      [RUN_ID]: run({ remade_by: remadeId, stale: true, headline: { ...listedRun().headline!, total_percent: -2.5, trades: 7 } }),
    }
    renderAt('/backtests?view=runs')

    const row = (await screen.findByRole('link', { name: 'Smoke EMA cross' })).closest('tr') as HTMLElement
    expect(within(row).getByText('made again on today’s code')).toBeInTheDocument()
    // Nothing to make again: the old run is made again already.
    expect(screen.queryByRole('button', { name: 'Make it again' })).toBeNull()
    await user.click(within(row).getByText('The run before, made with older code'))
    expect(within(row).getByText('−2.50% in 7 trades')).toBeInTheDocument()
    await user.click(within(row).getByRole('button', { name: 'Remove it' }))
    await waitFor(() => expect(removals().map((request) => request.body)).toEqual([{ ids: [RUN_ID] }]))
  })

  it("marks Claude's runs, and leads to its experiments", async () => {
    const user = userEvent.setup()
    runs = { ...runs, [RUN_ID]: run({ made_by: 'claude', experiment: '1a2b3c' }) }
    renderAt('/backtests?view=runs')

    const claudes = (await screen.findByRole('link', { name: 'Smoke EMA cross' })).closest('tr') as HTMLElement
    const operators = screen.getByRole('link', { name: 'Stop at 10' }).closest('tr') as HTMLElement
    expect(within(claudes).getByText('Claude')).toBeInTheDocument()
    expect(within(operators).queryByText('Claude')).toBeNull()
    // Claude's runs alone, through the search.
    await user.type(screen.getByPlaceholderText('Search…'), 'Claude')
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Stop at 10' })).toBeNull())
    expect(screen.getByRole('link', { name: 'Smoke EMA cross' })).toBeInTheDocument()
    await user.clear(screen.getByPlaceholderText('Search…'))
    await user.click(screen.getByRole('link', { name: 'Experiments' }))
    expect(address()).toBe('/backtests/experiments')
    expect(await screen.findByText('No experiment yet')).toBeInTheDocument()
  })

  it('switches on the files written each night for a research machine', async () => {
    const user = userEvent.setup()
    renderAt('/backtests?view=runs')

    expect(await screen.findByText(/Each finished day can be written as files for a research machine/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Write them' }))

    expect(await screen.findByText(/Research files on: No day written yet; the last 30 are kept\. Days not written yet wait/)).toBeInTheDocument()
    expect(sent.find((request) => request.method === 'PUT' && request.path === '/api/backtests/research')?.body).toEqual({ enabled: true })
    await user.selectOptions(screen.getByRole('combobox', { name: 'Days of research files kept on the server' }), '90')
    await waitFor(() => expect(sent.filter((request) => request.method === 'PUT').at(-1)?.body).toEqual({ keep_days: 90 }))
  })

  it('measures the turbos made up from the index on the recorded days', async () => {
    const user = userEvent.setup()
    renderAt('/backtests?view=runs')

    expect(await screen.findByText(/^Not measured yet/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Measure them' }))

    const asked = sent.find((request) => request.method === 'POST' && request.path === '/api/backtests/turbo-model')?.body as { from: string; to: string }
    // The last thirty days.
    expect((Date.parse(asked.to) - Date.parse(asked.from)) / 86_400_000).toBe(29)
    expect(await screen.findByText(/^Measuring the turbos of/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Measure them' })).toBeDisabled()
  })

  it('measures them on days chosen in two clicks, not before the last one is picked', async () => {
    const user = userEvent.setup()
    renderAt('/backtests?view=runs')

    await screen.findByText(/^Not measured yet/)
    const field = screen.getByRole('button', { name: /^\d{1,2} \w{3} \d{4} – / })
    await user.click(field)
    const calendar = await screen.findByRole('dialog', { name: 'Choose date' })
    await user.click(within(calendar).getByRole('button', { name: / 10 / }))
    expect(field).toHaveTextContent(/^10 \w{3} \d{4} – …$/)
    expect(screen.getByRole('button', { name: 'Measure them' })).toBeDisabled()
    await user.click(within(calendar).getByRole('button', { name: / 20 / }))
    expect(field).toHaveTextContent(/^10 \w{3} \d{4} – 20 \w{3} \d{4}$/)

    await user.click(screen.getByRole('button', { name: 'Measure them' }))
    const asked = sent.find((request) => request.method === 'POST' && request.path === '/api/backtests/turbo-model')?.body as { from: string; to: string }
    expect(asked.from).toMatch(/-10$/)
    expect(asked.to).toMatch(/-20$/)
  })

  it('shows what the turbos were measured on and how well the model prices them', async () => {
    turboModel = { ...turboModel, state: 'done', measure: MEASURE }
    renderAt('/backtests?view=runs')

    const table = await screen.findByRole('table', { name: 'The measure of each direction' })
    expect(within(table).getByText('0.00860')).toBeInTheDocument()
    expect(within(table).getByText('€0.020 (1.2%)')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Measure them again' })).toBeEnabled()
  })

  it('removes what the former backtester left, once asked', async () => {
    const user = userEvent.setup()
    renderAt('/backtests?view=runs')

    expect(await screen.findByText(/The former backtester left 7 runs \(3.4 MB\)/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Remove them' }))
    const dialog = await screen.findByRole('dialog', { name: "Remove the former backtester's runs?" })
    await user.click(within(dialog).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(sent.some((request) => request.method === 'DELETE' && request.path === '/api/backtests/former')).toBe(true))
  })
})

describe('a new backtest', () => {
  it('goes through the steps and asks for the run the form describes', async () => {
    const user = userEvent.setup()
    renderAt('/backtests/new')

    // 1. The asset: Capital.com's first; a turbo is not offered.
    const assetField = await screen.findByRole('combobox', { name: 'Asset' })
    expect(assetField).toHaveTextContent('Capital.com · US Tech 100')
    await user.click(assetField)
    expect(await screen.findByRole('option', { name: 'Dukascopy · US Tech 100 (Dukascopy)' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /Turbo Short/ })).not.toBeInTheDocument()
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'Next' }))

    // 2. The strategy: the script's alerts made signals.
    expect(await screen.findByText('Cross up')).toBeInTheDocument()
    await user.selectOptions(screen.getByRole('combobox', { name: 'What “Cross up” becomes' }), 'long')
    await user.selectOptions(screen.getByRole('combobox', { name: 'What “Cross down” becomes' }), 'short')
    await user.click(screen.getByRole('button', { name: 'Next' }))

    // 3. The period, and what was recorded of it.
    // The last seven days by default, of which the server says three were recorded.
    expect(await screen.findByText('3 days of the 7 can be traded: too few to believe a result, which takes 20.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Next' }))

    // 4. A setting changed from the live one, and the fills WATA's own orders had.
    // Each step comes in once the one before has gone.
    const stop = await screen.findByRole('spinbutton', { name: /^Stop-loss/ })
    await user.clear(stop)
    await user.type(stop, '-10')
    expect(screen.getByText(/Live: -15%/)).toBeInTheDocument()
    // The account: the backtests' own, the live one a click away.
    expect(screen.getByText(/The backtest’s default; the live account holds €21\.82/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'start from it' }))
    expect(screen.getByRole('spinbutton', { name: /^Account at the start/ })).toHaveValue(21.82)
    expect(await screen.findByText(/a signal reached the trader 2\.6 s after its time/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Use the measured values' }))
    expect(screen.getByRole('button', { name: 'Measured values in use' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'Next' }))

    // 5. The review, and the request.
    expect(await screen.findByText('-10%')).toBeInTheDocument()
    await user.type(screen.getByRole('textbox', { name: 'Name (optional)' }), 'EMA, stop at 10')
    await user.click(screen.getByRole('button', { name: 'Start the backtest' }))

    await waitFor(() => expect(address()).toBe('/backtests/20261019-230000-cccccc'))
    const asked = sent.find((request) => request.method === 'POST' && request.path === '/api/backtests')?.body as Record<string, unknown>
    expect(asked).toMatchObject({
      name: 'EMA, stop at 10',
      indice: 'us100',
      source: {
        kind: 'pine',
        script: { id: SCRIPT.id, version: 1 },
        asset: { provider: 'capital', key: 'US100' },
        bars: { type: 'time', timeframe: '1' },
        alerts: [
          { title: 'Cross up', action: 'long' },
          { title: 'Cross down', action: 'short' },
        ],
      },
      changes: { stoploss_percent: -10, capital: 21.82, signal_delay_seconds: 2.6, order_seconds: 0.4, slippage: 0.005 },
      baseline: { repetitions: 100, seed: 1 },
    })
  })

  it('sweeps along axes that keep what they hold as another is removed', async () => {
    const user = userEvent.setup()
    renderAt('/backtests/new')
    await screen.findByRole('combobox', { name: 'Asset' })
    for (const _step of ['the strategy', 'the period', 'the settings']) await user.click(screen.getByRole('button', { name: 'Next' }))

    await user.click(await screen.findByRole('checkbox', { name: 'Try several values (a sweep)' }))
    const fields = () => screen.getAllByRole('textbox', { name: /^Values, separated by commas/ }).filter((field) => !field.closest('[inert]'))
    await user.type(fields()[0], '-8, -12')
    await user.click(screen.getByRole('button', { name: 'Add an axis' }))
    const second = fields()[1]
    await user.type(second, '1, 2')
    await user.click(screen.getByRole('button', { name: 'Remove axis 1' }))

    // The second is the first now, the same field with what was typed in it.
    expect(fields()).toHaveLength(1)
    expect(fields()[0]).toBe(second)
    expect(second).toHaveValue('1, 2')
    expect(screen.getByRole('button', { name: 'Remove axis 1' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Remove axis 2' })).not.toBeInTheDocument()
  })

  it('takes a period of several days in two clicks of its calendar', async () => {
    const user = userEvent.setup()
    renderAt('/backtests/new')
    await user.click(await screen.findByRole('button', { name: 'Next' }))
    await screen.findByText('Cross up')
    await user.click(screen.getByRole('button', { name: 'Next' }))

    // The last seven days by default: the first day picked starts another range, the second ends it.
    const field = await screen.findByRole('button', { name: /^\d{1,2} \w{3} \d{4} – \d{1,2} \w{3} \d{4}$/ })
    await user.click(field)
    const calendar = await screen.findByRole('dialog', { name: 'Choose date' })
    await user.click(within(calendar).getByRole('button', { name: / 10 / }))
    expect(field).toHaveTextContent(/^10 \w{3} \d{4} – …$/)
    await user.click(within(calendar).getByRole('button', { name: / 20 / }))
    expect(field).toHaveTextContent(/^10 \w{3} \d{4} – 20 \w{3} \d{4}$/)

    // What was recorded is read for the whole period, never for a half-chosen one.
    await waitFor(() => {
      const asked = sent.filter((request) => request.path.startsWith('/api/backtests/coverage?')).map((request) => new URLSearchParams(request.path.split('?')[1]))
      expect(asked.at(-1)?.get('from')).toMatch(/-10$/)
      expect(asked.at(-1)?.get('to')).toMatch(/-20$/)
      expect(asked.every((params) => /^\d{4}-\d{2}-\d{2}$/.test(params.get('to') ?? ''))).toBe(true)
    })
  })

  it('takes a quick range of days, and fits the period to the days recorded', async () => {
    // A Tuesday after the three days the server says were recorded (14 to 16 Oct).
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-10-20T10:00:00Z'))
    try {
      const user = userEvent.setup()
      renderAt('/backtests/new')
      await user.click(await screen.findByRole('button', { name: 'Next' }))
      await screen.findByText('Cross up')
      await user.click(screen.getByRole('button', { name: 'Next' }))

      // The last seven days, cut to the three recorded.
      expect(await screen.findByText('3 days of the 7 can be traded: too few to believe a result, which takes 20.')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Quick ranges: Last 7 days' })).toBeInTheDocument()
      await user.click(screen.getByRole('button', { name: 'Fit to the recorded days, 14 Oct – 16 Oct' }))
      expect(await screen.findByText('3 days of the 3 can be traded: too few to believe a result, which takes 20.')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: /^14 Oct 2026 – 16 Oct 2026$/ })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: /^Fit to the recorded days/ })).not.toBeInTheDocument()

      // A quick range: one longer than a run on recorded turbos may be is said, not taken.
      await user.click(screen.getByRole('button', { name: 'Quick ranges' }))
      const menu = await screen.findByRole('menu', { name: 'Quick ranges' })
      const halfYear = within(menu).getByRole('menuitemradio', { name: /^Last 6 months/ })
      expect(halfYear).toHaveAttribute('aria-disabled', 'true')
      expect(halfYear).toHaveTextContent('183 days: 92 at most on recorded turbos')
      await user.click(within(menu).getByRole('menuitemradio', { name: /^Last 30 days/ }))
      expect(await screen.findByRole('button', { name: 'Quick ranges: Last 30 days' })).toBeInTheDocument()
      await waitFor(() =>
        expect(sent.some((request) => request.path.startsWith('/api/backtests/coverage?') && request.path.includes('from=2026-09-21') && request.path.includes('to=2026-10-20'))).toBe(true),
      )
    } finally {
      vi.useRealTimers()
    }
  })

  it('runs on bars of seconds, of the menu or of a length typed', async () => {
    const user = userEvent.setup()
    renderAt('/backtests/new')

    const bars = await screen.findByRole('combobox', { name: 'Bars' })
    expect(within(bars).getAllByRole('option').map((option) => option.textContent)).toEqual([
      '10 s', '20 s', '30 s', '45 s', '1 min', '5 min', '15 min', '1 hour', 'Other length…', 'Range bars',
    ])
    await user.selectOptions(bars, '45S')
    expect(screen.getByText(/45 s is no multiple of the ten seconds WATA records/)).toBeInTheDocument()

    await user.selectOptions(bars, 'typed')
    const length = screen.getByRole('textbox', { name: 'Length of the bars' })
    await user.clear(length)
    await user.type(length, '5s')
    expect(screen.getByText(/WATA records ten-second bars: 10 seconds at least\./)).toBeInTheDocument()
    expect(length).toHaveAttribute('aria-invalid', 'true')
    await user.clear(length)
    // "1" on the way is a length of the menu: the field stays.
    await user.type(length, '15s')
    expect(screen.getByText('Bars of 15 s.')).toBeInTheDocument()
    expect(screen.getByText(/each bar holds the ten-second bars that begin in it, 10 or 20 s of prices/)).toBeInTheDocument()
    await user.clear(length)
    await user.type(length, '90s')
    expect(screen.getByText('Bars of 90 s.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Next' }))

    expect(await screen.findByText('Cross up')).toBeInTheDocument()
    await user.selectOptions(screen.getByRole('combobox', { name: 'What “Cross up” becomes' }), 'long')
    await user.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByText('3 days of the 7 can be traded: too few to believe a result, which takes 20.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Next' }))
    await screen.findByRole('spinbutton', { name: /^Stop-loss/ })
    await user.click(screen.getByRole('button', { name: 'Next' }))
    await user.click(await screen.findByRole('button', { name: 'Start the backtest' }))

    await waitFor(() => expect(sent.some((request) => request.method === 'POST' && request.path === '/api/backtests')).toBe(true))
    const asked = sent.find((request) => request.method === 'POST' && request.path === '/api/backtests')?.body as Record<string, unknown>
    expect(asked).toMatchObject({ source: { kind: 'pine', bars: { type: 'time', timeframe: '90S' } } })
  })

  it('trades on turbos made up from the index once they are measured', async () => {
    options = { ...OPTIONS, limits: { ...OPTIONS.limits, modelled_period_days: 731 }, turbo_model: MEASURE }
    const user = userEvent.setup()
    renderAt('/backtests/new')

    await user.click(await screen.findByRole('button', { name: 'Next' }))
    expect(await screen.findByText('Cross up')).toBeInTheDocument()
    await user.selectOptions(screen.getByRole('combobox', { name: 'What “Cross up” becomes' }), 'long')
    await user.click(screen.getByRole('button', { name: 'Next' }))

    await user.click(await screen.findByRole('button', { name: 'Made up from the index' }))
    expect(screen.getByText(/731 at most\. Every day the index has prices for is traded\./)).toBeInTheDocument()
    expect(screen.queryByText(/can be traded\./)).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Next' }))
    await user.click(await screen.findByRole('button', { name: 'Next' }))

    expect(await screen.findByText('us100, made up from Dukascopy us100')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Start the backtest' }))
    await waitFor(() => expect(sent.some((request) => request.method === 'POST' && request.path === '/api/backtests')).toBe(true))
    expect(sent.find((request) => request.method === 'POST' && request.path === '/api/backtests')?.body).toMatchObject({ turbos: 'modelled' })
  })

  it('cannot make turbos up before they are measured', async () => {
    const user = userEvent.setup()
    renderAt('/backtests/new')

    await user.click(await screen.findByRole('button', { name: 'Next' }))
    expect(await screen.findByText('Cross up')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('button', { name: 'Made up from the index' })).toBeDisabled()
  })

  it('starts from every day recorded of its asset, until others are chosen', async () => {
    const moment = (iso: string) => Date.parse(iso) / 1000
    assets = ASSETS.map((entry) => ({ ...entry, first_t: moment('2026-10-14T07:00:00Z'), last_t: moment(entry.provider === 'dukascopy' ? '2026-10-15T20:00:00Z' : '2026-10-16T20:00:00Z') }))
    const user = userEvent.setup()
    renderAt('/backtests/new')

    await user.click(await screen.findByRole('button', { name: 'Next' }))
    await screen.findByText('Cross up')
    await user.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('button', { name: '14 Oct 2026 – 16 Oct 2026' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Quick ranges: All the recorded days' })).toBeInTheDocument()
    expect(await screen.findByText(/^3 days of the 3 can be traded: too few to believe a result/)).toBeInTheDocument()

    // Another asset, recorded a day less.
    await user.click(screen.getByRole('button', { name: /Asset/ }))
    await user.click(await screen.findByRole('combobox', { name: 'Asset' }))
    await user.click(await screen.findByRole('option', { name: 'Dukascopy · US Tech 100 (Dukascopy)' }))
    await user.click(screen.getByRole('button', { name: /Period/ }))
    expect(await screen.findByRole('button', { name: '14 Oct 2026 – 15 Oct 2026' })).toBeInTheDocument()
  })

  it('finds its settings by what is typed, and shows those changed alone', async () => {
    const user = userEvent.setup()
    renderAt('/backtests/new')
    await screen.findByRole('combobox', { name: 'Asset' })
    for (const _step of ['the strategy', 'the period', 'the settings']) await user.click(screen.getByRole('button', { name: 'Next' }))

    const search = await screen.findByRole('searchbox', { name: 'Search the settings' })
    const shown = () => screen.getAllByRole('spinbutton').map((field) => field.closest('label')?.firstElementChild?.textContent)
    await user.type(search, 'stop loss')
    expect(shown()).toEqual(['Stop-loss (%)'])
    // A group without one is not titled.
    expect(screen.queryByRole('heading', { name: 'Which signals are taken' })).not.toBeInTheDocument()
    await user.clear(screen.getByRole('spinbutton', { name: /^Stop-loss/ }))
    await user.type(screen.getByRole('spinbutton', { name: /^Stop-loss/ }), '-10')

    await user.clear(search)
    await user.click(screen.getByRole('switch', { name: 'Changed only (1)' }))
    expect(shown()).toEqual(['Stop-loss (%)'])
    await user.type(search, 'take')
    expect(screen.getByText('No setting of that name here.')).toBeInTheDocument()
    await user.clear(search)
    await user.click(screen.getByRole('button', { name: 'put it back' }))
    expect(screen.getByText('Nothing is changed: every setting is as WATA has it live.')).toBeInTheDocument()
  })

  it('keeps a setting in sight while it is typed in, its text going by the value it had', async () => {
    const user = userEvent.setup()
    renderAt('/backtests/new')
    await screen.findByRole('combobox', { name: 'Asset' })
    for (const _step of ['the strategy', 'the period', 'the settings']) await user.click(screen.getByRole('button', { name: 'Next' }))
    const stop = () => screen.getByRole('spinbutton', { name: /^Stop-loss/ })
    await screen.findByRole('spinbutton', { name: /^Stop-loss/ })
    await user.clear(stop())
    await user.type(stop(), '-10')
    await user.click(screen.getByRole('switch', { name: 'Changed only (1)' }))

    // −15, the live one, on the way to −15.5: no longer a change, and still there to go on with.
    await user.clear(stop())
    await user.type(stop(), '-15')
    expect(screen.getByRole('switch', { name: 'Changed only (0)' })).toBeChecked()
    expect(stop()).toHaveFocus()
    expect(stop()).toHaveValue(-15)
    await user.type(stop(), '.5')
    expect(stop()).toHaveValue(-15.5)
    expect(screen.getByRole('switch', { name: 'Changed only (1)' })).toBeChecked()
  })

  it('takes a run again on its settings, named by what is changed of it', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/new?again=${RUN_ID}`)

    expect(await screen.findByRole('heading', { level: 1, name: 'Run again with changes' })).toBeInTheDocument()
    const take = await screen.findByRole('spinbutton', { name: /^Take-profit/ })
    expect(screen.getAllByRole('navigation', { name: 'Breadcrumb' })[0]).toHaveTextContent(/Backtests.*Smoke EMA cross.*Run again with changes/)
    await user.clear(take)
    await user.type(take, '3')
    await user.click(screen.getByRole('button', { name: 'Next' }))
    const name = await screen.findByRole('textbox', { name: /^Name/ })
    expect(name).toHaveValue('Smoke EMA cross: take-profit 3%')

    // Its changes cleared, it is the run as it was asked.
    await user.click(screen.getByRole('button', { name: 'Clear the changes' }))
    expect(await screen.findByRole('spinbutton', { name: /^Take-profit/ })).toHaveValue(60)
    await user.click(screen.getByRole('button', { name: 'Next' }))
    await waitFor(() => expect(screen.getByRole('textbox', { name: /^Name/ })).toHaveValue('Smoke EMA cross (again)'))
    await user.click(await screen.findByRole('button', { name: 'Start the backtest' }))
    await waitFor(() => expect(sent.find((request) => request.method === 'POST' && request.path === '/api/backtests')?.body).toMatchObject({ name: 'Smoke EMA cross (again)' }))
  })

  it('is cleared to what its address asks for', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/new?script=${OTHER.id}&version=1`)

    await user.click(await screen.findByRole('button', { name: 'Next' }))
    await user.selectOptions(await screen.findByRole('combobox', { name: 'Script' }), SCRIPT.id)
    await user.click(screen.getByRole('button', { name: 'Clear the form' }))
    await user.click(await screen.findByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('combobox', { name: 'Script' })).toHaveValue(OTHER.id)
  })

  it('starts from the script its page asked for, at the version asked', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/new?script=${OTHER.id}&version=1`)

    await user.click(await screen.findByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('combobox', { name: 'Script' })).toHaveValue(OTHER.id)
    expect(screen.getByRole('combobox', { name: 'Version' })).toHaveValue('1')
  })

  it('starts from a signal rule', async () => {
    renderAt(`/backtests/new?rule=${RULE.id}`)

    expect(await screen.findByRole('combobox', { name: 'Signal rule to start from' })).toHaveValue(RULE.id)
    expect(screen.getByRole('combobox', { name: 'Asset' })).toHaveTextContent('Capital.com · US Tech 100')
  })

  it('finds an asset by what is typed, its symbol too', async () => {
    const user = userEvent.setup()
    renderAt('/backtests/new')

    await user.click(await screen.findByRole('combobox', { name: 'Asset' }))
    // Typed into the field's own search: "nasdaq" is the recorder's index alone.
    await user.keyboard('nasdaq')
    expect(within(screen.getByRole('listbox')).getAllByRole('option').map((option) => option.textContent)).toEqual(['Saxo · NASDAQ 100'])
    await user.keyboard('{Enter}')

    // Closed first: while open, its search is named after the field too (ioiti-ui 0.25).
    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument())
    expect(screen.getByRole('combobox', { name: 'Asset' })).toHaveTextContent('Saxo · NASDAQ 100')
  })
})

describe('a run', () => {
  it('shows what it made, how far to trust it, and its trades linked to their day', async () => {
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByRole('heading', { name: 'Smoke EMA cross' })).toBeInTheDocument()
    expect(screen.getByText('+5.21%')).toBeInTheDocument()
    expect(screen.getByText(/too few to conclude/)).toBeInTheDocument()
    expect(screen.getByText('of the random runs did worse than this one')).toBeInTheDocument()
    expect(screen.getAllByText('85%').length).toBeGreaterThan(0)
    expect(await screen.findByRole('link', { name: '#1' })).toHaveAttribute('href', `/backtests/${RUN_ID}/days/2026-10-14?trade=1`)
    // Its script, and the rule it can become: pages of their own.
    expect(screen.getByRole('link', { name: 'EMA cross' })).toHaveAttribute('href', `/ta/indicators/${SCRIPT.id}`)
    expect(screen.getByRole('link', { name: 'Run again with changes' })).toHaveAttribute('href', `/backtests/new?again=${RUN_ID}`)
    await userEvent.setup().click(screen.getByRole('button', { name: 'More actions on this run' }))
    const menu = within(screen.getByRole('menu', { name: 'More actions on this run' }))
    expect(menu.getByRole('menuitem', { name: 'Make a shadow rule' })).toHaveAttribute('href', `/ta/signals?from-run=${RUN_ID}`)
    expect(menu.getByRole('menuitem', { name: /^Remove/ })).toBeInTheDocument()
    // Its settings may become WATA's, through their own dialog.
    expect(screen.getByRole('button', { name: 'Apply to WATA' })).toBeInTheDocument()
  })

  it('says a rule WATA does not trade by, and is no reference with it', async () => {
    const source = { ...run().source, from_rule: { id: 'a00000000001', name: 'Kernel VWAP' } } as BacktestRun['source']
    runs[RUN_ID] = run({ source, own_rules: ['limit'], assumed: [LIMIT_FILL], switched_of: 'other', switched: LIMITED })
    renderAt(`/backtests/${RUN_ID}`)
    expect(await screen.findByText('Entries with a limit')).toBeInTheDocument()
    expect(screen.getByText('A limit order’s fill')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'the two side by side' })).toHaveAttribute('href', `/backtests/other/twins/${RUN_ID}`)
    await userEvent.setup().click(screen.getByRole('button', { name: 'More actions on this run' }))
    const reference = within(screen.getByRole('menu', { name: 'More actions on this run' })).getByRole('menuitem', { name: /^Set as the rule’s reference/ })
    expect(reference).toHaveAttribute('aria-disabled', 'true')
    expect(reference).toHaveTextContent('Not this run: WATA does not trade by “Entries with a limit”')
  })

  it('is put among the favourites from its page, and taken out of them', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/${RUN_ID}`)

    await user.click(await screen.findByRole('button', { name: 'Add to favourites' }))
    expect(screen.getByRole('button', { name: 'Remove from favourites' })).toHaveAttribute('aria-pressed', 'true')
    await user.click(screen.getByRole('button', { name: 'Remove from favourites' }))
    expect(await screen.findByRole('button', { name: 'Add to favourites' })).toHaveAttribute('aria-pressed', 'false')
    expect(favourings()).toEqual([{ ids: [RUN_ID], favourite: true }, { ids: [RUN_ID], favourite: false }])
  })

  it('is removed from its menu, the list shown at once with an Undo', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/${RUN_ID}`)

    await user.click(await screen.findByRole('button', { name: 'More actions on this run' }))
    await user.click(screen.getByRole('menuitem', { name: /^Remove/ }))

    await waitFor(() => expect(address()).toBe('/backtests'))
    expect(screen.getByText('“Smoke EMA cross” removed')).toBeInTheDocument()
    await waitFor(() => expect(removals().map((request) => request.body)).toEqual([{ ids: [RUN_ID] }]))
  })

  it('keeps its table in the address, each tab and its run again a link', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/${RUN_ID}`)
    expect(await screen.findByRole('link', { name: '#1' })).toBeInTheDocument()

    expect(screen.getByRole('link', { name: 'Run again with changes' })).toHaveAttribute('href', `/backtests/new?again=${RUN_ID}`)
    // The tabs of the panel of tables (the index of the page names that panel too).
    const tables = () => within(document.getElementById('tables') as HTMLElement)
    const signals = tables().getByRole('link', { name: /^Signals/ })
    expect(signals).toHaveAttribute('href', `/backtests/${RUN_ID}?tab=signals`)
    expect(tables().getByRole('link', { name: /^Trades/ })).toHaveAttribute('aria-current', 'page')

    await user.click(signals)
    expect(address()).toBe(`/backtests/${RUN_ID}?tab=signals`)
    expect(screen.queryByRole('link', { name: '#1' })).not.toBeInTheDocument()
    expect(tables().getByRole('link', { name: /^Signals/ })).toHaveAttribute('aria-current', 'page')
    await user.click(tables().getByRole('link', { name: /^Trades/ }))
    expect(address()).toBe(`/backtests/${RUN_ID}`)
  })

  it('says whether it can be believed, each check leading to its part of the page', async () => {
    renderAt(`/backtests/${RUN_ID}`)

    const verdict = (await screen.findByText('Can it be believed?')).closest('section') as HTMLElement
    // Three trades over three days, 85% of the random runs beaten: under the bar Claude's research is held to.
    expect(within(verdict).getByText('Not to be believed yet: too few trades or days, no better than random entries.')).toBeInTheDocument()
    expect(within(verdict).getAllByLabelText('Failed')).toHaveLength(2)
    expect(within(verdict).getByRole('link', { name: 'Enough trades and days' })).toHaveAttribute('href', '#trust')
    expect(within(verdict).getByRole('link', { name: 'An edge in its entries' })).toHaveAttribute('href', '#edge')
    expect(within(verdict).getByText('Not stressed yet.')).toBeInTheDocument()

  })

  it('puts its parts in four groups: a bar of the groups, or every part beside the page where there is room', async () => {
    renderAt(`/backtests/${RUN_ID}`)
    await screen.findByText('Can it be believed?')

    const [bar, beside] = screen.getAllByRole('navigation', { name: 'Parts of this page' })
    const linksOf = (nav: HTMLElement) => within(nav).getAllByRole('link').map((link) => [link.textContent, link.getAttribute('href')])
    expect(linksOf(bar)).toEqual([['01The result', '#result'], ['02The evidence', '#evidence'], ['03Why', '#reasons'], ['04The detail', '#detail']])
    expect(linksOf(beside)).toEqual([
      ['The result', '#result'], ['Verdict', '#verdict'], ['Figures', '#figures'], ['Daily results', '#curves'], ['At this pace', '#pace'],
      ['The evidence', '#evidence'], ['Luck and risk', '#trust'], ['Edge', '#edge'], ['Stress', '#stress'], ['Made-up turbos', '#model-check'],
      ['Why', '#reasons'], ['Signal outcomes', '#why'], ['Breakdown', '#breakdowns'], ['Winners and losers', '#autopsy'], ['With and without', '#twins'], ['The day’s caps', '#caps'],
      ['The detail', '#detail'], ['Trades, signals, days', '#tables'], ['Setup', '#setup'],
    ])
    // Each is an anchor of the page, its groups and its parts in the order they are drawn.
    const places = linksOf(beside).map(([, href]) => document.getElementById((href as string).slice(1)) as HTMLElement)
    places.slice(1).forEach((place, index) => expect(places[index].compareDocumentPosition(place) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy())
    // Named by the part alone; the first is the current one until the page scrolls.
    expect(within(bar).getByRole('link', { name: 'The result' })).toHaveAttribute('aria-current', 'location')
  })

  it('says whether to believe its figures before it gives them, the account’s own result first', async () => {
    renderAt(`/backtests/${RUN_ID}`)

    const verdict = await screen.findByText('Can it be believed?')
    const tiles = ['In money', 'All days', 'Worst drawdown', 'Trades', 'Per trade', 'Beats random']
      .map((label) => within(document.getElementById('figures') as HTMLElement).getByText(label))
    ;[verdict, ...tiles].reduce((before, after) => {
      expect(before.compareDocumentPosition(after) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      return after
    })
  })

  it('goes to a part from the nav, which says it is there and puts it in the address in place', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/${RUN_ID}`)

    const nav = within((await screen.findAllByRole('navigation', { name: 'Parts of this page' }))[1])
    const before = window.history.length
    await user.click(nav.getByRole('link', { name: 'Edge' }))

    expect(nav.getByRole('link', { name: 'Edge' })).toHaveAttribute('aria-current', 'location')
    expect(nav.getByRole('link', { name: 'The result' })).not.toHaveAttribute('aria-current')
    expect(window.location.hash).toBe('#edge')
    expect(window.history.length).toBe(before)
    expect(address()).toBe(`/backtests/${RUN_ID}`)
  })

  it('says the risk the days show, and what they give without the best of them', async () => {
    renderAt(`/backtests/${RUN_ID}`)

    const risk = await findPart('Risk, day by day')
    expect(within(risk).getByText('A winner kept of its best').nextSibling).toHaveTextContent('61%')
    expect(within(risk).getByText('3 days traded: under 20, nothing is brought to a year.')).toBeInTheDocument()
    expect(screen.getByText('Without its best day: +3.45%; best two: +1.70%.')).toBeInTheDocument()
  })

  it('says whether its entries move the asset their way more than random moments do', async () => {
    const row = (minutes: number, mean: number, beaten: number) => ({
      minutes, signals: 48, mean_bp: mean, median_bp: mean, hit_rate: 56, best_bp: 8, worst_bp: -6, independent: 30, t: 2.6,
      random: { mean_bp: 0.2, hit_rate: 50, beaten, draws: 20 },
    })
    const group = (key: string, value: unknown) => ({ [key]: value, '1': { signals: 24, mean_bp: 1, hit_rate: 50 }, '15': { signals: 24, mean_bp: 4, hit_rate: 60 } })
    edges[RUN_ID] = {
      horizons: [row(1, 0.4, 70), row(15, 3.5, 99)], by_hour: [group('hour', 15)], by_direction: [group('direction', 'long')],
      by_fate: [group('fate', 'executed'), group('fate', 'not_taken')], unpriced: 2, draws: 20, seed: 1,
    } as BacktestEdge
    const user = userEvent.setup()
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByText(/After 15 min the asset had moved \+3\.50 bp/)).toBeInTheDocument()
    expect(screen.getByText('2 signals came when the asset had no price: left out.')).toBeInTheDocument()
    expect(within(screen.getByRole('table', { name: 'Moves split' })).getByText('Not taken')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Hour' }))
    expect(within(screen.getByRole('table', { name: 'Moves split' })).getByText('15:00')).toBeInTheDocument()
  })

  it('replaying the journal, is set beside the positions WATA really had', async () => {
    runs[RUN_ID] = run({ request: { ...run().request, source: { kind: 'journal', signals: 12, entries: 9 } } })
    reconciliations[RUN_ID] = {
      summary: {
        paired: 1, backtest_only: 0, live_only: 1, backtest_only_live_outcomes: {}, live_only_backtest_fates: { refused: 1 },
        mean_result_difference: 0.4, median_result_difference: 0.4, correlation: null, same_exit_percent: 0, same_turbo_percent: 0,
        median_entry_seconds: 1.2, backtest_total_percent: 2.4, real_total_percent: 2.0,
      },
      pairs: [{
        signal_uuid: 'a', trade_id: 1, position_id: 'p-a', day: '2026-10-14', direction: 'long', entry_seconds: 1.2, exit_seconds: 0.5,
        same_turbo: false, entry_price: { backtest: 5.04, real: 5.02 }, exit_price: { backtest: 5.16, real: 5.12 },
        result: { backtest: 2.4, real: 2.0 }, exit: { backtest: 'Explicit Close (All)', real: 'Performance (Takeprofit (60%) hit at 61%)' },
        same_exit: false,
      }],
      backtest_only: [],
      live_only: [{ signal_uuid: 'b', position_id: 'p-b', backtest_fate: 'refused' }],
    }
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByText(/^1 trade set beside WATA’s positions of the same signals/)).toBeInTheDocument()
    expect(screen.getByText('Only WATA traded 1: 1 refused by the backtest’s rules.')).toBeInTheDocument()
    const table = screen.getByRole('table', { name: "Trades beside WATA's positions" })
    expect(within(table).getByText('another turbo')).toBeInTheDocument()
    expect(within(table).getByText('5.04 / 5.02')).toBeInTheDocument()
  })

  it('says when its edge was not measured', async () => {
    renderAt(`/backtests/${RUN_ID}`)
    expect(await screen.findByText('Not measured: this run was made before the edge of its entries was.')).toBeInTheDocument()
  })

  it('is stressed with later and dearer fills, and shows what they leave of it', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByText('Not stressed yet: sixteen combinations, one replay of the script.')).toBeInTheDocument()
    runs[STRESS_ID] = run({ id: STRESS_ID, kind: 'sweep', name: 'Stress: Smoke EMA cross', stress_of: RUN_ID, status: { state: 'queued' }, summary: null })
    await user.click(screen.getByRole('button', { name: 'Stress this run' }))

    expect(sent.some((request) => request.method === 'POST' && request.path === `/api/backtests/${RUN_ID}/stress`)).toBe(true)
    expect(await screen.findByRole('link', { name: 'Stress: Smoke EMA cross' })).toHaveAttribute('href', `/backtests/${STRESS_ID}`)
    expect(screen.getByRole('button', { name: 'Stress it again' })).toBeDisabled()
  })

  it('offers no model check before the turbos are measured', async () => {
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByText('The turbos are not measured yet: measure them on the Backtests page first.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Check the turbo model' })).toBeDisabled()
  })

  it('makes a model check of a recorded run, and says what its trades show', async () => {
    options = { ...OPTIONS, turbo_model: MEASURE }
    const user = userEvent.setup()
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByText('Not checked yet: one run of the same signals on made-up turbos.')).toBeInTheDocument()
    runs[CHECK_ID] = run({ id: CHECK_ID, name: 'Model check: Smoke EMA cross', model_check_of: RUN_ID, turbos: 'modelled', status: { state: 'queued' }, summary: null })
    await user.click(screen.getByRole('button', { name: 'Check the turbo model' }))

    expect(sent.some((request) => request.method === 'POST' && request.path === `/api/backtests/${RUN_ID}/model-check`)).toBe(true)
    expect(await screen.findByRole('link', { name: 'Model check: Smoke EMA cross' })).toHaveAttribute('href', `/backtests/${CHECK_ID}`)
    expect(screen.getByRole('button', { name: 'Check it again' })).toBeDisabled()
  })

  it('shows on a model check what its trades show beside the recorded ones', async () => {
    runs[CHECK_ID] = run({
      id: CHECK_ID, name: 'Model check: Smoke EMA cross', model_check_of: RUN_ID, turbos: 'modelled',
      summary: { ...run().summary!, model_check: MODEL_CHECK },
    })
    renderAt(`/backtests/${CHECK_ID}`)

    expect(await screen.findByText('31 trades paired by signal (34 on the recorded turbos, 41 on made-up ones).')).toBeInTheDocument()
    expect(screen.getByText('Model check')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'The run it checks' })).toHaveAttribute('href', `/backtests/${RUN_ID}`)
    expect(screen.queryByRole('button', { name: 'Check the turbo model' })).not.toBeInTheDocument()
  })

  it('places its trades by the weekday and the hour they were bought, at once, as a heatmap', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/${RUN_ID}`)

    const choices = within(await screen.findByRole('group', { name: 'Trades grouped by' }))
    const both = choices.getByRole('button', { name: 'Weekday and hour' })
    // Beside the two it puts together.
    const labels = choices.getAllByRole('button').map((button) => button.textContent)
    expect(labels.slice(0, 3)).toEqual(['Hour of entry', 'Weekday', 'Weekday and hour'])
    await user.click(both)

    expect(both).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('img', { name: /^Profit and loss of the run's trades by weekday and hour of entry\./ })).toBeInTheDocument()
    expect(screen.getByText('+€3.00 over 3 trades')).toBeInTheDocument()
    expect(screen.getByRole('rowheader', { name: 'Wednesday, 15:00' })).toBeInTheDocument()
  })

  it('follows its entry signals from the signal to the win, the biggest drop named', async () => {
    renderAt(`/backtests/${RUN_ID}`)

    const funnel = await screen.findByRole('img', { name: "Where the run's entry signals went, stage by stage" })
    expect(funnel).toBeInTheDocument()
    expect(screen.getByText('of the entry signals won')).toBeInTheDocument()
    expect(screen.getByText(/Biggest drop:\s*refused by a rule/)).toBeInTheDocument()
    const rows = screen.getAllByRole('row').filter((row) => within(row).queryByRole('rowheader'))
    expect(rows.map((row) => row.textContent)).toEqual(
      expect.arrayContaining(['Entry signals113100%', 'Passed the rules32.7%', 'Won32.7%']),
    )
  })

  it('offers a run of older code to be made again, and says once it was, and by which run', async () => {
    const user = userEvent.setup()
    runs = { ...runs, [RUN_ID]: run({ stale: true }) }
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByText('Made with older code than today’s: what it found may come out otherwise now.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Make it again' }))
    await waitFor(() => expect(sent.filter((request) => request.method === 'POST' && request.path === '/api/backtests/remake').map((request) => request.body))
      .toEqual([{ runs: [RUN_ID] }]))

    runs = { ...runs, [RUN_ID]: run({ stale: true, remade_by: '20261020-090000-aaaaaa' }) }
    renderAt(`/backtests/${RUN_ID}`)
    expect(await screen.findByRole('link', { name: 'the run that made it again' })).toHaveAttribute('href', '/backtests/20261020-090000-aaaaaa')
  })

  it('is tagged with the tags in use, or a new one typed', async () => {
    const user = userEvent.setup()
    runs = { ...runs, '20261019-210000-bbbbbb': run({ id: '20261019-210000-bbbbbb', name: 'Stop at 10', tags: ['october'] }) }
    renderAt(`/backtests/${RUN_ID}`)

    await user.click(await screen.findByRole('button', { name: 'More actions on this run' }))
    await user.click(await screen.findByRole('menuitem', { name: /Rename/ }))
    const dialog = await screen.findByRole('dialog', { name: 'Name and tags' })
    await user.type(within(dialog).getByRole('combobox', { name: 'Tags' }), 'late entries{Enter}')
    await user.click(within(dialog).getByRole('combobox', { name: 'Tags' }))
    await user.click(await screen.findByRole('option', { name: 'october' }))
    await user.click(within(dialog).getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(sent.filter((request) => request.method === 'PATCH').map((request) => request.body))
      .toEqual([{ name: 'Smoke EMA cross', tags: ['late entries', 'october'] }]))
  })

  it('says that its days are counted on the account when its orders were sized to the day’s loss', async () => {
    const made = run()
    runs[RUN_ID] = { ...made, settings: { ...made.settings, settings: { ...made.settings.settings, size_to_day_loss: true } } }
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByText('All days, on the account')).toBeInTheDocument()
    expect(screen.getByText(/of what an order may use before the day’s limit/)).toBeInTheDocument()
  })

  it('follows a run while it waits its turn', async () => {
    runs[RUN_ID] = run({ status: { state: 'queued', created_at: '2026-10-19T20:33:49Z' }, position: 2, summary: null, headline: null })
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByText('One backtest runs at a time: this one is number 2 in line.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Stop' })).toBeInTheDocument()
  })

  it('leaves its results in the place of its progress as it ends', async () => {
    runs[RUN_ID] = run({
      status: { state: 'running', created_at: '2026-10-19T20:33:49Z', started_at: '2026-10-19T20:33:50Z' },
      progress: { phase: 'days', done: 2, total: 3, day: '2026-10-16' }, lines: ['2026-10-15: 1 trade'], summary: null, headline: null,
    })
    renderAt(`/backtests/${RUN_ID}`)

    expect(await screen.findByRole('progressbar', { name: 'Trading the turbos: day 3 of 3 (2026-10-16).' })).toHaveAttribute('aria-valuenow', '2')
    expect(screen.getByText('2026-10-15: 1 trade')).toBeInTheDocument()
    expect(screen.queryByText('Can it be believed?')).not.toBeInTheDocument()

    // Read again every few seconds while it runs.
    runs[RUN_ID] = run()
    expect(await screen.findByText('Can it be believed?', {}, { timeout: 5_000 })).toBeInTheDocument()
    expect(await screen.findByText('The backtest is done')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByText('2026-10-15: 1 trade')).not.toBeInTheDocument())
    expect(screen.queryByRole('progressbar', { name: /^Trading/ })).not.toBeInTheDocument()
    // What it ran, on the page all along, is there once.
    expect(document.querySelectorAll('#setup')).toHaveLength(1)
  })
})

function figures(total: number) {
  return { total_percent: total, trades: 3, days: 3, expectancy: total / 3, win_rate: 50, worst_drawdown: -1 } as NonNullable<BacktestSweep['cells'][number]['whole']>
}

describe('a sweep', () => {
  const later = [3, 5, 8, 18]
  const dearer = [0, 0.01, 0.02, 0.05]

  it('made of a run with later and dearer fills says what is left of the run, beside it', async () => {
    runs[STRESS_ID] = run({
      id: STRESS_ID, kind: 'sweep', name: 'Stress: Smoke EMA cross', stress_of: RUN_ID,
      summary: { made_with: run().summary!.made_with, days: { asked: 3, tested: 3, by_status: { tested: 3 } }, cells: 16, warnings: [] },
    })
    sweeps[STRESS_ID] = {
      axes: [{ kind: 'setting', name: 'order_seconds', values: later }, { kind: 'setting', name: 'slippage', values: dearer }],
      held_out: 0.3,
      held_out_from: '2026-10-16',
      cells: later.flatMap((seconds, row) =>
        dearer.map((price) => {
          const total = Math.round((5.21 - row - 40 * price) * 100) / 100
          return { values: [seconds, price], tuning: figures(total), held_out: figures(total), whole: figures(total), money: run().summary!.money!, signals: run().summary!.signals! }
        }),
      ),
    }
    renderAt(`/backtests/${STRESS_ID}`)

    expect(await screen.findByText(/As it was run: \+5\.21%\. Each order 2 s later and €0\.01 dearer a turbo: \+3\.81%\./)).toBeInTheDocument()
    expect(screen.getByText(/^The same signals, each order filled later \(rows\) and at a worse price \(columns\)/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'The run it stresses' })).toHaveAttribute('href', `/backtests/${RUN_ID}`)
    expect(screen.getByText('Order to fill (s) ↓ · Worse price a turbo (€) →')).toBeInTheDocument()
    // The combinations, each its figure in a cell named by it, its row and its column; the run as it was, said so.
    const grid = screen.getByRole('table', { name: 'All days by order to fill (s) and worse price a turbo (€)' })
    expect(within(grid).getAllByRole('button')).toHaveLength(16)
    expect(within(grid).getByRole('button', { name: '+5.21%, As it was: 3, 0' })).toBeInTheDocument()
    // A combination pressed is chosen, and nothing is asked of the server: the sixth of the sweep (the second row, the second column).
    const user = userEvent.setup()
    const asked = () => sent.filter((request) => request.method === 'POST').map((request) => request.path)
    const sixth = within(grid).getByRole('button', { name: '+3.81%: 5, 0.01' })
    expect(sixth).toHaveAttribute('aria-pressed', 'false')
    expect(screen.queryByRole('button', { name: 'Make it a run of its own' })).not.toBeInTheDocument()
    await user.click(sixth)
    expect(sixth).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByText('Chosen: order to fill (s) 5, worse price a turbo (€) 0.01.')).toBeInTheDocument()
    expect(asked()).toEqual([])
    // Its button makes a run of it.
    await user.click(screen.getByRole('button', { name: 'Make it a run of its own' }))
    await waitFor(() => expect(asked()).toEqual([`/api/backtests/${STRESS_ID}/cells/5/run`]))
    // Nothing is chosen among worse fills.
    expect(screen.queryByText('Test of the choice')).not.toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Days shown' })).not.toBeInTheDocument()

    // And the run it stresses shows the same, its verdict too.
    renderAt(`/backtests/${RUN_ID}`)
    expect(await screen.findByRole('link', { name: 'Stress: Smoke EMA cross' })).toBeInTheDocument()
    expect(await screen.findAllByText(/As it was run: \+5\.21%/)).toHaveLength(2)
    expect(screen.getAllByText('Still above zero with each order a step later and dearer.').length).toBeGreaterThan(0)
  })

  it('says whether choosing would have worked: walk-forward and overfitting', async () => {
    const days = ['2026-10-12', '2026-10-13', '2026-10-14', '2026-10-15']
    runs[STRESS_ID] = run({
      id: STRESS_ID, kind: 'sweep', name: 'EMA lengths',
      summary: {
        made_with: run().summary!.made_with, days: { asked: 4, tested: 4, by_status: { tested: 4 } }, cells: 2, warnings: [],
        walk_forward: {
          train_days: 2, test_days: 1, days: 2, total_percent: -0.5, worst_day: -1.5, worst_drawdown: -1.5, changes: 1,
          best_in_hindsight_percent: 3.03, curve: [['2026-10-14', 1], ['2026-10-15', -0.52]],
          windows: [
            { train: ['2026-10-12', '2026-10-13'], test: ['2026-10-14', '2026-10-14'], cell: 0, values: [8], train_percent: 4.04, test_percent: 1, test_rank: 2, cells: 2 },
            { train: ['2026-10-13', '2026-10-14'], test: ['2026-10-15', '2026-10-15'], cell: 1, values: [12], train_percent: 2.5, test_percent: -1.5, test_rank: 2, cells: 2 },
          ],
        },
        pbo: { probability: 0.71, splits: 8, combinations: 70, sentence: 'Choosing the best was fitting 71 % of the time: the choice is mostly fitting.' },
        deflated_sharpe: null,
      },
    })
    sweeps[STRESS_ID] = {
      axes: [{ kind: 'input', name: 'in_0', values: [8, 12] }],
      held_out: 0.3,
      held_out_from: '2026-10-15',
      cells: [8, 12].map((length, index) => ({
        values: [length], tuning: figures(2), held_out: figures(-1), whole: figures(1), money: run().summary!.money!, signals: run().summary!.signals!,
        curve: days.map((entry, number) => [entry, index === 0 ? [2, 2, 1, -2][number] : [1, 1.5, 2, 1][number], 1] as [string, number, number]),
      })),
    }
    renderAt(`/backtests/${STRESS_ID}`)

    expect(await screen.findByText('Test of the choice')).toBeInTheDocument()
    // Its combinations are settings tried, never fills moved at random.
    expect(screen.getByText(/^The same days and signals, each combination on its own account/)).toBeInTheDocument()
    expect(screen.queryByText(/moved at random/)).not.toBeInTheDocument()
    expect(screen.getByText(/the choice is mostly fitting/)).toBeInTheDocument()
    const walk = await findPart('Walk-forward')
    expect(within(walk).getByText(/again every 1 day, made −0\.50% over the 2 days after each choice/)).toBeInTheDocument()
    // An input of the script by its title, which the run has: nothing is compiled for it.
    expect(within(walk).getByText('fast length 8')).toBeInTheDocument()
    expect(screen.queryByText(/in_0/)).not.toBeInTheDocument()
    expect(sent.some((request) => request.path.startsWith('/api/ta/scripts/'))).toBe(false)
    expect(within(walk).getByText('12 Oct to 13 Oct')).toBeInTheDocument()
    expect(within(walk).getAllByText('2 of 2')).toHaveLength(2)
    // Named in the legend (the chart's table for screen readers names it too).
    expect(within(within(walk).getByRole('list', { name: 'Legend' })).getByText('The best, known afterwards')).toBeInTheDocument()
  })
})

describe('a sweep over an input that its run left at its default', () => {
  // A run keeps the titles of the inputs it set alone: the others are read from its version of the script.
  const swept = (name: string) => {
    const pine = run().request
    if (pine.source.kind !== 'pine') throw new Error('The made-up run is one of a script')
    const axes = [{ kind: 'input' as const, name, values: [8, 12] }]
    runs[STRESS_ID] = run({
      id: STRESS_ID, kind: 'sweep', name: 'EMA lengths',
      request: {
        ...pine, kind: 'sweep', baseline: null, sweep: { axes, held_out: 0.3 },
        source: { ...pine.source, rule: { ...pine.source.rule, inputs: [] } },
      },
      summary: { made_with: run().summary!.made_with, days: { asked: 3, tested: 3, by_status: { tested: 3 } }, cells: 2, warnings: [] },
    })
    sweeps[STRESS_ID] = {
      axes, held_out: 0.3, held_out_from: '2026-10-16',
      cells: [8, 12].map((length) => ({
        values: [length], tuning: figures(length), held_out: figures(1), whole: figures(2), money: run().summary!.money!, signals: run().summary!.signals!,
      })),
    }
    renderAt(`/backtests/${STRESS_ID}`)
  }

  it('calls it by its title in the script', async () => {
    swept('in_0')

    const grid = await screen.findByRole('table', { name: /by fast length$/ })
    await userEvent.setup().click(within(grid).getAllByRole('button')[1])
    expect(screen.getByText('Chosen: fast length 12.')).toBeInTheDocument()
    expect(screen.queryByText(/in_0/)).not.toBeInTheDocument()
    // The run made of it is named by the server, which is told the title.
    await userEvent.setup().click(screen.getByRole('button', { name: 'Make it a run of its own' }))
    await waitFor(() => expect(sent.find(({ path }) => path === `/api/backtests/${STRESS_ID}/cells/1/run`)?.body).toMatchObject({ titles: { in_0: 'Fast length' } }))
  })

  it('calls it by its id when the script has no such input', async () => {
    swept('in_7')

    expect(await screen.findByRole('table', { name: /by input in_7$/ })).toBeInTheDocument()
    await waitFor(() => expect(sent.some((request) => request.path === `/api/ta/scripts/${SCRIPT.id}/versions/1`)).toBe(true))
    expect(screen.getByRole('table', { name: /by input in_7$/ })).toBeInTheDocument()
  })
})

describe('a day of a run', () => {
  const ms = (iso: string) => Date.parse(iso)
  const layer = (source: string) =>
    JSON.parse(source) as { labels: { text: string }[]; trades: { label: string; price: number; side: string }[] }

  it('draws a Pine run\'s day on Vela with its script as it ran and the run\'s signals and trades, under the run in the trail', async () => {
    renderAt(`/backtests/${RUN_ID}/days/2026-10-14`)

    expect(await screen.findByRole('heading', { name: '14 Oct 2026' })).toBeInTheDocument()
    const trail = within(screen.getAllByRole('navigation', { name: 'Breadcrumb' })[0])
    expect(await trail.findByRole('link', { name: 'Smoke EMA cross' })).toHaveAttribute('href', `/backtests/${RUN_ID}`)

    await waitFor(() => expect(velas).toHaveLength(1))
    const chart = velas[0]
    // Not live, nothing saved: the bars the script ran on, opened on those of the day.
    expect(chart.options).toMatchObject({
      symbol: 'capital:CAPITAL_US100', timeframe: '1', live: false, drawings: false, volume: false,
      visibleRange: { from: ms('2026-10-14T06:40:00Z'), to: ms('2026-10-14T07:19:00Z') },
    })
    expect(chart.deps.engines?.map((engine) => engine.language)).toEqual(['pine', 'wata-run'])
    expect(chart.settings).toContainEqual(['timezone', 'Europe/Paris'])
    // A bar cache of its own, the provider of each asset's feed registered on it.
    expect([...chart.deps.dataFeed!.providers.keys()].sort()).toEqual(['capital', 'dukascopy', 'saxo'])

    await waitFor(() => expect(chart.indicators).toHaveLength(2))
    const [script, run] = chart.indicators
    // The script, its libraries inlined, with the run's inputs by their names.
    expect(script.source).toContain('fastLength = input.int(9, "Fast length", minval = 1)')
    expect(script.options).toEqual({ id: 'script', inputs: { fastLength: 12 } })
    expect(chart.deps.dataFeed!.informed).toEqual(['capital:CAPITAL_US100'])
    // The run's own layer: its signals at their bars, its trades at the asset's price of their fills.
    expect(run.options).toEqual({ id: 'run', language: 'wata-run', title: 'The run: signals and trades' })
    expect(layer(run.source).labels.map((label) => label.text)).toEqual(['Short', 'Long ✕'])
    expect(layer(run.source).trades.map((entry) => [entry.label, entry.side, entry.price])).toEqual([
      ['#1 short', 'sell', 24855.2],
      ['+1.72%', 'buy', 24832.5],
    ])
    expect(screen.getByText(/EMA cross, version 1, with Fast length 12/)).toBeInTheDocument()
    expect(sent.some((request) => request.path === `/api/backtests/${RUN_ID}/days/2026-10-14/indicator`)).toBe(true)
    // No chart of Lightweight Charts, nor its bars.
    expect(charts).toHaveLength(0)
    expect(sent.some((request) => request.path.startsWith('/api/data/assets/capital/US100/bars'))).toBe(false)

    // The first day has none before it; the next one is a link.
    expect(screen.getByRole('button', { name: 'Day before' })).toBeDisabled()
    // The 16th had no turbo recorded: the day after the 14th that was traded is the 15th.
    await waitFor(() => expect(screen.getByRole('link', { name: 'Day after' })).toHaveAttribute('href', `/backtests/${RUN_ID}/days/2026-10-15`))
    expect(screen.getByRole('link', { name: 'Day after' })).toHaveAttribute('rel', 'next')
    // Vela's chart is not played, nor made large.
    expect(screen.queryByRole('group', { name: 'Playback' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Enlarge Capital/ })).not.toBeInTheDocument()
  })

  it('asks the AI agent about the day with the chart as it is on screen attached, and the day\'s own requests offered', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/${RUN_ID}/days/2026-10-14`)
    await waitFor(() => expect(velas[0]?.indicators).toHaveLength(2))

    const ask = await screen.findByRole('link', { name: 'Ask the AI agent about this day' })
    expect(ask).toHaveAttribute('href', `/backtests/${RUN_ID}/days/2026-10-14?agent=new`)
    await user.click(ask)

    // The day is what it is about, kept first; the chart on screen comes as a file of the operator's.
    const attached = await screen.findByRole('group', { name: 'Attached' })
    // A label this long is cut on screen (ioiti-ui 0.22): the whole of it is said to screen readers, and is its hint.
    expect(within(attached).getByText('A day of run Smoke EMA cross, 14 Oct 2026', { ignore: 'script, style, [hidden]' })).toBeInTheDocument()
    await waitFor(() => expect(sent.find((request) => request.path === '/api/agent/files')?.body).toEqual({ file: 'chart-2026-10-14.png' }))
    expect(await within(attached).findByText('2 kB')).toBeInTheDocument()
    for (const preset of ['Why did this day lose?', 'A better configuration for this day', 'A LuxAlgo indicator for this day']) {
      expect(screen.getByRole('button', { name: preset })).toBeInTheDocument()
    }
    expect(screen.getByRole('textbox', { name: 'Ask the AI agent' })).toHaveAttribute('placeholder', 'Ask about this day…')
  })

  it('draws the day again in another theme without running its script again', async () => {
    const system = stubSystemTheme(true)
    renderAt(`/backtests/${RUN_ID}/days/2026-10-14`)
    await waitFor(() => expect(velas[0]?.indicators).toHaveLength(2))

    act(() => system.set(false))

    await waitFor(() => expect(velas[0].themes).toContain('light'))
    expect(velas).toHaveLength(1)
    expect(velas[0].destroyed).toBe(false)
    // The run's marks in the new theme's tones; the script as it was.
    await waitFor(() => expect(velas[0].indicators[1].codes).toHaveLength(1))
    expect(velas[0].indicators[0].codes).toEqual([])
  })

  it('opens a trade on the chart of its turbo, brings it into view, and ends the chart\'s worker on leaving', async () => {
    const user = userEvent.setup()
    const router = renderAt(`/backtests/${RUN_ID}/days/2026-10-14`)
    await waitFor(() => expect(velas[0]?.indicators).toHaveLength(2))

    // A link to the day with the trade opened (another tab opens it so); here, a click opens it in place.
    const trade = await screen.findByRole('link', { name: '#1' })
    expect(trade).toHaveAttribute('href', `/backtests/${RUN_ID}/days/2026-10-14?trade=1`)
    await user.click(trade)
    expect(address()).toBe(`/backtests/${RUN_ID}/days/2026-10-14?trade=1`)
    expect(await screen.findByText('Trade #1: short on SG-NDX-S5')).toBeInTheDocument()
    expect(screen.getByText('the position monitor')).toBeInTheDocument()
    expect(screen.getByText('BNP-NDX-S6 BNP')).toBeInTheDocument()
    // The day's chart shows the trade, a quarter of an hour either side.
    await waitFor(() => {
      const shown = velas[0].ranges.at(-1) as { from: number; to: number }
      expect(shown.from).toBeLessThanOrEqual(ms('2026-10-14T06:51:00Z'))
      expect(shown.to).toBeGreaterThanOrEqual(ms('2026-10-14T07:07:00Z'))
    })

    // The turbo's ten-second bid, its levels drawn over it, the strategy's asset under it.
    await waitFor(() => expect(charts.filter((chart) => !chart.removed)).toHaveLength(1))
    const turbo = charts.filter((chart) => !chart.removed)[0]
    await waitFor(() => expect(seriesOf(turbo, 'Candlestick')?.markers.map((marker) => marker.text)).toEqual(['Bought 10.48', 'Sold 10.66 (+1.72%)']))
    expect(turbo.series.filter((series) => series.type === 'Line' && !series.removed).length).toBeGreaterThanOrEqual(4)
    expect(sent.some((request) => request.path.startsWith('/api/data/assets/saxo/5/bars?from=2026-10-14&to=2026-10-14&interval=10'))).toBe(true)

    // The same trade again closes it, and the day is shown whole again.
    await user.click(screen.getByRole('link', { name: '#1' }))
    expect(address()).toBe(`/backtests/${RUN_ID}/days/2026-10-14`)
    expect(screen.queryByText('Trade #1: short on SG-NDX-S5')).not.toBeInTheDocument()
    await waitFor(() => expect(velas[0].ranges.at(-1)).toEqual({ from: ms('2026-10-14T06:40:00Z'), to: ms('2026-10-14T07:19:00Z') }))

    await act(() => router.navigate('/backtests'))
    expect(velas[0].destroyed).toBe(true)
    expect(engines[0].terminated).toBe(true)
  })

  it('gives both sales of a trade sold in two parts, and the limit it was bought at', async () => {
    made = [{ ...PARTED, entry: { ...PARTED.entry, limit: limit() } }]
    runs[RUN_ID] = run({ settings: { ...run().settings, settings: { ...run().settings.settings, first_target_percent: 4, rest_stop: 'price_paid' } } })
    renderAt(`/backtests/${RUN_ID}/days/2026-10-14?trade=1`)

    expect(await screen.findByText(/, 4 at 11 \(\+4\.96%\)$/)).toBeInTheDocument()
    expect(screen.getByText(/, 6 at 10\.66 \(\+1\.72%\)$/)).toBeInTheDocument()
    expect(screen.getByText(/^Limit 10\.45, counted from the ask 10\.4: filled while it waited/)).toHaveTextContent('A model: WATA has never sent a limit.')
    await waitFor(() => expect(charts.filter((chart) => !chart.removed)).toHaveLength(1))
    const turbo = charts.filter((chart) => !chart.removed)[0]
    await waitFor(() => expect(seriesOf(turbo, 'Candlestick')?.markers.map((marker) => marker.text)).toEqual(['Bought 10.48', '4 sold 11 (+4.96%)', '6 sold 10.66 (+1.72%)']))
    // In the table of the day's trades too.
    expect(screen.getByText(/^4 at 11, then 6 at 10\.66, after/)).toBeInTheDocument()
    expect(screen.getByText('First target, then Daily profit target')).toBeInTheDocument()
  })

  it('keeps the chart of the asset for TradingView\'s signals, which no script of WATA made', async () => {
    runs[RUN_ID] = run({ request: { ...run().request, source: { kind: 'journal', signals: 12, entries: 9 } } })
    renderAt(`/backtests/${RUN_ID}/days/2026-10-14`)

    await waitFor(() => expect(charts.filter((chart) => !chart.removed)).toHaveLength(1))
    const candles = seriesOf(charts[0], 'Candlestick')!
    await waitFor(() => expect(candles.markers.length).toBeGreaterThan(0))
    expect(candles.markers.map((marker) => marker.text)).toEqual(['Short', '#1 short', '+1.72%', 'Long ✕'])
    // No script in it, and what is bought apart from what is sold.
    expect(screen.getByText(/^The asset as the strategy read it\. .* dots the sales\.$/)).toBeInTheDocument()
    expect(screen.queryByText(/^The script as it ran that day/)).not.toBeInTheDocument()
    // Minute bars of the asset, as the strategy read them.
    expect(sent.some((request) => request.path.startsWith('/api/data/assets/capital/US100/bars?from=2026-10-14&to=2026-10-14&interval=60'))).toBe(true)
    expect(sent.some((request) => request.path.endsWith('/indicator'))).toBe(false)
    expect(velas).toHaveLength(0)

    // The day can be played, from its first bar to its last, and each row says its moment: a trade's while it was held.
    expect(screen.getByRole('group', { name: 'Playback' })).toBeInTheDocument()
    const rowOf = async (part: string) => within(await findPart(part)).getAllByRole('row').find((row) => row.dataset.moment)
    expect((await rowOf('Trades'))?.dataset.moment).toBe(`${ms('2026-10-14T06:51:04Z')} ${ms('2026-10-14T07:07:10Z')}`)
    expect((await rowOf('Signals'))?.dataset.moment).toBe(String(ms('2026-10-14T06:50:00Z')))
  })

  it('draws the asset alone, saying why, when the script cannot be drawn', async () => {
    refusedIndicator[RUN_ID] = 'Version 1 of the rule\'s script is gone: nothing to draw'
    renderAt(`/backtests/${RUN_ID}/days/2026-10-14`)

    await waitFor(() => expect(charts.filter((chart) => !chart.removed)).toHaveLength(1))
    expect(await screen.findByText('The script is not drawn: Version 1 of the rule\'s script is gone: nothing to draw')).toBeInTheDocument()
    await waitFor(() => expect(seriesOf(charts[0], 'Candlestick')!.markers).toHaveLength(4))
    expect(velas).toHaveLength(0)
  })

  it('says what was drawn from where when a paper day\'s rule changed since', async () => {
    runs[RUN_ID] = run({ request: { ...run().request, source: { kind: 'ta_signals', signals: 2, rule: { id: '0123456789ab', name: 'EMA rule' } } } })
    indicatorChanges = {
      kind: 'ta_signals', exact: false, inputs_version: 2,
      inputs: [{ id: 'in_0', var: null, title: 'Fast length', value: 14 }],
      notes: ['The rule changed on 29 Oct, after this day, before WATA kept what each rule ran: drawn with version 1.'],
    }
    renderAt(`/backtests/${RUN_ID}/days/2026-10-14`)

    expect(await screen.findByText(/The rule changed on 29 Oct, after this day/)).toBeInTheDocument()
    // An input without a name, set for another version: left out, and said.
    expect(screen.getByText('Not in this version of the script: Fast length; drawn with its own values.')).toBeInTheDocument()
    await waitFor(() => expect(velas[0]?.indicators).toHaveLength(2))
    expect(velas[0].indicators[0].options).toEqual({ id: 'script', inputs: {} })
  })
})

describe('runs compared', () => {
  it('sets their figures side by side with the settings they did not share', async () => {
    renderAt(`/backtests/compare?runs=${RUN_ID},20261019-210000-bbbbbb`)

    // The comparison's table (the chart has one of its own, for screen readers).
    const table = await screen.findByRole('table', { name: 'The runs side by side' })
    expect(within(table).getByRole('link', { name: 'Stop at 10' })).toHaveAttribute('href', '/backtests/20261019-210000-bbbbbb')
    const stopRow = await within(table).findByRole('row', { name: /Stop-loss/ })
    expect(within(stopRow).getByText('-15%')).toBeInTheDocument()
    expect(within(stopRow).getByText('-10%')).toBeInTheDocument()
    expect(within(screen.getByRole('list', { name: 'Legend' })).getByText('Stop at 10')).toBeInTheDocument()
  })

  it('keeps only what differs between them when asked, and finds a row by its name', async () => {
    const user = userEvent.setup()
    renderAt(`/backtests/compare?runs=${RUN_ID},20261019-210000-bbbbbb`)

    const table = await screen.findByRole('table', { name: 'The runs side by side' })
    // Each run a column, its total under its name.
    expect(within(table).getByRole('columnheader', { name: /Smoke EMA cross/ })).toBeInTheDocument()
    expect(within(table).getByRole('row', { name: /^Asset/ })).toBeInTheDocument()

    // Its toggle and its search stand above the table (ioiti-ui 0.25), the table holding the rows alone.
    await user.click(screen.getByRole('button', { name: 'Only what differs' }))
    // The same asset for both: gone; the stop-loss they did not share stays.
    await waitFor(() => expect(within(table).queryByRole('row', { name: /^Asset/ })).not.toBeInTheDocument())
    expect(within(table).getByRole('row', { name: /Stop-loss/ })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Only what differs' }))
    await user.type(screen.getByRole('textbox', { name: 'Find a row…' }), 'drawdown')
    await waitFor(() => expect(within(table).getAllByRole('row').filter((row) => row.getAttribute('role') === 'row' && row.textContent?.includes('Worst drawdown'))).toHaveLength(1))
    expect(within(table).queryByRole('row', { name: /^Trades/ })).not.toBeInTheDocument()
  })

  it('says what raised the signals of each: a script, a rule by its name, or those WATA received', async () => {
    runs[PAPER_REPORT_ID] = paperReport()
    runs['20261019-230000-eeeeee'] = run({
      id: '20261019-230000-eeeeee', name: 'Replay', source: { kind: 'journal', script: null, from_rule: null, signals: 40 },
    })
    renderAt(`/backtests/compare?runs=${RUN_ID},${PAPER_REPORT_ID},20261019-230000-eeeeee`)

    const table = await screen.findByRole('table', { name: 'The runs side by side' })
    const signals = within(table).getByRole('row', { name: /^Signals/ })
    // Each cell named after its run, for a screen reader.
    expect(within(signals).getAllByRole('cell').map((cell) => cell.textContent?.replace(/^.*:/, ''))).toEqual([
      'EMA cross v1', 'Raised by Kernel VWAP', 'Received by WATA',
    ])
  })

  it('asks for two runs at least', async () => {
    renderAt(`/backtests/compare?runs=${RUN_ID}`)
    expect(await screen.findByText(/Tick two runs or more/)).toBeInTheDocument()
  })

  it('leaves out a run with no result', async () => {
    runs['20261019-210000-bbbbbb'] = { ...runs['20261019-210000-bbbbbb'], status: { state: 'failed' }, summary: null }
    runs['20261019-220000-dddddd'] = run({ id: '20261019-220000-dddddd', name: 'Third' })
    renderAt(`/backtests/compare?runs=${RUN_ID},20261019-210000-bbbbbb,20261019-220000-dddddd`)
    expect(await screen.findByText(/1 of the runs chosen has no result to compare/)).toBeInTheDocument()
  })
})

describe('an address that names no run', () => {
  it('says there is no such backtest, under the trail of the backtests, with the way to them', async () => {
    renderAt('/backtests/20261019-000000-ffffff')

    expect(await screen.findByRole('heading', { level: 1, name: 'No such backtest' })).toBeInTheDocument()
    expect(document.title).toBe('No such backtest · WATA Admin')
    const trail = within(screen.getAllByRole('navigation', { name: 'Breadcrumb' })[0])
    expect(trail.getByRole('link', { name: 'Backtests' })).toHaveAttribute('href', '/backtests')
    expect(trail.getByText('No such backtest')).toBeInTheDocument()
    const suggestions = within(screen.getByRole('navigation', { name: 'Helpful links' }))
    expect(suggestions.getByRole('link', { name: /^Backtests/ })).toHaveAttribute('href', '/backtests')
    expect(suggestions.getByRole('link', { name: /^New backtest/ })).toHaveAttribute('href', '/backtests/new')
    expect(screen.getByRole('link', { name: 'Back to the dashboard' })).toHaveAttribute('href', '/')
  })

  it('says the same on a day of a run that is not there', async () => {
    renderAt('/backtests/20261019-000000-ffffff/days/2026-10-14')

    expect(await screen.findByRole('heading', { level: 1, name: 'No such backtest' })).toBeInTheDocument()
  })

  it('says there is no such day when the run did not cover it, under the run in the trail', async () => {
    renderAt(`/backtests/${RUN_ID}/days/2026-10-20`)

    expect(await screen.findByRole('heading', { level: 1, name: 'No such day' })).toBeInTheDocument()
    const trail = within(screen.getAllByRole('navigation', { name: 'Breadcrumb' })[0])
    expect(trail.getByRole('link', { name: 'Smoke EMA cross' })).toHaveAttribute('href', `/backtests/${RUN_ID}`)
    const suggestions = within(screen.getByRole('navigation', { name: 'Helpful links' }))
    expect(suggestions.getByRole('link', { name: /^Smoke EMA cross/ })).toHaveAttribute('href', `/backtests/${RUN_ID}`)
  })
})
