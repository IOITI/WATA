import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ThemeProvider, ToastProvider } from 'ioiti-ui'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryRouter, RouterProvider, useLocation } from 'react-router'

import { AuthContext } from '@/features/auth/auth-context'
import { resetVela, velas } from '@/test/fakeVela'
import { PendingRemovalsProvider } from '@/features/backtests/PendingRemovalsProvider'
import type {
  AgentConversation,
  AgentConversationListed,
  AgentState,
  BacktestRunListed,
  Session,
  TaRule,
  TaScript,
  TaScriptSummary,
} from '@/lib/types'
import { listedRun } from '@/test/backtests'
import { WithTrail } from '@/test/WithTrail'

import { IndicatorsPage } from './IndicatorsPage'
import { ScriptEditorPage } from './ScriptEditorPage'

vi.mock('@luxalgo/vela', async () => (await import('@/test/fakeVela')).fakeVelaCore)
vi.mock('@luxalgo/vela-pinets', async () => (await import('@/test/fakeVela')).fakeVelaPinets)
vi.mock('lightweight-charts', async () => (await import('@/test/fakeCharts')).fakeLightweightCharts)

// CodeMirror needs a laid-out page: the editor is a plain text box here (the browser checks see the real one).
vi.mock('./editor/PineEditor', () => ({
  PineEditor: ({ value, onChange, label }: { value: string; onChange: (value: string) => void; label: string }) => (
    <textarea aria-label={label} value={value} onChange={(event) => onChange(event.target.value)} />
  ),
}))

// The worker compiles; a source containing "BROKEN" fails on its fourth line, as PineTS would say it. A test may answer its
// run itself, when it chooses.
const pine = vi.hoisted(() => ({ run: null as (() => Promise<unknown>) | null }))
vi.mock('./engine/pineWorkerClient', () => ({
  PineWorkerClient: class {
    compile = async (source: string) =>
      source.includes('BROKEN')
        ? { id: 1, ok: false, error: { message: 'Unexpected token at 4:3', line: 4, column: 3 } }
        : { id: 1, ok: true, op: 'compile', declaration: 'indicator', inputs: [] }
    run = async () => (pine.run ? pine.run() : { id: 2, ok: true, op: 'run', milliseconds: 3, bars: 10, plots: [], alerts: [], warnings: [] })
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

const EMA_SOURCE = '//@version=6\nindicator("EMA")\nplot(ta.ema(close, 20))\n'

function summary(changes: Partial<TaScriptSummary>): TaScriptSummary {
  return {
    id: '0123456789ab',
    name: 'EMA',
    kind: 'indicator',
    description: 'An average',
    pine_version: 6,
    library_name: null,
    imports: [],
    version: 2,
    versions: [
      { number: 1, saved_at: '2026-10-18T10:00:00+00:00', size: 40, sha256: 'a' },
      { number: 2, saved_at: '2026-10-19T10:00:00+00:00', size: 44, sha256: 'b' },
    ],
    created_at: '2026-10-18T10:00:00+00:00',
    updated_at: '2026-10-19T10:00:00+00:00',
    ...changes,
  }
}

const EMA: TaScript = { ...summary({}), source: EMA_SOURCE }
const HELPERS = summary({
  id: 'aaaaaaaaaaaa', name: 'Helpers', kind: 'library', library_name: 'Helpers', description: '', version: 1,
})
// A script Claude made through the admin's MCP endpoint.
const DOUBLED = summary({
  id: 'bbbbbbbbbbbb', name: 'Doubled', description: '', version: 1,
  imports: [{ user: 'someone', name: 'Helpers', version: 1, alias: 'h' }], made_by: 'claude',
})

// A conversation of the AI agent about EMA: a new version of it and a change to a rule that runs it.
const CONVERSATION_ID = '20261028-080000-a1b2c3'
const AGENT: AgentState = {
  enabled: true, model: 'claude-opus-5-5', model_label: 'Claude Opus 5.5', key: true, pause: null, started: true,
  month: { month: '2026-10', spent_usd: 0.1, budget_usd: 50 }, under_way: [], conversations: 1,
  limits: { tool_calls: 60, backtests: 8, request_usd: 5, running: 2 },
}
const ABOUT_EMA = { kind: 'script', id: EMA.id, label: 'EMA', version: 2 } as const
const LISTED: AgentConversationListed = {
  id: CONVERSATION_ID, title: 'Improve it', subject: ABOUT_EMA, status: 'idle', model: 'claude-opus-5-5',
  created_at: '2026-10-28T08:00:00Z', updated_at: '2026-10-28T08:05:00Z', requests: 1, cost_usd: 0.1, outcome: 'done', error: null,
}
const PROPOSING: AgentConversation = {
  id: CONVERSATION_ID, title: 'Improve it', subject: ABOUT_EMA, status: 'idle', model: 'claude-opus-5-5',
  created_at: LISTED.created_at, updated_at: LISTED.updated_at, usage: {}, cost_usd: 0.1, error: null, pending: null,
  requests: [{
    index: 0, prompt: 'Improve it', shared: ABOUT_EMA, asked_at: '2026-10-28T08:00:00Z', started_at: '2026-10-28T08:00:01Z',
    ended_at: '2026-10-28T08:05:00Z', status: 'done', detail: null, steps: [],
    answer: { text: 'Two changes.', model: 'claude-opus-5-5', stop_reason: 'end_turn' },
    proposals: ['p0a1b2c3d', 'p1a1b2c3d'], runs: [], cost_usd: 0.1, feedback: null,
  }],
  proposals: [
    {
      id: 'p0a1b2c3d', kind: 'script', request: 0, created_at: '2026-10-28T08:04:00Z', status: 'proposed',
      title: 'A slower fast line', rationale: 'It traded less noise.', script: { id: EMA.id, name: 'EMA', base_version: 2 },
      draft: { id: 'eeeeeeeeeeee', name: 'EMA by Claude', version: 1 }, lines: { added: 1, removed: 1 },
    },
    {
      id: 'p1a1b2c3d', kind: 'rule', request: 0, created_at: '2026-10-28T08:04:30Z', status: 'proposed',
      title: 'A longer history', rationale: 'Its averages need it.',
      rule: { id: 'r1', name: 'EMA rule', mode: 'shadow', script_id: EMA.id, script_version: 2 },
      changes: { history_days: { before: null, after: 5 } },
    },
  ],
}

// The rules that run EMA: a live one on its first version, one in shadow on its newest.
function rule(changes: Partial<TaRule>): TaRule {
  return {
    id: 'r00000000001', name: 'EMA live', asset: { provider: 'capital', key: 'US100' }, side: 'bid',
    bars: { type: 'time', timeframe: '1' }, script: { id: EMA.id, version: 1, sha256: 'a' }, libraries: [],
    inputs: [], alerts: [{ title: 'Up', action: 'long' }], alert_calls: 'ignore', confidence_plot: null, indice: 'us100',
    mode: 'live', created_at: '2026-10-18T10:00:00+00:00', updated_at: '2026-10-18T10:00:00+00:00',
    mode_changed_at: '2026-10-18T10:00:00+00:00', script_name: 'EMA', latest: { script: 2, libraries: {} }, ...changes,
  }
}
const RULES: TaRule[] = [
  rule({}),
  rule({ id: 'r00000000002', name: 'EMA in shadow', mode: 'shadow', script: { id: EMA.id, version: 2, sha256: 'b' } }),
  // A rule of Doubled, whose library is Helpers at its first version.
  rule({ id: 'r00000000003', name: 'Doubled off', mode: 'off', script: { id: DOUBLED.id, version: 1, sha256: 'c' },
    libraries: [{ id: HELPERS.id, version: 1, sha256: 'd', name: 'Helpers' }] }),
]

/** EMA's runs: one of each version, the newest passing every check it is held to. */
const PASSING = { days: 25, repetitions: 100, beaten: 97, trades: 40, sample: 'few' as const, edge: {
  horizons: [{ minutes: 15, signals: 60, mean_bp: 6, hit_rate: 60, t: 3.1, independent: 30, random_mean_bp: 0.2, beaten: 98 }], unpriced: 0 },
  rests_on: { trades: 40, flags: {}, trades_priced_off_quotes: 0, share_percent: 0, funds_refused: 0, partial_days: [] } }
const RUNS: BacktestRunListed[] = [
  listedRun({ id: '20261020-090000-aaaaaa', name: 'EMA v2 in October', source: { kind: 'pine', script: { id: EMA.id, version: 2, name: 'EMA' }, from_rule: null, signals: null },
    headline: { ...listedRun().headline!, ...PASSING } }),
  // 3 trades over 3 days, 85 % of 20 random runs beaten: it fails.
  listedRun({ id: '20261019-090000-bbbbbb', name: 'EMA v1 in October', source: { kind: 'pine', script: { id: EMA.id, version: 1, name: 'EMA' }, from_rule: null, signals: null },
    headline: { ...listedRun().headline!, days: 3, repetitions: 20 } }),
]
/** A stress of the newest that holds: each order a step later and dearer still above zero. */
const STRESSED: BacktestRunListed = listedRun({
  id: '20261020-100000-cccccc', name: 'Stress: EMA v2 in October', kind: 'sweep', stress_of: RUNS[0].id,
  source: { kind: 'pine', script: { id: EMA.id, version: 2, name: 'EMA' }, from_rule: null, signals: null },
  headline: { ...listedRun().headline!, grid: {
    axes: [{ kind: 'setting', name: 'order_seconds', values: [1, 3] }, { kind: 'setting', name: 'slippage', values: [0, 0.01] }],
    cells: [[1, 0, 4], [1, 0.01, 3], [3, 0, 2], [3, 0.01, 1.2]].map(([order, slip, total]) => ({
      values: [order, slip], tuning: null, held_out: null, whole: { total_percent: total, days: 25 } })) } },
})

/** EMA's newest version as a rule: it draws an event, and raises no alert. */
const RULE_CHECK = {
  digest: 'a'.repeat(64), about: { script: { id: EMA.id, version: 2 } }, checked_at: '2026-10-31T20:00:00Z', kind: 'indicator',
  pine_version: 6, alerts: [], alert_calls: [], plots: [], whole_because: null, tradingview_rules: [], tested: null, tests: [],
  candidates: [{ title: 'Up', condition: 'up', call: 'plotshape', line: 3, at: { line: 3, where: 'after' }, risks: [] }],
  findings: [{
    id: 'no-alerts', area: 'alerts', level: 'blocks', fix: 'Add an alertcondition() on each event a rule should act on.',
    message: 'Nothing in it can become a signal: it has no alertcondition() and no alert(). It draws 1 event an alert could be raised on: “Up”.',
    places: [], count: 1, excerpt: null, through: null,
  }],
  verdict: 'needs_alerts',
}
const RULE_CHECKS_STATE = { available: true, queued: [], testing: null, this_hour: 0, an_hour: 6, checking: 0, last_refusal: null }

let sent: { method: string; path: string; body: unknown }[] = []
/** The assets the fake server lists (the editor's test offers them), and the minute bars it has of the index. */
let assets: unknown[] = []
let bars: (number | null)[][] = []
/** What the fake server keeps of the scripts beside their code: stars, families, How it works, pictures. */
let favourites = new Set<string>()
let families = new Map<string, string>()
let pictures = new Set<string>()
let hows: { text: string; revision: number; by: string; at: string; from: null }[] = []
let howConflict = false

/** A script as the fake server gives it, with what it keeps beside its code. */
function detailed<T extends TaScriptSummary>(script: T): T {
  const how = hows[hows.length - 1]
  return {
    ...script, favourite: favourites.has(script.id), family: families.get(script.id) ?? null,
    picture: pictures.has(script.id) ? `/api/ta/scripts/${script.id}/picture?v=1` : null, own_picture: pictures.has(script.id),
    how: script.id === EMA.id && how ? { revision: how.revision, by: how.by, at: how.at, from: null, size: how.text.length } : null,
  }
}

function serve({ saveConflict = false, deleteConflict = false } = {}) {
  sent = []
  const json = (body: unknown, status = 200) =>
    new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init: RequestInit = {}) => {
      const method = init.method ?? 'GET'
      const url = new URL(path, 'http://admin.test')
      const body = typeof init.body === 'string' ? JSON.parse(init.body) : undefined
      sent.push({ method, path: url.pathname, body })
      if (url.pathname === '/api/ta/scripts' && method === 'GET') return json({ items: [EMA, HELPERS, DOUBLED].map(detailed) })
      if (url.pathname === '/api/ta/scripts/favourites' && method === 'POST') {
        const asked = body as { ids: string[]; favourite: boolean }
        for (const id of asked.ids) {
          if (asked.favourite) favourites.add(id)
          else favourites.delete(id)
        }
        return json({ changed: asked.ids, kept: [] })
      }
      if (url.pathname === `/api/ta/scripts/${EMA.id}/family` && method === 'PUT') {
        const family = (body as { family: string | null }).family
        if (family) families.set(EMA.id, family)
        else families.delete(EMA.id)
        return json(detailed(EMA))
      }
      if (url.pathname === `/api/ta/scripts/${EMA.id}/picture` && method === 'PUT') {
        pictures.add(EMA.id)
        return json(detailed(EMA))
      }
      if (url.pathname === `/api/ta/scripts/${EMA.id}/how-it-works/history`) return json({ items: [...hows].reverse() })
      if (url.pathname === `/api/ta/scripts/${EMA.id}/how-it-works` && method === 'GET') {
        return json(hows[hows.length - 1] ?? { text: '', revision: 0, by: null, at: null, from: null })
      }
      if (url.pathname === `/api/ta/scripts/${EMA.id}/how-it-works` && method === 'PUT') {
        const asked = body as { text: string; revision: number }
        const current = hows.length
        if (howConflict && asked.revision !== current + 1) {
          // Another's revision came first, once.
          howConflict = false
          hows.push({ text: 'Theirs.', revision: current + 1, by: 'agent:20261103-090000-a1b2c3', at: '2026-11-03T09:00:00Z', from: null })
          return json({ detail: `Its How it works was saved meanwhile (revision ${current + 1}, you started from ${asked.revision}): read it again` }, 409)
        }
        if (asked.revision !== current) return json({ detail: 'Its How it works was saved meanwhile' }, 409)
        hows.push({ text: asked.text, revision: current + 1, by: 'operator', at: '2026-11-03T10:00:00Z', from: null })
        return json(hows[hows.length - 1])
      }
      if (url.pathname === '/api/luxalgo/status') return json({ enabled: false })
      if (url.pathname === '/api/ta/scripts' && method === 'POST') {
        return json({ ...EMA, id: 'cccccccccccc', name: (body as { name: string }).name, version: 1 }, 201)
      }
      if (url.pathname === `/api/ta/scripts/${EMA.id}` && method === 'GET') return json(detailed(EMA))
      if (url.pathname === `/api/ta/scripts/${HELPERS.id}` && method === 'GET') {
        return json({ ...HELPERS, source: '//@version=6\nlibrary("Helpers")\nexport double(float x) => x * 2\n' })
      }
      const version = /^\/api\/ta\/scripts\/[0-9a-f]+\/versions\/(\d+)$/.exec(url.pathname)
      if (version && method === 'GET') {
        const number = Number(version[1])
        const entry = EMA.versions.find((candidate) => candidate.number === number)
        return json({ ...entry, source: number === EMA.version ? EMA_SOURCE : EMA_SOURCE.replace('20', '10') })
      }
      if (url.pathname === `/api/ta/scripts/${EMA.id}` && method === 'PUT') {
        if (saveConflict) {
          return json({ detail: 'The script was saved meanwhile (version 3, not 2): reload it, or save yours as a copy' }, 409)
        }
        const update = body as { source: string; name: string }
        return json({ ...EMA, ...update, version: 3 })
      }
      if (url.pathname === `/api/ta/scripts/${HELPERS.id}` && method === 'DELETE') {
        return deleteConflict ? json({ detail: "'Helpers' is used by the script 'Doubled'" }, 409) : json(null, 204)
      }
      if (url.pathname.endsWith('/duplicate')) return json({ ...EMA, id: 'dddddddddddd', name: (body as { name: string }).name }, 201)
      if (url.pathname.startsWith('/api/ta/libraries/')) return json({ detail: 'No library' }, 404)
      if (url.pathname === '/api/ta/rule-checks') {
        return json({ scripts: { [EMA.id]: { verdict: 'needs_alerts', checked_at: null, counts: { blocks: 1 }, candidates: 1, tested_at: null,
          tested_bars: null, worst: { id: 'no-alerts', level: 'blocks', message: RULE_CHECK.findings[0].message }, version: 2 } }, rules: {}, state: RULE_CHECKS_STATE })
      }
      if (/^\/api\/ta\/rules\/[0-9a-z]+\/rule-check$/.test(url.pathname) && method === 'POST') return json(RULE_CHECKS_STATE, 202)
      if (/^\/api\/ta\/scripts\/[0-9a-f]+\/versions\/\d+\/rule-check$/.test(url.pathname)) {
        return method === 'POST'
          ? json({ ...RULE_CHECKS_STATE, queued: [{ about: RULE_CHECK.about, settings: {}, asked_at: 'now' }] }, 202)
          : json({ report: RULE_CHECK, state: RULE_CHECKS_STATE })
      }
      if (url.pathname === '/api/data/assets') return json({ timezone: 'Europe/Paris', seen: 'all', items: assets, truncated: false, max: 5000, saxo_error: null })
      if (url.pathname === '/api/data/assets/capital/US100' && bars.length > 0) {
        return json({ asset: assets[0], timezone: 'Europe/Paris', first_day: '2026-10-01', last_day: '2026-10-21' })
      }
      if (url.pathname === '/api/data/assets/capital/US100/bars' && bars.length > 0) return json({ bars })
      if (url.pathname === '/api/ta/rules') {
        return json({ revision: 'r1', rules: RULES, indices: ['us100'], instruments: [{ epic: 'US100', label: 'us100' }], engine_history_days: 1, engine_restart_time: '21:15' })
      }
      if (url.pathname === '/api/backtests' && method === 'GET') {
        const script = url.searchParams.get('script')
        const runs = [STRESSED, ...RUNS].filter((run) => !script || run.source.script?.id === script)
        return json({ items: runs, storage: { runs: { count: runs.length, bytes: 1000 }, former: { count: 0, bytes: 0 } }, remaking: null })
      }
      if (url.pathname === '/api/backtests/paper') return json({ rules: {} })
      if (url.pathname === '/api/agent') return json(AGENT)
      if (url.pathname === '/api/agent/conversations' && method === 'GET') return json({ items: [LISTED] })
      if (url.pathname === `/api/agent/conversations/${CONVERSATION_ID}`) return json(PROPOSING)
      return json({ detail: `Not served in this test: ${method} ${url.pathname}` }, 404)
    }),
  )
}

function Address() {
  const location = useLocation()
  return (
    <>
      <output data-testid="address">{location.pathname}</output>
      <output data-testid="query">{location.search}</output>
    </>
  )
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
      { path: '/ta/indicators', element: page(<IndicatorsPage />) },
      { path: '/ta/indicators/new', element: page(<ScriptEditorPage />) },
      { path: '/ta/indicators/:id', element: page(<ScriptEditorPage />) },
      { path: '/login', element: <p>Sign in</p> },
    ],
    { initialEntries: [address] },
  )
  render(
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <ToastProvider>
          <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
            <PendingRemovalsProvider>
              <RouterProvider router={router} />
            </PendingRemovalsProvider>
          </AuthContext.Provider>
        </ToastProvider>
      </ThemeProvider>
    </QueryClientProvider>,
  )
  return router
}

/** The row of the list whose script has this name (other rows may link to it). */
function rowOf(name: string): HTMLElement {
  const row = screen.getAllByRole('row').find((candidate) => candidate.querySelector('td a')?.textContent === name)
  if (!row) throw new Error(`No row for ${name}`)
  return row
}

beforeEach(() => {
  assets = []
  bars = []
  pine.run = null
  favourites = new Set()
  families = new Map()
  pictures = new Set()
  hows = []
  howConflict = false
  resetVela()
  serve()
})
afterEach(() => {
  vi.unstubAllGlobals()
})

describe('the Indicators page', () => {
  it('says of each script the rules that run it and its backtests, each leading to its tab', async () => {
    renderAt('/ta/indicators')

    const ema = await screen.findByRole('link', { name: '1 live · 1 in shadow' })
    expect(ema).toHaveAttribute('href', `/ta/indicators/${EMA.id}?tab=rules`)
    // Its runs, and how many pass every check their page holds them to.
    expect(within(rowOf('EMA')).getByRole('link', { name: '2 runs, 1 passing' })).toHaveAttribute('href', `/ta/indicators/${EMA.id}?tab=backtests`)
    // A library is run by the rules that import it, and never backtested alone.
    expect(within(rowOf('Helpers')).getByRole('link', { name: '1 off' })).toBeInTheDocument()
    expect(within(rowOf('Helpers')).queryByText(/run/)).toBeNull()
    expect(within(rowOf('Doubled')).getByText('No run')).toBeInTheDocument()
  })

  it('says of each script whether its newest version can be a signal rule, leading to its "As a rule" tab', async () => {
    renderAt('/ta/indicators')

    expect(await screen.findByRole('link', { name: 'EMA as a rule: Needs alerts' })).toHaveAttribute('href', `/ta/indicators/${EMA.id}?tab=rule`)
    // A library is a rule through the scripts importing it; a script whose report is being made says so.
    expect(within(rowOf('Helpers')).getByText('Through its scripts')).toBeInTheDocument()
    expect(within(rowOf('Doubled')).getByText('Checking…')).toBeInTheDocument()
  })

  it('lists the scripts, their kind, and which scripts use a library', async () => {
    renderAt('/ta/indicators')

    expect(await screen.findByRole('link', { name: 'EMA' })).toHaveAttribute('href', `/ta/indicators/${EMA.id}`)
    // A library says who imports it, and a script what it imports, each a link to the other.
    const helpers = rowOf('Helpers')
    expect(within(helpers).getByText('library("Helpers")')).toBeInTheDocument()
    expect(within(helpers).getByRole('link', { name: 'Doubled' })).toHaveAttribute('href', `/ta/indicators/${DOUBLED.id}`)
    expect(within(rowOf('Doubled')).getByRole('link', { name: 'Helpers' })).toHaveAttribute('href', `/ta/indicators/${HELPERS.id}`)
    expect(within(rowOf('EMA')).getByText('None')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Download EMA as a .pine file' })).toHaveAttribute(
      'href',
      `/api/ta/scripts/${EMA.id}/source.pine`,
    )
    expect(screen.getByRole('link', { name: 'Open EMA in Charts' })).toHaveAttribute('href', `/ta/charts?script=${EMA.id}`)
    expect(screen.getByRole('link', { name: 'Backtest EMA' })).toHaveAttribute('href', `/backtests/new?script=${EMA.id}&version=2`)
    // A library is not opened on a chart by itself, nor backtested.
    expect(screen.queryByRole('link', { name: 'Open Helpers in Charts' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Backtest Helpers' })).not.toBeInTheDocument()
    // Claude's script says so beside its name.
    expect(within(rowOf('Doubled')).getByText('Claude')).toBeInTheDocument()
    expect(within(rowOf('EMA')).queryByText('Claude')).toBeNull()
    // A new script is a page: its buttons are links, which can be opened in another tab.
    expect(screen.getByRole('link', { name: 'New indicator' })).toHaveAttribute('href', '/ta/indicators/new?kind=indicator')
    expect(screen.getByRole('link', { name: 'New strategy' })).toHaveAttribute('href', '/ta/indicators/new?kind=strategy')
    expect(screen.getByRole('link', { name: 'New library' })).toHaveAttribute('href', '/ta/indicators/new?kind=library')
  })

  it('asks before deleting, and says why a library still imported is kept', async () => {
    serve({ deleteConflict: true })
    const user = userEvent.setup()
    renderAt('/ta/indicators')

    await user.click(await screen.findByRole('button', { name: 'Delete Helpers' }))
    const dialog = await screen.findByRole('dialog', { name: 'Delete Helpers?' })
    await user.click(within(dialog).getByRole('button', { name: 'Delete' }))

    expect(await within(dialog).findByText("It cannot be deleted: 'Helpers' is used by the script 'Doubled'.")).toBeInTheDocument()
    expect(sent.some((request) => request.method === 'DELETE' && request.path === `/api/ta/scripts/${HELPERS.id}`)).toBe(true)
  })

  it('duplicates a script under the name given, and opens the copy', async () => {
    const user = userEvent.setup()
    renderAt('/ta/indicators')

    await user.click(await screen.findByRole('button', { name: 'Duplicate EMA' }))
    const dialog = await screen.findByRole('dialog', { name: 'Duplicate EMA' })
    const name = within(dialog).getByRole('textbox')
    await user.clear(name)
    await user.type(name, 'EMA fifty')
    await user.click(within(dialog).getByRole('button', { name: 'Duplicate' }))

    await waitFor(() => expect(screen.getByTestId('address')).toHaveTextContent('/ta/indicators/dddddddddddd'))
    expect(sent.find((request) => request.path.endsWith('/duplicate'))?.body).toEqual({ name: 'EMA fifty' })
  })

  it('imports .pine files dropped on it one after the other, libraries first, each with its outcome', async () => {
    renderAt('/ta/indicators')
    const zone = await screen.findByRole('button', { name: /^Drop \.pine files here/ })
    const script = new File(['//@version=6\nindicator("Mine")\nimport someone/Kit/1 as k'], 'mine.pine', { type: 'text/plain' })
    const library = new File(['//@version=6\nlibrary("Kit")'], 'kit.pine', { type: 'text/plain' })

    fireEvent.drop(zone, { dataTransfer: { files: [script, library] } })

    await waitFor(() => expect(screen.getAllByText('Imported')).toHaveLength(2))
    expect(sent.filter((request) => request.method === 'POST').map((request) => (request.body as { name: string }).name)).toEqual(['Kit', 'Mine'])
    expect(screen.getAllByRole('link', { name: 'Open' })[0]).toHaveAttribute('href', '/ta/indicators/cccccccccccc')
    // Several stay on the page, listed.
    expect(screen.getByTestId('address')).toHaveTextContent(/^\/ta\/indicators$/)
  })
})

describe("the Indicators page's stars, families and pictures", () => {
  const query = () => screen.getByTestId('query').textContent

  it('stars a script, and narrows the list to the favourites or a family in its address', async () => {
    const user = userEvent.setup()
    families.set(EMA.id, 'Trend')
    renderAt('/ta/indicators')

    await screen.findByRole('link', { name: 'EMA' })
    await user.click(within(rowOf('EMA')).getByRole('button', { name: 'Add “EMA” to favourites' }))
    expect(sent).toContainEqual({ method: 'POST', path: '/api/ta/scripts/favourites', body: { ids: [EMA.id], favourite: true } })
    expect(await within(rowOf('EMA')).findByRole('button', { name: 'Remove “EMA” from favourites' })).toHaveAttribute('aria-pressed', 'true')
    // Its family beside its name.
    expect(within(rowOf('EMA')).getByText('Trend')).toBeInTheDocument()

    const narrow = screen.getByRole('group', { name: 'Narrow the list' })
    await user.selectOptions(within(narrow).getByRole('combobox', { name: 'Favourites' }), 'yes')
    expect(query()).toBe('?favourite=yes')
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Doubled' })).not.toBeInTheDocument())
    expect(screen.getByRole('link', { name: 'EMA' })).toBeInTheDocument()

    await user.click(within(narrow).getByRole('link', { name: 'Every script' }))
    await user.selectOptions(within(screen.getByRole('group', { name: 'Narrow the list' })).getByRole('combobox', { name: 'Family' }), 'Trend')
    expect(query()).toBe('?family=Trend')
    expect(screen.getByRole('link', { name: 'EMA' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Helpers' })).not.toBeInTheDocument()
  })

  it('takes a picture chosen on its thumbnail, and shows the scripts as cards', async () => {
    const user = userEvent.setup()
    renderAt('/ta/indicators')

    await screen.findByRole('link', { name: 'EMA' })
    const row = rowOf('EMA')
    expect(within(row).getByRole('button', { name: 'Add a picture of EMA' })).toBeInTheDocument()
    const input = row.querySelector('input[type="file"]') as HTMLInputElement
    await user.upload(input, new File(['png'], 'ema.png', { type: 'image/png' }))
    await waitFor(() => expect(sent.some((call) => call.method === 'PUT' && call.path === `/api/ta/scripts/${EMA.id}/picture`)).toBe(true))
    expect(await screen.findByRole('img', { name: 'The picture of EMA' })).toHaveAttribute('src', `/api/ta/scripts/${EMA.id}/picture?v=1`)

    await user.click(screen.getByRole('link', { name: 'Cards' }))
    expect(query()).toBe('?view=cards')
    const cards = within(await screen.findByRole('list', { name: 'Scripts' }))
    expect(cards.getAllByRole('listitem')).toHaveLength(3)
    expect(cards.getByRole('link', { name: 'EMA' })).toHaveAttribute('href', `/ta/indicators/${EMA.id}`)
    expect(cards.getByRole('button', { name: 'Change the picture of EMA' })).toBeInTheDocument()
  })
})

describe("a script's Chart and How it works", () => {
  const query = () => screen.getByTestId('query').textContent

  it('draws its draft beside its code, in place as either editor changes it, and takes the chart as its picture', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}?tab=chart`)

    // Built as its first rule runs it (loaded when the tab is first shown), given the draft once it compiled: slow
    // when every test file runs at once.
    const slow = { timeout: 5_000 }
    await waitFor(() => expect(velas).toHaveLength(1), slow)
    expect(velas[0].options).toMatchObject({ symbol: 'capital:CAPITAL_US100', timeframe: '1', live: false })
    await waitFor(() => expect(velas[0].indicators).toHaveLength(1), slow)
    expect(velas[0].indicators[0].source).toContain('ta.ema(close, 20)')

    const beside = screen.getByRole('textbox', { name: 'Pine source of EMA, beside its chart' })
    await user.clear(beside)
    await user.type(beside, '//@version=6\nindicator("EMA")\nplot(ta.ema(close, 50))\n')
    await waitFor(() => expect(velas[0].indicators[0].codes.at(-1)).toContain('ta.ema(close, 50)'), slow)
    // One chart: a draft is given in place, never built again.
    expect(velas).toHaveLength(1)
    expect(screen.getByText(/Your draft, unsaved/)).toBeInTheDocument()

    // The Editor's is the same draft, kept by the page's Save.
    await user.click(screen.getByRole('link', { name: 'Editor' }))
    expect(screen.getByRole('textbox', { name: 'Pine source of EMA' })).toHaveValue('//@version=6\nindicator("EMA")\nplot(ta.ema(close, 50))\n')
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()

    await user.click(screen.getByRole('link', { name: 'Chart' }))
    await user.click(await screen.findByRole('button', { name: 'Take as picture' }))
    await waitFor(() => expect(sent.some((call) => call.method === 'PUT' && call.path === `/api/ta/scripts/${EMA.id}/picture`)).toBe(true), slow)
    expect(await screen.findByRole('button', { name: 'Remove the picture' })).toBeInTheDocument()
  }, 20_000)

  it('says what it does, written and saved as a new revision, another one first said, and any one put back', async () => {
    const user = userEvent.setup()
    hows = [{ text: '# EMA\n\nAn **average** of the close.', revision: 1, by: 'operator', at: '2026-11-02T10:00:00Z', from: null }]
    renderAt(`/ta/indicators/${EMA.id}?tab=how`)

    expect(await screen.findByText('average')).toBeInTheDocument()
    expect(screen.getByText(/Written by you/)).toHaveTextContent('revision 1')

    await user.click(screen.getByRole('button', { name: 'Edit' }))
    const text = screen.getByRole('textbox', { name: 'Its text, in Markdown' })
    // Another tab keeps what is being written; leaving the page asks first.
    await user.type(text, ' Fast.')
    await user.click(screen.getByRole('link', { name: 'Rules' }))
    await user.click(screen.getByRole('link', { name: 'How it works' }))
    expect(screen.getByRole('textbox', { name: 'Its text, in Markdown' })).toHaveValue('# EMA\n\nAn **average** of the close. Fast.')

    // Another's revision saved meanwhile: said, the text kept, saved over it once asked.
    howConflict = true
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Saved meanwhile')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Its text, in Markdown' })).toHaveValue('# EMA\n\nAn **average** of the close. Fast.')
    await user.click(screen.getByRole('button', { name: 'Save mine over it' }))
    expect(await screen.findByText(/Fast\./)).toBeInTheDocument()
    expect(sent.filter((call) => call.method === 'PUT' && call.path.endsWith('/how-it-works')).map((call) => call.body)).toEqual([
      { text: '# EMA\n\nAn **average** of the close. Fast.', revision: 1 },
      { text: '# EMA\n\nAn **average** of the close. Fast.', revision: 2 },
    ])

    // Its revisions, the agent's among them, any one put back as the newest.
    const button = screen.getByRole('button', { name: 'Its revisions' })
    expect(button).toHaveAttribute('aria-expanded', 'false')
    await user.click(button)
    const revisions = await screen.findByRole('list', { name: 'Its revisions' })
    expect(within(revisions).getByRole('link', { name: 'the AI agent' })).toHaveAttribute('href', '/agent/20261103-090000-a1b2c3')
    const first = within(revisions).getByText('Revision 1').closest('li') as HTMLElement
    await user.click(within(first).getByRole('button', { name: 'Put this one back' }))
    await waitFor(() => expect(sent.filter((call) => call.method === 'PUT' && call.path.endsWith('/how-it-works')).at(-1)?.body)
      .toEqual({ text: '# EMA\n\nAn **average** of the close.', revision: 3 }))
    expect(query()).toBe('?tab=how')

    // Put away, they are gone from the page once folded.
    await user.click(screen.getByRole('button', { name: 'Hide its revisions' }))
    await waitFor(() => expect(screen.queryByRole('list', { name: 'Its revisions' })).toBeNull())
  })

  it('asks before leaving with a How it works being written', async () => {
    const user = userEvent.setup()
    const router = renderAt(`/ta/indicators/${EMA.id}?tab=how`)

    await user.click(await screen.findByRole('button', { name: 'Write it' }))
    await user.type(screen.getByRole('textbox', { name: 'Its text, in Markdown' }), 'It averages.')
    await router.navigate('/ta/indicators')
    expect(await screen.findByRole('dialog', { name: 'Leave without saving?' })).toHaveTextContent(
      'Its How it works has changes. Nothing of them has been saved.',
    )
  })
})

/** What is done with a script besides saving it, behind its page's one button. */
async function openActions(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: 'Actions' }))
  return within(await screen.findByRole('menu', { name: 'Actions on EMA' }))
}

describe('the script editor', () => {
  it('leads to the next steps of the script as saved: its chart, a backtest, a signal rule', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}`)

    const editor = await screen.findByRole('textbox', { name: 'Pine source of EMA' })
    const menu = await openActions(user)
    expect(menu.getByRole('menuitem', { name: 'Open in Charts' })).toHaveAttribute('href', `/ta/charts?script=${EMA.id}`)
    expect(menu.getByRole('menuitem', { name: 'Backtest version 2' })).toHaveAttribute('href', `/backtests/new?script=${EMA.id}&version=2`)
    expect(menu.getByRole('menuitem', { name: 'New signal rule' })).toHaveAttribute('href', `/ta/signals?new=${EMA.id}`)
    await user.keyboard('{Escape}')

    // With changes not saved, each says that it takes the version saved last.
    await user.type(editor, '// tuned')
    const draft = await openActions(user)
    expect(draft.getByRole('menuitem', { name: /^Backtest version 2/ })).toHaveTextContent('The version saved last, without your changes')
  })

  it('saves a changed source as a new version, naming the version it started from', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}`)

    const editor = await screen.findByRole('textbox', { name: 'Pine source of EMA' })
    expect(screen.getByRole('button', { name: 'Saved' })).toBeDisabled()
    await user.type(editor, '// tuned')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(sent.some((request) => request.method === 'PUT')).toBe(true))
    expect(sent.find((request) => request.method === 'PUT')?.body).toMatchObject({
      base_version: 2,
      source: `${EMA_SOURCE}// tuned`,
      name: 'EMA',
    })
    expect(await screen.findByRole('button', { name: 'Saved' })).toBeDisabled()
  })

  it('asks before a script with changes is left, and lets a session that ended go to the sign-in', async () => {
    const user = userEvent.setup()
    const router = renderAt(`/ta/indicators/${EMA.id}`)

    await user.type(await screen.findByRole('textbox', { name: 'Pine source of EMA' }), '// tuned')
    await router.navigate('/ta/indicators')
    const dialog = await screen.findByRole('dialog', { name: 'Leave without saving?' })
    expect(dialog).toHaveTextContent('The script has changes. Nothing of it has been saved.')
    await user.click(within(dialog).getByRole('button', { name: 'Stay on this page' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(screen.getByTestId('address')).toHaveTextContent(`/ta/indicators/${EMA.id}`)

    await router.navigate('/login')
    expect(await screen.findByText('Sign in')).toBeInTheDocument()
  })

  it("holds back a new version the AI agent proposed while the editor has changes, not a rule's change", async () => {
    const user = userEvent.setup()
    const router = renderAt(`/ta/indicators/${EMA.id}`)

    await user.type(await screen.findByRole('textbox', { name: 'Pine source of EMA' }), '// tuned')
    await router.navigate(`/ta/indicators/${EMA.id}?agent=${CONVERSATION_ID}`)

    const version = await screen.findByRole('region', { name: 'Proposal: A slower fast line' })
    expect(within(version).getByRole('button', { name: 'Save as version 3' })).toBeDisabled()
    const rule = screen.getByRole('region', { name: 'Proposal: A longer history' })
    expect(within(rule).getByRole('button', { name: 'Change the rule' })).toBeEnabled()
  })

  it('offers to reload or to save as a copy when another save came first', async () => {
    serve({ saveConflict: true })
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}`)

    await user.type(await screen.findByRole('textbox', { name: 'Pine source of EMA' }), '// mine')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Changed elsewhere')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Save these changes as a copy' }))

    await waitFor(() => expect(screen.getByTestId('address')).toHaveTextContent('/ta/indicators/cccccccccccc'))
    expect(sent.find((request) => request.method === 'POST')?.body).toMatchObject({
      name: 'EMA (copy)',
      source: `${EMA_SOURCE}// mine`,
    })
  })

  it('sets a version beside the text being edited, across the screen', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}`)

    await screen.findByRole('textbox', { name: 'Pine source of EMA' })
    await user.click((await openActions(user)).getByRole('menuitem', { name: 'Versions' }))
    const dialog = await screen.findByRole('dialog', { name: 'Versions of EMA' })
    // As wide as the screen allows: two scripts side by side, not 42rem for both and the list.
    expect(within(dialog).getByRole('heading', { name: 'Versions of EMA' }).closest('.max-w-\\[110rem\\]')).not.toBeNull()
    expect(await within(dialog).findByText('Version 2 is the text in the editor.')).toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: /^v1/ }))
    expect(await within(dialog).findByTestId('version-diff')).toBeInTheDocument()
    expect(within(dialog).getByText('Version 1')).toBeInTheDocument()
    expect(within(dialog).getByText('In the editor')).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Put version 1 in the editor' })).toBeEnabled()
  })

  it('shows where PineTS found a mistake', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}`)

    await user.type(await screen.findByRole('textbox', { name: 'Pine source of EMA' }), 'BROKEN')

    const problems = screen.getByRole('region', { name: 'Problems' })
    expect(await within(problems).findByText('Unexpected token at 4:3', {}, { timeout: 3000 })).toBeInTheDocument()
    expect(within(problems).getByText('4:3')).toBeInTheDocument()
  })

  it('starts a new script from its kind\'s template, and opens it once created', async () => {
    const user = userEvent.setup()
    renderAt('/ta/indicators/new?kind=library')

    const editor = await screen.findByRole('textbox', { name: /Pine source of/ })
    expect((editor as HTMLTextAreaElement).value).toContain('library("MyLibrary")')
    await user.type(editor, '\n')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(screen.getByTestId('address')).toHaveTextContent('/ta/indicators/cccccccccccc'))
    // No name typed: the one the library declares.
    expect(sent.find((request) => request.method === 'POST')?.body).toMatchObject({ name: 'MyLibrary' })
  })
})

describe('an address that names no script', () => {
  it('says there is no such script, with the way to the scripts', async () => {
    serve()
    renderAt('/ta/indicators/fedcba987654')

    expect(await screen.findByRole('heading', { level: 1, name: 'No such script' })).toBeInTheDocument()
    expect(document.title).toBe('No such script · WATA Admin')
    const suggestions = within(screen.getByRole('navigation', { name: 'Helpful links' }))
    expect(suggestions.getByRole('link', { name: /^Indicators/ })).toHaveAttribute('href', '/ta/indicators')
    expect(suggestions.getByRole('link', { name: /^New script/ })).toHaveAttribute('href', '/ta/indicators/new')
  })
})

describe("the editor's test", () => {
  const instrument = (changes: Record<string, unknown>) => ({
    provider: 'capital', key: 'US100', ref: 'capital/US100', id: null, uic: null, asset_type: 'INDICES', symbol: 'US100',
    description: 'US Tech 100', currency: 'USD', role: 'underlying', indice: 'us100', underlying_uic: null, direction: null,
    barrier: null, issuer: null, first_t: null, last_t: null, last_bid: null, last_ask: null, status: 'recording', ...changes,
  })

  it('finds a turbo among the assets by its knock-out level, as typed', async () => {
    assets = [
      instrument({}),
      instrument({ provider: 'saxo', key: '7', ref: 'saxo/7', id: 7, role: 'turbo', description: 'TURBO LONG NASDAQ-100 KO 24,150 SG', barrier: 24150, direction: 'long' }),
      instrument({ provider: 'saxo', key: '8', ref: 'saxo/8', id: 8, role: 'turbo', description: 'TURBO SHORT NASDAQ-100 KO 26,900 SG', barrier: 26900, direction: 'short' }),
    ]
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}`)

    const field = await screen.findByRole('combobox', { name: 'Asset' })
    await waitFor(() => expect(field).toHaveTextContent('US Tech 100 · Capital.com'))
    await user.click(field)
    // Written without its separator, as one types it.
    await user.keyboard('24150')
    expect(within(screen.getByRole('listbox')).getAllByRole('option').map((option) => option.textContent)).toEqual([
      'TURBO LONG NASDAQ-100 KO 24,150 SG · Saxo',
    ])
    await user.keyboard('{Enter}')

    expect(field).toHaveTextContent('TURBO LONG NASDAQ-100 KO 24,150 SG · Saxo')
  })

  it('runs under the editor: at work, then what it found, kept while it runs again and gone once it fails', async () => {
    // Ten minute bars of the 21st, in the morning in Paris.
    const start = Date.parse('2026-10-21T07:30:00Z') / 1000
    bars = Array.from({ length: 10 }, (_, index) => [start + index * 60, 24_000, 24_004, 23_996, 24_002, null, null, null, null, 10])
    assets = [instrument({ last_t: start + 540 })]
    let answer: ((found: unknown) => void) | null = null
    pine.run = () => new Promise((resolve) => { answer = resolve })
    const ran = async (found: Record<string, unknown>) => {
      await waitFor(() => expect(answer).not.toBeNull())
      answer!({ id: 2, op: 'run', ...found })
      answer = null
    }
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}`)

    const run = await screen.findByRole('button', { name: 'Run' })
    await waitFor(() => expect(run).toBeEnabled(), { timeout: 3_000 })
    await user.click(run)
    expect(await screen.findByRole('progressbar', { name: 'Running the script on the bars of the day' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Test of EMA' })).toBeInTheDocument()

    await ran({ ok: true, milliseconds: 3, bars: 10, plots: [], warnings: [],
      alerts: [{ type: 'alertcondition', title: 'Long', message: '', barIndex: 4, time: (start + 240) * 1000 }] })
    const found = await screen.findByTestId('test-result')
    expect(within(found).getByText('Alerts on 2026-10-21 (1)')).toBeInTheDocument()
    expect(within(found).getByRole('group', { name: 'The day, played again' })).toBeInTheDocument()
    expect(await screen.findByText(/^Ran on 10 bars of CAPITAL_US100/)).toBeInTheDocument()

    // Run again: what the last one found stays until this one has ended.
    await user.click(run)
    await waitFor(() => expect(answer).not.toBeNull())
    expect(screen.getByTestId('test-result')).toBe(found)
    expect(screen.queryByRole('progressbar', { name: 'Running the script on the bars of the day' })).toBeNull()
    await ran({ ok: false, error: { message: 'Cannot read bar 11' } })
    expect(await screen.findByText(/Cannot read bar 11/)).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByTestId('test-result')).toBeNull())
  })
})

describe("a script's page", () => {
  // The tabs are links, each to its view's address.
  const tabs = () => screen
  const query = () => screen.getByTestId('query').textContent

  it('opens on its editor, its backtests, rules and history each a tab of its own', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}`)

    expect(await screen.findByRole('textbox', { name: 'Pine source of EMA' })).toBeInTheDocument()
    expect(tabs().getByRole('link', { name: 'Editor' })).toHaveAttribute('aria-current', 'page')
    expect(tabs().getByRole('link', { name: 'As a rule' })).toHaveAttribute('href', `/ta/indicators/${EMA.id}?tab=rule`)
    expect(tabs().getByRole('link', { name: 'Rules' })).toHaveAttribute('href', `/ta/indicators/${EMA.id}?tab=rules`)
    expect(tabs().getByRole('link', { name: 'History' })).toHaveAttribute('href', `/ta/indicators/${EMA.id}?tab=history`)

    // A draft lives in the page: another tab leaves it as it was, unsaved.
    await user.type(screen.getByRole('textbox', { name: 'Name' }), ' fast')
    await user.click(tabs().getByRole('link', { name: 'Rules' }))
    expect(query()).toBe('?tab=rules')
    // Hidden while another tab is shown, not gone: its draft and its undo stay.
    expect(screen.queryByRole('textbox', { name: 'Pine source of EMA' })).toBeNull()
    await user.click(tabs().getByRole('link', { name: 'Editor' }))
    expect(query()).toBe('')
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('EMA fast')
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('is given no other name while it is read, then its own', async () => {
    renderAt(`/ta/indicators/${EMA.id}`)

    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Loading')
    expect(await screen.findByRole('heading', { level: 1, name: 'EMA' })).toBeInTheDocument()
    expect(document.title).toBe('EMA · WATA Admin')
  })

  it('shows a view in place of another at once, the one that leaves out of reach', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}?tab=rules`)

    await screen.findByRole('list', { name: 'Rules running it' })
    await user.click(tabs().getByRole('link', { name: 'History' }))
    expect(screen.getByRole('list', { name: 'Versions' })).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'Rules running it' })).toBeNull()
    await waitFor(() => expect(screen.queryByText(/v2 is the newest/)).toBeNull())
  })

  it('lists the rules that run it, at the version each pins, leading to their pages', async () => {
    renderAt(`/ta/indicators/${EMA.id}?tab=rules`)

    const list = within(await screen.findByRole('list', { name: 'Rules running it' }))
    expect(list.getByRole('link', { name: 'EMA live' })).toHaveAttribute('href', '/ta/signals/r00000000001')
    expect(list.getByText(/Runs v1; v2 is the newest/)).toBeInTheDocument()
    expect(list.getByText(/Runs v2, the newest/)).toBeInTheDocument()
    expect(screen.getByText('1 live · 1 in shadow')).toBeInTheDocument()
    // Another rule of it is made from the page's header, whichever tab is shown.
    const menu = await openActions(userEvent.setup())
    expect(menu.getByRole('menuitem', { name: 'New signal rule' })).toHaveAttribute('href', `/ta/signals?new=${EMA.id}`)
  })

  it('lists its backtests with their verdicts, every version or one, and backtests the newest', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}?tab=backtests`)

    // Each row named by its run; the stress's verdict names the run it stresses.
    await screen.findAllByRole('link', { name: 'EMA v2 in October' })
    expect(rowOf('EMA v1 in October')).toBeInTheDocument()
    expect(within(rowOf('Stress: EMA v2 in October')).getByRole('link', { name: 'EMA v2 in October' })).toBeInTheDocument()
    // The newest passes every check, its stress listed with it; the other fails on its own.
    expect(within(rowOf('EMA v2 in October')).getByRole('link', { name: /Passes/ })).toBeInTheDocument()
    expect(within(rowOf('EMA v1 in October')).getByRole('link', { name: /Fails/ })).toBeInTheDocument()
    // A run of the newest version is asked from the page's header, whichever tab is shown.
    const menu = await openActions(user)
    expect(menu.getByRole('menuitem', { name: 'Backtest version 2' })).toHaveAttribute('href', `/backtests/new?script=${EMA.id}&version=2`)
    await user.keyboard('{Escape}')
    expect(sent.some((request) => request.path === '/api/backtests')).toBe(true)

    await user.selectOptions(screen.getByRole('combobox', { name: 'Version' }), '1')
    expect(query()).toBe('?tab=backtests&version=1')
    await waitFor(() => expect(screen.queryByRole('link', { name: 'EMA v2 in October' })).toBeNull())
    expect(screen.getByRole('link', { name: 'EMA v1 in October' })).toBeInTheDocument()
  })

  it('lists its versions with their runs and rules, what changed, and puts one back in the editor unsaved', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}?tab=history`)

    const versions = within(await screen.findByRole('list', { name: 'Versions' }))
    expect(versions.getAllByRole('listitem').map((item) => item.querySelector('.font-mono')?.textContent)).toEqual(['v2', 'v1'])
    expect(await versions.findAllByRole('link', { name: '2 runs' })).toHaveLength(1)
    expect(versions.getByRole('link', { name: 'EMA live' })).toHaveAttribute('href', '/ta/signals/r00000000001')
    expect(versions.getAllByRole('link', { name: /run/ })[0]).toHaveAttribute('href', `/ta/indicators/${EMA.id}?tab=backtests&version=2`)

    await user.click(versions.getByRole('button', { name: 'Changes from v1' }))
    expect(await screen.findByTestId('version-diff')).toBeInTheDocument()

    // The first version back in the editor: unsaved there, the editor's tab shown.
    await user.click(versions.getAllByRole('button', { name: 'Into the editor' })[1])
    await waitFor(() => expect(query()).toBe(''))
    expect(screen.getByRole('textbox', { name: 'Pine source of EMA' })).toHaveValue(EMA_SOURCE.replace('20', '10'))
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('says on its "As a rule" tab whether it can become a signal rule, and writes in the alerts it could have', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}?tab=rule`)

    expect(await screen.findByText('It needs alerts before it can be a signal rule: it draws 1 event an alert could be raised on.')).toBeInTheDocument()
    expect(within(screen.getByRole('list', { name: 'Its alerts' })).getByText('No alert')).toBeInTheDocument()
    expect(screen.getByText('Not tested on recorded bars yet: only its source was read.')).toBeInTheDocument()

    // Its event written in after the line it is drawn on, unsaved, the editor shown.
    await user.click(screen.getByRole('button', { name: 'Add them in the editor' }))
    await waitFor(() => expect(query()).toBe(''))
    expect(screen.getByRole('textbox', { name: 'Pine source of EMA' })).toHaveValue(
      `${EMA_SOURCE.trimEnd()}\nalertcondition(up, "Up", "Up") // added for a signal rule\n`,
    )
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('asks the run test of a version as a rule that runs it runs it', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${EMA.id}?tab=rule&version=2`)

    // Its asset, side, bars, inputs and history: the test its going live counts.
    await user.click(await screen.findByRole('button', { name: 'Test as EMA in shadow runs it (1 min)' }))
    await waitFor(() => expect(sent.some((request) => request.method === 'POST' && request.path === '/api/ta/rules/r00000000002/rule-check')).toBe(true))
    expect(sent.some((request) => request.method === 'POST' && request.path.endsWith('/versions/2/rule-check'))).toBe(false)
  })

  it('has no backtests of a library, whose rules are those of the scripts importing it', async () => {
    const user = userEvent.setup()
    renderAt(`/ta/indicators/${HELPERS.id}`)

    await screen.findByRole('link', { name: 'Rules' })
    expect(tabs().queryByRole('link', { name: 'Backtests' })).toBeNull()
    // Nor is it a rule of its own: it is checked in the scripts importing it.
    expect(tabs().queryByRole('link', { name: 'As a rule' })).toBeNull()
    await user.click(tabs().getByRole('link', { name: 'Rules' }))
    expect(within(await screen.findByRole('list', { name: 'Rules running it' })).getByRole('link', { name: 'Doubled off' })).toBeInTheDocument()
    expect(screen.getByText(/Runs v1, the newest/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Doubled' })).toHaveAttribute('href', `/ta/indicators/${DOUBLED.id}`)
  })
})
