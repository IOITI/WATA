import type {
  QueueDraft,
  QueueItem,
  ResearchQueue,
  BacktestAutopsy,
  BacktestDecomposition,
  AgentArtefact,
  AgentAttach,
  AgentFile,
  AgentMemoryChange,
  AgentMemoryDraft,
  AgentMemoryEntry,
  AgentMemoryState,
  AgentChoice,
  AgentContext,
  AgentSubject,
  AgentConversation,
  AgentConversationListed,
  AgentProposal,
  AgentRoutine,
  AgentRoutineTemplate,
  AgentRoutineDraft,
  AgentState,
  AgentVerdict,
  AssetDetails,
  BacktestBaseline,
  BacktestBreakdowns,
  BacktestConfigurationChange,
  BacktestConfigurationPage,
  BacktestConfigurations,
  BacktestCoverage,
  BacktestDay,
  BacktestDayIndicator,
  BacktestEdge,
  BacktestExecution,
  BacktestFate,
  BacktestOptions,
  BacktestPaper,
  BacktestProjection,
  BacktestReconciliation,
  BacktestRemakePreview,
  BacktestRemaking,
  BacktestRequestBody,
  BacktestRun,
  BacktestRunListed,
  BacktestValue,
  BacktestSignal,
  BacktestStorage,
  BacktestSweep,
  BacktestTrade,
  BacktestTurboModel,
  AssetSeen,
  AssetStatistics,
  AuditEntry,
  CapitalConfig,
  CapitalProviderDetails,
  CapitalVolume,
  ConfigBackup,
  CredentialSaved,
  ClusterView,
  Credentials,
  ConfigCatalog,
  ConfigDocument,
  ConfigHistoryEntry,
  ConfigImpact,
  ConfigPreview,
  ConfigRestored,
  ConfigSaved,
  DataAssets,
  DayCauses,
  DayCauseWhole,
  DayNote,
  DayNoteBody,
  DayNotes,
  DataProviders,
  DiskCleanupId,
  DiskCleanups,
  DiskOverview,
  NewCluster,
  DiskProjection,
  DiskRetentions,
  DocFound,
  Docs,
  DocWhole,
  DukascopyProviderDetails,
  ExecutionLedger,
  ExecutionTimings,
  Exits,
  Experiments,
  ForwardCheck,
  ForwardChecks,
  ForwardCheckWhole,
  Health,
  HistoryInstrument,
  HistoryOffer,
  JournalEntry,
  JsonObject,
  LogServices,
  LogTail,
  LuxAlgoChecks,
  LuxAlgoCompat,
  LuxAlgoConcept,
  LuxAlgoFamily,
  LuxAlgoKnownShort,
  LuxAlgoImported,
  LuxAlgoIndicator,
  LuxAlgoIndicatorList,
  LuxAlgoSearchResult,
  LuxAlgoSource,
  LuxAlgoStatus,
  MarketCalendar,
  MarketDayAlike,
  MarketDayCalibration,
  MarketDayDetail,
  MarketDays,
  MarketDaySettings,
  MarketDaySettingsBody,
  MarketDayToday,
  McpState,
  McpToken,
  OpenExperimentBody,
  OrdersPage,
  Overview,
  Page,
  Performance,
  PositionDetail,
  Position,
  PriceAvailability,
  PropFirmAsked,
  PropFirmKept,
  PropFirmState,
  PriceBars,
  PriceContext,
  PriceCoverage,
  PriceFetchStatus,
  PriceKeepStatus,
  PriceRangeBars,
  RecorderConfig,
  ReleaseRequest,
  ReleaseState,
  Report,
  ResearchFiles,
  ResearchLockbox,
  RestartPlan,
  RuleCheckReport,
  RuleChecksListed,
  RuleChecksState,
  RuleDayIndicator,
  RuleTestAsked,
  RunSizes,
  RunTwins,
  NewPortfolio,
  Partners,
  PortfolioAsked,
  PortfolioKept,
  PortfolioRead,
  PortfolioWhole,
  Portfolios,
  OwnRule,
  RunToLive,
  SaxoProviderDetails,
  SaxoStatus,
  ServicesState,
  Session,
  Signal,
  SignalTrace,
  SizesOffer,
  TwinsBeside,
  SignalSent,
  TaComparison,
  TaEngine,
  TaHistory,
  TaMonitor,
  TaMonitorNow,
  TaRuleFields,
  TaRuleHistory,
  TaRuleMode,
  TaRules,
  TaRuleSaved,
  TaScript,
  TaScriptHow,
  TaScriptSummary,
  TaSignal,
  TaVersion,
  LivePaper,
  LiveCheck,
  LiveCheckCandidate,
  LiveCheckDay,
  LiveCheckStrategy,
  RuleProtections,
  EdgeOwner,
  EdgeWatchList,
  PositionChartRefs,
  Watchlist,
  WebhookState,
  ClientErrorBody,
} from './types'

export class ApiError extends Error {
  readonly status: number
  readonly retryAfter: number | null
  /** What the server answered, beside its detail: a nightly run replaced says its configuration. */
  readonly body: unknown

  constructor(status: number, message: string, retryAfter: number | null = null, body: unknown = null) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.retryAfter = retryAfter
    this.body = body
  }
}

/** The server has nothing of that name: a run, a script, an asset… named by the address. */
export function isNotFound(error: unknown): error is ApiError & { status: 404 } {
  return error instanceof ApiError && error.status === 404
}

type UnauthorizedListener = () => void
let onUnauthorized: UnauthorizedListener | null = null

/** Called when an authenticated request comes back 401: the session ended on the server. */
export function setUnauthorizedListener(listener: UnauthorizedListener | null) {
  onUnauthorized = listener
}

/** FastAPI answers `{detail: "..."}`, or a list of field errors for a malformed body. */
export function errorMessage(body: unknown, fallback: string): string {
  if (body && typeof body === 'object' && 'detail' in body) {
    const detail = (body as { detail: unknown }).detail
    if (typeof detail === 'string') return detail
    if (Array.isArray(detail)) {
      const messages = detail
        .map((item) => (item && typeof item === 'object' && 'msg' in item ? String(item.msg) : null))
        .filter(Boolean)
      if (messages.length > 0) return messages.join('; ')
    }
  }
  return fallback
}

interface RequestOptions {
  body?: unknown
  /** A file sent as a form (multipart): the browser writes its type and boundary. */
  form?: FormData
  /** The login call answers 401 for a wrong password, which is not an expired session. */
  expectUnauthorized?: boolean
}

async function request<T>(method: string, path: string, options: RequestOptions = {}): Promise<T> {
  const hasBody = options.body !== undefined
  let response: Response
  try {
    response = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: hasBody ? { 'Content-Type': 'application/json' } : undefined,
      body: options.form ?? (hasBody ? JSON.stringify(options.body) : undefined),
    })
  } catch {
    throw new ApiError(0, 'The admin server cannot be reached')
  }

  if (response.ok) {
    if (response.status === 204) return undefined as T
    return (await response.json()) as T
  }

  let body: unknown = null
  try {
    body = await response.json()
  } catch {
    // Not JSON (a proxy error page): the status is all there is.
  }
  if (response.status === 401 && !options.expectUnauthorized) onUnauthorized?.()

  const retryAfter = Number(response.headers.get('Retry-After'))
  throw new ApiError(
    response.status,
    errorMessage(body, `Request failed (HTTP ${response.status})`),
    Number.isFinite(retryAfter) && retryAfter > 0 ? retryAfter : null,
    body,
  )
}

function query(params: Record<string, string | number | readonly string[] | null | undefined>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    // Several values of one name: given once for each (`action=long&action=short`).
    if (typeof value === 'object' && value !== null) for (const entry of value) search.append(key, entry)
    else if (value !== null && value !== undefined && value !== '') search.set(key, String(value))
  }
  const text = search.toString()
  return text ? `?${text}` : ''
}

/** An asset's address under /api/data/assets: its provider and key, each part encoded. */
function assetPath(ref: string): string {
  return ref.split('/').map(encodeURIComponent).join('/')
}

/** Where the live prices of an asset are streamed (server-sent events): read with an EventSource, not fetch. */
export function assetLiveUrl(ref: string): string {
  return `/api/data/assets/${assetPath(ref)}/live`
}

/** Where a file attached to a conversation is read back: an image shown, any other downloaded. */
export function agentFileUrl(conversationId: string, fileId: string): string {
  return `/api/agent/conversations/${encodeURIComponent(conversationId)}/files/${encodeURIComponent(fileId)}`
}

/** Where a script's current source is downloaded as a .pine file: a link, not fetch. */
export function taScriptSourceUrl(id: string): string {
  return `/api/ta/scripts/${encodeURIComponent(id)}/source.pine`
}

export interface DateRangeParams {
  from?: string | null
  to?: string | null
}

/** What a list of positions is asked by: its status and days, then its page, its sort, its search, its directions. */
export interface PositionsParams extends DateRangeParams {
  status?: 'open' | 'closed'
  limit?: number
  offset?: number
  /** A field of a position the server sorts by (`position_profit_loss`); the latest changed first without it. */
  sort?: string
  direction?: 'asc' | 'desc'
  /** Kept: those whose instrument, id or orders' ids hold this text. */
  q?: string
  action?: readonly string[]
}

export interface MarketDaysParams {
  from?: string | null
  to?: string | null
  asset?: string | null
  window?: string | null
  by?: string
  configurations?: readonly string[]
  shapes?: readonly string[]
  sizes?: readonly string[]
  /** False leaves out each live rule's own rows (its real trades and its days on paper). */
  real?: boolean
  /** The sessions kept by their US releases: all of them unless said, those with one, those known to have none. */
  releases?: string
  /** The kinds of release that count; the four majors unless named. */
  kinds?: readonly string[]
}

/** What a partner is looked for: a configuration, or a strategy and one of its causes. */
export interface PartnersAsked {
  base?: string | null
  about?: string | null
  cause?: string | null
  made_up?: boolean | null
}

/** What may change of a portfolio that is kept, from the revision it was read at. */
export interface PortfolioChanges {
  revision: string
  name?: string
  capital?: number
  limits?: { loss_percent: number | null; target_percent: number | null }
}

/** Whose days, and which. */
export interface CausesParams {
  strategy?: string | null
  from?: string | null
  to?: string | null
  asset?: string | null
}

export interface PricePeriod {
  from: string
  to: string
}

export const api = {
  session: () => request<Session>('GET', '/api/session', { expectUnauthorized: true }),
  /** Public: whether the login needs a one-time code as well as the password. */
  loginMethods: () => request<{ totp: boolean }>('GET', '/api/healthz'),
  login: (password: string, code?: string) =>
    request<void>('POST', '/api/session', {
      body: code ? { password, code } : { password },
      expectUnauthorized: true,
    }),
  logout: () => request<void>('DELETE', '/api/session'),
  /**
   * What failed in the interface, for the admin's log (`src/lib/clientErrors.ts`): a session that ended answers 401,
   * which must not send the page to the sign-in on its own.
   */
  reportClientError: (body: ClientErrorBody) =>
    request<void>('POST', '/api/client-errors', { body, expectUnauthorized: true }),

  overview: () => request<Overview>('GET', '/api/overview'),
  /** Every day the trader takes no entry, or fewer: US holidays and early closes, closed dates, release windows. */
  marketCalendar: () => request<MarketCalendar>('GET', '/api/market-calendar'),
  /**
   * What kind of day each session of the index was, each picked configuration's result on it, and the
   * configurations against the kinds of day (`by`); `shapes` and `sizes` hold the matrix to those sessions.
   */
  marketDays: ({ real, ...params }: MarketDaysParams = {}) =>
    request<MarketDays>('GET', `/api/market-days${query({ ...params, real: real === false ? 'false' : undefined })}`),
  /** A session whole: its figures and type with why, its minute bars, and how the configurations did on it. */
  marketDay: (day: string, params: { asset?: string; configurations?: readonly string[]; every?: boolean; real?: boolean } = {}) =>
    request<MarketDayDetail>(
      'GET',
      `/api/market-days/days/${encodeURIComponent(day)}${query({ asset: params.asset, configurations: params.configurations, every: params.every ? 'true' : undefined, real: params.real === false ? 'false' : undefined })}`,
    ),
  /**
   * A session through one window: what it looked like after its first 30 and 60 minutes with how the sessions that
   * looked so ended, and the sessions that look like it, each with the rows' results on it.
   */
  marketDayAlike: (
    day: string,
    params: { asset?: string; window?: string; configurations?: readonly string[]; real?: boolean } = {},
  ) =>
    request<MarketDayAlike>(
      'GET',
      `/api/market-days/days/${encodeURIComponent(day)}/alike${query({ asset: params.asset, window: params.window, configurations: params.configurations, real: params.real === false ? 'false' : undefined })}`,
    ),
  /** The session of now, a window at a time: what it looks like so far, or its type once over. */
  marketDaysToday: () => request<MarketDayToday>('GET', '/api/market-days/today'),
  marketDaySettings: () => request<MarketDaySettings>('GET', '/api/market-days/settings'),
  saveMarketDaySettings: (body: MarketDaySettingsBody) =>
    request<MarketDaySettings>('PUT', '/api/market-days/settings', { body }),
  /** The thresholds the sessions kept would suggest, beside those in force. */
  marketDayCalibration: (params: { asset?: string; window?: string } = {}) =>
    request<MarketDayCalibration>('GET', `/api/market-days/calibration${query({ ...params })}`),
  /** What was noted of one day, the oldest first: a hundred notes at most. */
  marketDayNotes: (day: string) => request<DayNotes>('GET', `/api/market-days/notes${query({ from: day, to: day })}`),
  /** The operator's own note of a day: never changed once written, answered by a later one. */
  addDayNote: (body: DayNoteBody) => request<DayNote>('POST', '/api/market-days/notes', { body }),
  /** What the notes say of a strategy's sessions, cause by cause; the live rule's unless one is named. */
  dayCauses: (params: CausesParams = {}) => request<DayCauses>('GET', `/api/market-days/causes${query({ ...params })}`),
  /** One cause of a strategy: its sessions, before and after each change, and what was tried against it. */
  dayCause: (cause: string, params: CausesParams = {}) =>
    request<DayCauseWhole>('GET', `/api/market-days/causes/${encodeURIComponent(cause)}${query({ ...params })}`),
  /** Sessions computed again from their bars, a few at a time. */
  recomputeMarketDays: (body: { asset?: string; from?: string; to?: string } = {}) =>
    request<{ asset: string; sessions: number }>('POST', '/api/market-days/recompute', { body }),
  /**
   * The positions: the latest 2,000 of the period, or a page of them (`limit` after the first `offset`), sorted,
   * searched and held to some directions by the server. The open ones come whole, whatever page is asked.
   */
  positions: (params: PositionsParams = {}) =>
    request<Page<Position>>('GET', `/api/positions${query({ ...params, limit: params.limit ?? 2000 })}`),
  position: (positionId: string) =>
    request<PositionDetail>('GET', `/api/positions/${encodeURIComponent(positionId)}`),
  /** What a position is drawn on: its recorded turbo, the index below, its day and the signal that opened it. */
  positionChart: (positionId: string) =>
    request<PositionChartRefs>('GET', `/api/positions/${encodeURIComponent(positionId)}/chart`),
  orders: (params: DateRangeParams = {}) =>
    request<OrdersPage>('GET', `/api/orders${query({ ...params, limit: 2000 })}`),
  performance: (params: DateRangeParams = {}) =>
    request<Performance>('GET', `/api/performance${query({ ...params })}`),
  exits: (params: DateRangeParams = {}) => request<Exits>('GET', `/api/exits${query({ ...params })}`),
  /** What the real trades lost between their signal and their fills: delay, slippage, spread, Saxo's times. */
  executionLedger: (params: DateRangeParams = {}) =>
    request<ExecutionLedger>('GET', `/api/execution${query({ ...params })}`),
  /** The daily report's figures: of today, or as of ``day`` (YYYY-MM-DD). */
  report: (day?: string) => request<Report>('GET', `/api/report${query({ day })}`),
  /** One signal's way to WATA and what it gave: by its uuid, or `engine-<id>`. */
  signalTrace: (ref: string) => request<SignalTrace>('GET', `/api/signals/${encodeURIComponent(ref)}`),
  /** The latest 500 signals the trader dealt with in the period, and how many it dealt with in all (`total`). */
  journal: (params: DateRangeParams = {}) =>
    request<Page<JournalEntry>>('GET', `/api/journal${query({ ...params, limit: 500 })}`),
  watchlist: () => request<Watchlist>('GET', '/api/watchlist'),
  executionTimings: (days: number) => request<ExecutionTimings>('GET', `/api/execution-timing${query({ days })}`),

  // ── the Data pages: providers, and the assets whose prices WATA keeps ──
  dataProviders: () => request<DataProviders>('GET', '/api/data/providers'),
  saxoProvider: () => request<SaxoProviderDetails>('GET', '/api/data/providers/saxo'),
  dukascopyProvider: () => request<DukascopyProviderDetails>('GET', '/api/data/providers/dukascopy'),
  capitalProvider: () => request<CapitalProviderDetails>('GET', '/api/data/providers/capital'),
  capitalConfig: () => request<CapitalConfig>('GET', '/api/data/providers/capital/config'),
  saveCapitalConfig: (section: JsonObject, revision: string) =>
    request<ConfigSaved>('PUT', '/api/data/providers/capital/config', { body: { section, revision } }),
  recorderConfig: () => request<RecorderConfig>('GET', '/api/data/providers/saxo/config'),
  saveRecorderConfig: (section: JsonObject, revision: string) =>
    request<ConfigSaved>('PUT', '/api/data/providers/saxo/config', { body: { section, revision } }),
  /** What was recorded of each instrument of the period, and when Saxo left it without a quote. */
  priceAvailability: (period: PricePeriod) =>
    request<PriceAvailability>('GET', `/api/data/providers/saxo/availability${query({ ...period })}`),
  historyInstruments: () =>
    request<{ items: HistoryInstrument[]; offered: HistoryOffer[] }>('GET', '/api/data/providers/dukascopy/instruments'),
  addHistoryInstrument: (body: { symbol: string; label: string }) =>
    request<HistoryInstrument>('POST', '/api/data/providers/dukascopy/instruments', { body }),
  removeHistoryInstrument: (label: string) =>
    request<void>('DELETE', `/api/data/providers/dukascopy/instruments/${encodeURIComponent(label)}`),
  dataAssets: (seen: AssetSeen = 'all') => request<DataAssets>('GET', `/api/data/assets${query({ seen })}`),
  /** One asset; `period` chooses the index returned under a turbo (its last day by default). */
  asset: (ref: string, period: Partial<PricePeriod> = {}) =>
    request<AssetDetails>('GET', `/api/data/assets/${assetPath(ref)}${query({ ...period })}`),
  /** `after` (epoch seconds) gives only the bars from the one that holds it on: what came since a position was bought. */
  assetBars: (ref: string, period: PricePeriod, interval: number, after?: number) =>
    request<PriceBars>('GET', `/api/data/assets/${assetPath(ref)}/bars${query({ ...period, interval, after })}`),
  /**
   * Range bars of one side: of `size` (a price), or of `ticks` steps of the instrument's
   * price (TradingView's R); without either the server chooses. `under` is the recorded
   * index shown under a turbo. `after` (epoch seconds) gives only the bars placed from it
   * on, built from the period's first day all the same; `newest` gives the bars of the
   * first day of the period from which they fit, rather than a refusal.
   */
  assetRangeBars: (
    ref: string,
    period: PricePeriod,
    options: {
      side: 'bid' | 'ask'
      size: number | null
      under: number | null
      ticks?: number | null
      after?: number | null
      newest?: boolean
    },
  ) =>
    request<PriceRangeBars>(
      'GET',
      `/api/data/assets/${assetPath(ref)}/range-bars${query({
        ...period,
        side: options.side,
        size: options.size,
        ticks: options.ticks,
        under: options.under,
        after: options.after,
        newest: options.newest ? 'true' : null,
      })}`,
    ),
  assetContext: (ref: string, period: PricePeriod) =>
    request<PriceContext>('GET', `/api/data/assets/${assetPath(ref)}/context${query({ ...period })}`),
  /** Capital.com's own volume of the minutes of a period, added up by `interval` (a minute or longer). */
  assetVolume: (ref: string, period: PricePeriod, interval: number) =>
    request<CapitalVolume>('GET', `/api/data/assets/${assetPath(ref)}/volume${query({ ...period, interval })}`),
  assetStatistics: (ref: string, period: PricePeriod) =>
    request<AssetStatistics>('GET', `/api/data/assets/${assetPath(ref)}/statistics${query({ ...period })}`),
  audit: () => request<{ items: AuditEntry[] }>('GET', '/api/audit?limit=500'),

  signals: () => request<{ items: Signal[]; webhook?: WebhookState | null }>('GET', '/api/signals'),
  health: () => request<Health>('GET', '/api/system/health'),
  cluster: () => request<ClusterView>('GET', '/api/system/cluster'),
  createCluster: (body: NewCluster) => request<{ done: boolean }>('POST', '/api/system/cluster/create', { body }),
  startCluster: (force: boolean) => request<{ done: boolean }>('POST', '/api/system/cluster/start', { body: { force } }),
  inviteServer: () => request<{ code: string }>('POST', '/api/system/cluster/invite'),
  letServerIn: (name: string, key: string) => request<{ done: boolean }>('POST', '/api/system/cluster/let-in', { body: { name, key } }),
  turnServerAway: () => request<{ done: boolean }>('POST', '/api/system/cluster/turn-away'),
  moveLead: (to: string, force: boolean) => request<{ done: boolean }>('POST', '/api/system/cluster/lead', { body: { to, force } }),
  /** `off` is the server that the operator says to be off, null for all the others. */
  forceLead: (to: string, off: string | null) => request<{ done: boolean }>('POST', '/api/system/cluster/lead', { body: { to, force: true, off: off ?? '' } }),
  switchTakeover: (on: boolean) => request<{ done: boolean }>('POST', '/api/system/cluster/takeover', { body: { on } }),
  removeServer: (name: string) => request<{ done: boolean }>('POST', '/api/system/cluster/remove', { body: { name } }),
  disk: () => request<DiskOverview>('GET', '/api/system/disk'),
  diskProjection: (body: { retentions: Partial<DiskRetentions>; horizons?: number[] }) =>
    request<DiskProjection>('POST', '/api/system/disk/projection', { body }),
  diskCleanups: () => request<DiskCleanups>('GET', '/api/system/disk/cleanups'),
  diskCleanup: (action: DiskCleanupId) =>
    request<Record<string, unknown>>('POST', `/api/system/disk/cleanups/${encodeURIComponent(action)}`),
  services: () => request<ServicesState>('GET', '/api/system/services'),
  credentials: () => request<Credentials>('GET', '/api/credentials'),
  setCredential: (name: string, parts: Record<string, string>) =>
    request<CredentialSaved>('PUT', `/api/credentials/${encodeURIComponent(name)}`, { body: { parts } }),
  rotateCredential: (name: string) =>
    request<CredentialSaved>('POST', `/api/credentials/${encodeURIComponent(name)}/rotate`),
  removeCredential: (name: string) =>
    request<{ name: string; services: string[] }>('DELETE', `/api/credentials/${encodeURIComponent(name)}`),
  showWebhook: () => request<{ token: string; url: string | null; path: string }>('POST', '/api/credentials/webhook.token/show'),
  testTelegram: () => request<{ ok: boolean; detail: string }>('POST', '/api/credentials/telegram.bot/test'),
  /** The Claude API asked for its model with the key as stored: a read, no token spent. */
  testAnthropicKey: () => request<{ ok: boolean; detail: string }>('POST', '/api/credentials/anthropic.api/test'),
  /** ``proposal``: the AI agent's proposal this restart applies (<conversation>/<proposal>), from its card. */
  restartServices: (services: string[], force = false, proposal?: string) =>
    request<{ plan: RestartPlan }>('POST', '/api/system/services/restart', { body: proposal ? { services, force, proposal } : { services, force } }),
  release: () => request<ReleaseState>('GET', '/api/system/release'),
  /** Asks the server to apply the newest release to these containers; watadeploy reads their guards again. */
  applyRelease: (containers: string[], force = false) =>
    request<{ request: ReleaseRequest }>('POST', '/api/system/release/apply', { body: { containers, force } }),
  saxo: () => request<SaxoStatus>('GET', '/api/system/saxo'),
  logServices: () => request<LogServices>('GET', '/api/logs'),
  logTail: (service: string, params: { lines: number; level?: string | null; q?: string | null }) =>
    request<LogTail>('GET', `/api/logs/${encodeURIComponent(service)}${query(params)}`),

  sendSignal: (body: { action: string; indice?: string; confidence?: number }) =>
    request<SignalSent>('POST', '/api/actions/signal', { body }),
  requestDailyStats: () => request<{ status: string }>('POST', '/api/actions/daily-stats'),
  pauseEntries: (proposal?: string) =>
    request<{ entries_paused_since: string | null }>('POST', '/api/actions/pause-entries', proposal ? { body: { proposal } } : {}),
  resumeEntries: (proposal?: string) =>
    request<{ entries_paused_since: string | null }>('POST', '/api/actions/resume-entries', proposal ? { body: { proposal } } : {}),
  closePosition: (positionId: string, proposal?: string) =>
    request<{ status: string; position_id: string }>('POST', '/api/actions/close-position', {
      body: proposal ? { position_id: positionId, proposal } : { position_id: positionId },
    }),
  submitSaxoAuthCode: (code: string, state: string | null = null) =>
    request<void>('POST', '/api/system/saxo/auth-code', { body: { code, state } }),
  authorizeSaxo: (environment?: string) =>
    request<{ url: string }>('POST', '/api/system/saxo/authorize', { body: { environment: environment ?? null } }),

  // ── backtests on the recorded turbos ──
  backtestOptions: () => request<BacktestOptions>('GET', '/api/backtests/options'),
  backtestCoverage: (params: { from: string; to: string; indice: string; asset?: string; source?: 'pine' | 'journal' | 'ta_signals'; rule?: string }) =>
    request<BacktestCoverage>('GET', `/api/backtests/coverage${query(params)}`),
  backtests: () =>
    request<{ items: BacktestRunListed[]; storage: BacktestStorage; remaking?: BacktestRemaking | null }>('GET', '/api/backtests'),
  /** The runs of one Pine script, any version: its page's Backtests tab. */
  scriptBacktests: (scriptId: string) =>
    request<{ items: BacktestRunListed[]; storage: BacktestStorage; remaking?: BacktestRemaking | null }>(
      'GET',
      `/api/backtests?script=${encodeURIComponent(scriptId)}`,
    ),
  remakePreview: () => request<BacktestRemakePreview>('GET', '/api/backtests/remake'),
  remakeBacktests: (body: { runs: string[] } | { stale: true }) =>
    request<{ remaking: BacktestRemaking | null }>('POST', '/api/backtests/remake', { body }),
  stopRemaking: () => request<{ remaking: BacktestRemaking | null }>('DELETE', '/api/backtests/remake'),
  backtest: (runId: string) => request<BacktestRun>('GET', `/api/backtests/${encodeURIComponent(runId)}`),
  backtestConfigurations: () => request<BacktestConfigurations>('GET', '/api/backtests/configurations'),
  backtestConfiguration: (id: string) =>
    request<BacktestConfigurationPage>('GET', `/api/backtests/configurations/${encodeURIComponent(id)}`),
  changeBacktestConfiguration: (id: string, body: BacktestConfigurationChange) =>
    request<BacktestConfigurationPage>('PATCH', `/api/backtests/configurations/${encodeURIComponent(id)}`, { body }),
  extendBacktestConfiguration: (id: string) =>
    request<BacktestConfigurationPage>('POST', `/api/backtests/configurations/${encodeURIComponent(id)}/extend`),
  /** What differs between a run's settings and WATA's now, setting by setting (the run page's "Apply to WATA"). */
  backtestToLive: (runId: string) => request<RunToLive>('GET', `/api/backtests/${encodeURIComponent(runId)}/to-live`),
  /** The chosen settings in config.json as a save of the Configuration page is previewed, with the revision read. */
  previewBacktestToLive: (runId: string, settings: string[]) =>
    request<ConfigPreview & { revision: string }>('POST', `/api/backtests/${encodeURIComponent(runId)}/to-live/preview`, { body: { settings } }),
  applyBacktestToLive: (runId: string, settings: string[], revision: string) =>
    request<ConfigSaved>('POST', `/api/backtests/${encodeURIComponent(runId)}/to-live/apply`, { body: { settings, revision } }),
  createBacktest: (body: BacktestRequestBody) => request<BacktestRun>('POST', '/api/backtests', { body }),
  renameBacktest: (runId: string, body: { name?: string; tags?: string[]; favourite?: boolean }) =>
    request<BacktestRun>('PATCH', `/api/backtests/${encodeURIComponent(runId)}`, { body }),
  favouriteBacktests: (ids: string[], favourite: boolean) =>
    request<{ changed: string[]; kept: { id: string; reason: string }[] }>('POST', '/api/backtests/favourites', { body: { ids, favourite } }),
  cancelBacktest: (runId: string) => request<BacktestRun>('POST', `/api/backtests/${encodeURIComponent(runId)}/cancel`),
  deleteBacktest: (runId: string) => request<void>('DELETE', `/api/backtests/${encodeURIComponent(runId)}`),
  removeBacktests: (ids: string[]) =>
    request<{ removed: string[]; kept: { id: string; reason: string }[] }>('POST', '/api/backtests/remove', { body: { ids } }),
  removeFormerBacktests: () => request<{ removed: number }>('DELETE', '/api/backtests/former'),
  researchFiles: () => request<ResearchFiles>('GET', '/api/backtests/research'),
  setResearchFiles: (body: { enabled?: boolean; keep_days?: number }) =>
    request<ResearchFiles>('PUT', '/api/backtests/research', { body }),
  backtestDays: (runId: string) => request<{ items: BacktestDay[] }>('GET', `/api/backtests/${encodeURIComponent(runId)}/days`),
  backtestSignals: (runId: string, params: { day?: string; fate?: BacktestFate } = {}) =>
    request<{ items: BacktestSignal[] }>('GET', `/api/backtests/${encodeURIComponent(runId)}/signals${query(params)}`),
  backtestTrades: (runId: string, params: { day?: string } = {}) =>
    request<{ items: BacktestTrade[] }>('GET', `/api/backtests/${encodeURIComponent(runId)}/trades${query(params)}`),
  backtestDayIndicator: (runId: string, day: string) =>
    request<BacktestDayIndicator>(
      'GET',
      `/api/backtests/${encodeURIComponent(runId)}/days/${encodeURIComponent(day)}/indicator`,
    ),
  backtestBreakdowns: (runId: string) =>
    request<BacktestBreakdowns>('GET', `/api/backtests/${encodeURIComponent(runId)}/breakdowns`),
  backtestBaseline: (runId: string) =>
    request<BacktestBaseline | Record<string, never>>('GET', `/api/backtests/${encodeURIComponent(runId)}/baseline`),
  backtestSweep: (runId: string) => request<BacktestSweep>('GET', `/api/backtests/${encodeURIComponent(runId)}/sweep`),
  backtestAutopsy: (runId: string) => request<BacktestAutopsy>('GET', `/api/backtests/${encodeURIComponent(runId)}/autopsy`),
  backtestDecomposition: (runId: string) =>
    request<{ decomposition: BacktestDecomposition | null; making: string | null }>(
      'GET',
      `/api/backtests/${encodeURIComponent(runId)}/decomposition`,
    ),
  /** A run and the same run on bars of other sizes, side by side. */
  runSizes: (runId: string) => request<RunSizes>('GET', `/api/backtests/${encodeURIComponent(runId)}/sizes`),
  /** The sizes it may be made again on, their bars counted: those named, or a few beside its own. */
  sizesOffer: (runId: string, sizes: readonly string[] = []) =>
    request<SizesOffer>('GET', `/api/backtests/${encodeURIComponent(runId)}/sizes/offer${query({ sizes: sizes.join(',') || undefined })}`),
  /** The twins of a run, with and without a rule of its own, and what may be asked. */
  runTwins: (runId: string) => request<RunTwins>('GET', `/api/backtests/${encodeURIComponent(runId)}/twins`),
  twinsBeside: (runId: string, twinId: string) =>
    request<TwinsBeside>('GET', `/api/backtests/${encodeURIComponent(runId)}/twins/${encodeURIComponent(twinId)}`),
  askTwin: (runId: string, body: { rule: OwnRule; changes: Record<string, BacktestValue>; experiment: string | null }) =>
    request<BacktestRunListed>('POST', `/api/backtests/${encodeURIComponent(runId)}/twins`, { body }),
  askSizes: (runId: string, body: { sizes: string[]; experiment?: string }) =>
    request<{ runs: BacktestRunListed[] }>('POST', `/api/backtests/${encodeURIComponent(runId)}/sizes`, { body }),
  makeWithoutCaps: (runId: string) => request<BacktestRunListed>('POST', `/api/backtests/${encodeURIComponent(runId)}/caps-off`),
  runSweepCell: (runId: string, cell: number, titles: Record<string, string>) =>
    request<BacktestRun>('POST', `/api/backtests/${encodeURIComponent(runId)}/cells/${cell}/run`, { body: { titles } }),
  /** How the asset moved after the run's entry signals; empty for a run made before it was measured. */
  backtestEdge: (runId: string) => request<BacktestEdge | Record<string, never>>('GET', `/api/backtests/${encodeURIComponent(runId)}/edge`),
  /** What WATA's own orders took and cost, the three months before today by default. */
  backtestExecution: () => request<BacktestExecution>('GET', '/api/backtests/execution'),
  /** A replay of the journal beside WATA's real positions; empty for any other run. */
  backtestReconciliation: (runId: string) =>
    request<BacktestReconciliation | Record<string, never>>('GET', `/api/backtests/${encodeURIComponent(runId)}/reconciliation`),
  /** Each shadow rule's days traded on paper, beside its reference run, and its report since it began. */
  backtestPaper: () => request<BacktestPaper>('GET', '/api/backtests/paper'),
  /** A rule's report (or the signals received's, owner "live") made now rather than after the next finished day. */
  askPaperReport: (owner: string) => request<BacktestPaper>('POST', `/api/backtests/paper/${encodeURIComponent(owner)}/report`),
  /** The signals WATA received traded on paper under the live settings, beside the real days and the live reference. */
  livePaper: () => request<LivePaper>('GET', '/api/backtests/paper/live'),
  edgeWatch: () => request<EdgeWatchList>('GET', '/api/edge-watch'),
  edgeWatchOwner: (owner: string) => request<EdgeOwner>('GET', `/api/edge-watch/${encodeURIComponent(owner)}`),
  /** A run made from a rule becomes the one its paper days are set against. */
  setBacktestReference: (runId: string) => request<BacktestPaper>('POST', `/api/backtests/${encodeURIComponent(runId)}/reference`),
  /** The measure of the turbos made up from the index, and whether one is being made. */
  turboModel: () => request<BacktestTurboModel>('GET', '/api/backtests/turbo-model'),
  measureTurbos: (period: { from: string; to: string }) => request<BacktestTurboModel>('POST', '/api/backtests/turbo-model', { body: period }),
  /** The run made again as a sweep, with each order filled later and at a worse price. */
  /** The run made again with later and dearer fills, or ("noise") with each fill moved at random. */
  stressBacktest: (runId: string, kind: 'fills' | 'noise' = 'fills') =>
    request<BacktestRun>('POST', `/api/backtests/${encodeURIComponent(runId)}/stress${kind === 'noise' ? '?kind=noise' : ''}`),
  modelCheckBacktest: (runId: string) => request<BacktestRun>('POST', `/api/backtests/${encodeURIComponent(runId)}/model-check`),
  /** The run's pace and the trading days to come, two years: what "At this pace" draws. */
  backtestProjection: (runId: string) => request<BacktestProjection>('GET', `/api/backtests/${encodeURIComponent(runId)}/projection`),
  /** The run's last check against funded challenges, and its figures as they would be sent. */
  propFirms: (runId: string) => request<PropFirmState>('GET', `/api/backtests/${encodeURIComponent(runId)}/propfirms`),
  /** The run's trades as R-multiples sent to LuxAlgo's prop-firm simulator: only figures leave. */
  checkPropFirms: (runId: string, body: PropFirmAsked) =>
    request<PropFirmKept>('POST', `/api/backtests/${encodeURIComponent(runId)}/propfirms`, { body }),

  // ── Dukascopy's history: what is there, its downloads, keeping it up to date ──
  // `label`: another Dukascopy instrument than the history kept up to date, which is meant when it is left out.
  historyCoverage: (period: Partial<PricePeriod> = {}, label?: string) =>
    request<PriceCoverage>('GET', `/api/data/providers/dukascopy/coverage${query({ ...period, label })}`),
  fetchHistory: (period: PricePeriod, label?: string) =>
    request<PriceFetchStatus>('POST', '/api/data/providers/dukascopy/fetch', { body: label ? { ...period, label } : period }),
  stopFetchingHistory: () => request<PriceFetchStatus>('POST', '/api/data/providers/dukascopy/fetch/stop'),
  keepHistory: (body: { enabled: boolean; days: number; retain_days?: number }) =>
    request<PriceKeepStatus>('PUT', '/api/data/providers/dukascopy/keep', { body }),

  // ── LuxAlgo's Library, through the admin (src/admin/routers/luxalgo.py) ──
  luxalgoStatus: () => request<LuxAlgoStatus>('GET', '/api/luxalgo/status'),
  luxalgoFamilies: () => request<{ families: LuxAlgoFamily[] }>('GET', '/api/luxalgo/families'),
  luxalgoIndicators: (params: { family?: string | null; concept?: string | null; page?: number; page_size?: number; sort?: string }) =>
    request<LuxAlgoIndicatorList>('GET', `/api/luxalgo/indicators${query(params)}`),
  luxalgoSearch: (params: { query: string; type?: 'all' | 'concepts' | 'indicators'; family?: string | null; limit?: number }) =>
    request<{ results: LuxAlgoSearchResult[] }>('GET', `/api/luxalgo/search${query(params)}`),
  luxalgoIndicator: (slug: string) => request<LuxAlgoIndicator>('GET', `/api/luxalgo/indicators/${encodeURIComponent(slug)}`),
  luxalgoSource: (slug: string) => request<LuxAlgoSource>('GET', `/api/luxalgo/indicators/${encodeURIComponent(slug)}/source`),
  luxalgoConcept: (slug: string) => request<LuxAlgoConcept>('GET', `/api/luxalgo/concepts/${encodeURIComponent(slug)}`),
  /** Every indicator WATA touched, in short: what the Library's cards say. */
  luxalgoKnown: () => request<{ items: LuxAlgoKnownShort[] }>('GET', '/api/luxalgo/known'),
  luxalgoCompat: () => request<{ items: LuxAlgoCompat[]; checks: LuxAlgoChecks }>('GET', '/api/luxalgo/compat'),
  /** Indicators to check for running on WATA: one at a time, while no Pine study runs. */
  checkLuxalgo: (slugs: string[]) => request<LuxAlgoChecks>('POST', '/api/luxalgo/compat', { body: { slugs } }),
  /** The whole source made one of your scripts, its origin kept: 409 for a part of it, or a name taken. */
  takeLuxalgoIndicator: (slug: string, name?: string) =>
    request<LuxAlgoImported>('POST', `/api/luxalgo/indicators/${encodeURIComponent(slug)}/import`, { body: { name: name || null } }),
  /** LuxAlgo's sign-in page, coming back to this admin: a credential, so refused (403) while config edits are off. */
  beginLuxalgoSignIn: () => request<{ url: string }>('POST', '/api/luxalgo/sign-in'),
  pasteLuxalgoSignIn: (address: string) => request<LuxAlgoStatus>('POST', '/api/luxalgo/sign-in/pasted', { body: { address } }),
  luxalgoSignOut: () => request<LuxAlgoStatus>('DELETE', '/api/luxalgo/sign-in'),

  // ── Technical Analysis: Pine scripts and the layouts of the charts ──
  taScripts: () => request<{ items: TaScriptSummary[] }>('GET', '/api/ta/scripts'),
  taScript: (id: string) => request<TaScript>('GET', `/api/ta/scripts/${encodeURIComponent(id)}`),
  createTaScript: (body: { name: string; source: string; description?: string }) =>
    request<TaScript>('POST', '/api/ta/scripts', { body }),
  /** A changed source makes a new version; `base_version` is the one the change was made on (409 if another came first). */
  saveTaScript: (id: string, body: { base_version: number; source?: string; name?: string; description?: string }) =>
    request<TaScript>('PUT', `/api/ta/scripts/${encodeURIComponent(id)}`, { body }),
  deleteTaScript: (id: string) => request<void>('DELETE', `/api/ta/scripts/${encodeURIComponent(id)}`),
  duplicateTaScript: (id: string, name: string) =>
    request<TaScript>('POST', `/api/ta/scripts/${encodeURIComponent(id)}/duplicate`, { body: { name } }),
  taScriptVersion: (id: string, number: number) =>
    request<TaVersion>('GET', `/api/ta/scripts/${encodeURIComponent(id)}/versions/${number}`),
  // What the pages say of a script beside its code (src/admin/script_details.py): its star, family, How it works, picture.
  favouriteTaScripts: (ids: string[], favourite: boolean) =>
    request<{ changed: string[]; kept: { id: string; reason: string }[] }>('POST', '/api/ta/scripts/favourites', { body: { ids, favourite } }),
  setTaScriptFamily: (id: string, family: string | null) =>
    request<TaScript>('PUT', `/api/ta/scripts/${encodeURIComponent(id)}/family`, { body: { family } }),
  taScriptHow: (id: string) => request<TaScriptHow>('GET', `/api/ta/scripts/${encodeURIComponent(id)}/how-it-works`),
  /** A new version of its How it works, from the revision read (409 when another was saved meanwhile). */
  saveTaScriptHow: (id: string, text: string, revision: number) =>
    request<TaScriptHow>('PUT', `/api/ta/scripts/${encodeURIComponent(id)}/how-it-works`, { body: { text, revision } }),
  taScriptHowHistory: (id: string) =>
    request<{ items: TaScriptHow[] }>('GET', `/api/ta/scripts/${encodeURIComponent(id)}/how-it-works/history`),
  /** Its picture: a PNG, JPEG or WebP image, 2 MB at most. */
  setTaScriptPicture: (id: string, picture: Blob, name = 'picture') => {
    const form = new FormData()
    form.append('file', picture, name)
    return request<TaScript>('PUT', `/api/ta/scripts/${encodeURIComponent(id)}/picture`, { form })
  },
  dropTaScriptPicture: (id: string) => request<void>('DELETE', `/api/ta/scripts/${encodeURIComponent(id)}/picture`),
  /** LuxAlgo's write-up, family and picture of the indicator a script was taken from; ``replace`` what it has. */
  takeLuxAlgoDetails: (id: string, replace: boolean) =>
    request<{ filled: string[]; script: TaScript }>('POST', `/api/ta/scripts/${encodeURIComponent(id)}/from-luxalgo`, { body: { replace } }),
  // The rule check: whether a script can become a signal rule as it is. What its source says is made at once; a run
  // test on recorded bars is asked, and waits for the Pine studies.
  ruleChecks: () => request<RuleChecksListed>('GET', '/api/ta/rule-checks'),
  scriptRuleCheck: (id: string, number: number) =>
    request<{ report: RuleCheckReport | null; state: RuleChecksState }>(
      'GET', `/api/ta/scripts/${encodeURIComponent(id)}/versions/${number}/rule-check`),
  testScriptAsRule: (id: string, number: number, body: RuleTestAsked) =>
    request<RuleChecksState>('POST', `/api/ta/scripts/${encodeURIComponent(id)}/versions/${number}/rule-check`, { body }),
  ruleRuleCheck: (id: string) =>
    request<{ report: RuleCheckReport; state: RuleChecksState }>('GET', `/api/ta/rules/${encodeURIComponent(id)}/rule-check`),
  /** A run test of a rule's script as the rule runs it: its pins, asset, bars, inputs and history. */
  testRuleAsItRuns: (id: string) => request<RuleChecksState>('POST', `/api/ta/rules/${encodeURIComponent(id)}/rule-check`, { body: {} }),
  luxalgoRuleCheck: (slug: string) =>
    request<{ report: RuleCheckReport; state: RuleChecksState }>('GET', `/api/luxalgo/indicators/${encodeURIComponent(slug)}/rule-check`),
  testLuxalgoAsRule: (slug: string, body: RuleTestAsked) =>
    request<RuleChecksState>('POST', `/api/luxalgo/indicators/${encodeURIComponent(slug)}/rule-check`, { body }),
  /** The library that declares library("<name>"), with its current source. */
  taLibrary: (name: string) => request<TaScript>('GET', `/api/ta/libraries/${encodeURIComponent(name)}`),
  taWorkspace: (key: string) => request<{ value: string | null }>('GET', `/api/ta/workspaces/${encodeURIComponent(key)}`),
  saveTaWorkspace: (key: string, value: string) =>
    request<void>('PUT', `/api/ta/workspaces/${encodeURIComponent(key)}`, { body: { value } }),
  // Signal rules: each change names the revision it was made on (409 if the rules changed meanwhile).
  taRules: () => request<TaRules>('GET', '/api/ta/rules'),
  createTaRule: (body: TaRuleFields & { revision: string; mode?: 'off' | 'shadow' }) =>
    request<TaRuleSaved>('POST', '/api/ta/rules', { body }),
  saveTaRule: (id: string, body: TaRuleFields & { revision: string; refresh_libraries?: boolean }) =>
    request<TaRuleSaved>('PUT', `/api/ta/rules/${encodeURIComponent(id)}`, { body }),
  /**
   * Live is an operator action: refused (403) while actions are disabled, and (409) while the rule is not ready
   * unless `force` goes live anyway, which the audit trail records with what was missing.
   */
  setTaRuleMode: (id: string, mode: TaRuleMode, revision: string, force = false, proposal?: string, licenceChecked = false) =>
    request<TaRuleSaved>('POST', `/api/ta/rules/${encodeURIComponent(id)}/mode`, {
      body: {
        mode, revision, ...(force ? { force } : {}), ...(proposal ? { proposal } : {}),
        // The operator checked the licence of a script taken from LuxAlgo (refused live without it).
        ...(licenceChecked ? { licence_checked: true } : {}),
      },
    }),
  deleteTaRule: (id: string, revision: string) =>
    request<void>('DELETE', `/api/ta/rules/${encodeURIComponent(id)}${query({ revision })}`),
  /** How many bars the TA engine would run a rule of this asset, side, bars and days of history on. */
  taHistory: (params: { epic: string; side: 'bid' | 'ask'; timeframe?: string; ticks?: number; days?: number }) =>
    request<TaHistory>('GET', `/api/ta/history${query(params)}`),
  /** The latest 500 signals the TA engine raised in the period, and how many it raised in all (`total`). */
  taSignals: (params: DateRangeParams & { rule?: string } = {}) =>
    request<Page<TaSignal>>('GET', `/api/ta/signals${query({ ...params, limit: 500 })}`),
  taEngine: () => request<TaEngine>('GET', '/api/ta/engine'),
  /** The Engine monitor: the last minutes and their checks, and a period of what the engine measured. */
  taMonitorNow: () => request<TaMonitorNow>('GET', '/api/ta/monitor/now'),
  taMonitor: (params: { hours: number; rule?: string | null }) =>
    request<TaMonitor>('GET', `/api/ta/monitor${query({ hours: params.hours, rule: params.rule ?? undefined })}`),
  taComparison: (id: string, day: string, tolerance?: number) =>
    request<TaComparison>('GET', `/api/ta/rules/${encodeURIComponent(id)}/comparison${query({ day, tolerance })}`),
  /** What a rule ran over time: its making, its changes, its switches into and out of live. */
  taRuleHistory: (id: string) => request<TaRuleHistory>('GET', `/api/ta/rules/${encodeURIComponent(id)}/history`),
  /** A day of a rule with its script as the engine ran it, and its signals of that engine day. */
  taRuleDay: (id: string, day: string) =>
    request<RuleDayIndicator>('GET', `/api/ta/rules/${encodeURIComponent(id)}/days/${encodeURIComponent(day)}/indicator`),
  /** A rule's real trades, paper days and linked backtest side by side over a period (the last 92 days by default). */
  liveCheck: (id: string, period: DateRangeParams = {}) =>
    request<LiveCheck>('GET', `/api/ta/rules/${encodeURIComponent(id)}/live-check${query({ from: period.from, to: period.to })}`),
  /** One day of them whole: each signal and each trade of each track, and the day's bridge. */
  liveCheckDay: (id: string, day: string) =>
    request<LiveCheckDay>('GET', `/api/ta/rules/${encodeURIComponent(id)}/live-check/days/${encodeURIComponent(day)}`),
  /** The configurations whose runs play the rule's strategy: what may be linked to it as its backtest. */
  liveCheckCandidates: (id: string) =>
    request<{ items: LiveCheckCandidate[] }>('GET', `/api/ta/rules/${encodeURIComponent(id)}/live-check/candidates`),
  /** A configuration linked to the rule as its backtest (refused when its runs play another strategy). */
  linkLiveCheck: (id: string, configuration: string) =>
    request<{ configuration: string; strategy: LiveCheckStrategy }>(
      'PUT', `/api/ta/rules/${encodeURIComponent(id)}/live-check/backtest`, { body: { configuration } },
    ),
  unlinkLiveCheck: (id: string) => request<{ ok: true }>('DELETE', `/api/ta/rules/${encodeURIComponent(id)}/live-check/backtest`),
  /** What keeps the account safe while the rule trades live: each protection's state, and what the account buys. */
  ruleProtections: (id: string) => request<RuleProtections>('GET', `/api/ta/rules/${encodeURIComponent(id)}/protections`),

  // ── Claude's research through the MCP endpoint: watched, paused, its tokens revoked ──
  mcp: () => request<McpState>('GET', '/api/mcp'),
  /** An operator action, audited: the token opens the endpoint no more. */
  createMcpToken: (name: string, days: number) =>
    request<{ token: string; entry: McpToken }>('POST', '/api/mcp/tokens', { body: { name, days } }),
  revokeMcpToken: (id: string) =>
    request<{ revoked: McpToken[] }>('POST', `/api/mcp/tokens/${encodeURIComponent(id)}/revoke`),
  /** Paused, every call of Claude's is refused until it is resumed; audited. */
  pauseMcp: (paused: boolean) => request<McpState['paused']>('PUT', '/api/mcp/paused', { body: { paused } }),
  experiments: () => request<Experiments>('GET', '/api/research/experiments'),
  /** An experiment of the operator's: a hypothesis, before any run of it. */
  openExperiment: (body: OpenExperimentBody) => request<{ id: string; family: string }>('POST', '/api/research/experiments', { body }),
  /** The portfolios kept, each in a line. */
  portfolios: () => request<Portfolios>('GET', '/api/portfolios'),
  portfolio: (id: string) => request<PortfolioWhole>('GET', `/api/portfolios/${encodeURIComponent(id)}`),
  /** Several configurations on one account, read and not kept. */
  tryPortfolio: ({ members, ...asked }: PortfolioAsked) =>
    request<PortfolioRead>('GET', `/api/portfolios/try${query({ ...asked, members: members.map((one) => `${one.configuration}:${one.share}`).join(',') })}`),
  /** The configurations that would complement one, on the sessions it did not win or on those of a cause. */
  partners: (asked: PartnersAsked) => request<Partners>('GET', `/api/portfolios/partners${query({ ...asked, made_up: asked.made_up ? 'true' : null })}`),
  savePortfolio: (body: NewPortfolio) => request<PortfolioKept>('POST', '/api/portfolios', { body }),
  changePortfolio: (id: string, body: PortfolioChanges) => request<PortfolioWhole>('PATCH', `/api/portfolios/${encodeURIComponent(id)}`, { body }),
  removePortfolio: (id: string, revision: string) =>
    request<{ removed: string }>('DELETE', `/api/portfolios/${encodeURIComponent(id)}${query({ revision })}`),
  forwardChecks: () => request<ForwardChecks>('GET', '/api/research/forward'),
  forwardCheck: (id: string) => request<ForwardCheckWhole>('GET', `/api/research/forward/${encodeURIComponent(id)}`),
  startForwardCheck: (body: { experiment: string; candidate: string }) =>
    request<ForwardCheck>('POST', '/api/research/forward', { body }),
  stopForwardCheck: (id: string) => request<ForwardCheck>('POST', `/api/research/forward/${encodeURIComponent(id)}/stop`),
  /** The operator moves the lock box or clears it (start null), as Claude cannot. */
  setLockbox: (period: { start: string | null; end: string | null }) =>
    request<{ lockbox: ResearchLockbox | null }>('PUT', '/api/research/lockbox', { body: period }),

  // ── The AI agent of the pages: its conversations, worked on by the admin whether a page follows them or not ──
  agent: () => request<AgentState>('GET', '/api/agent'),
  pauseAgent: (paused: boolean) =>
    request<{ pause: AgentState['pause'] }>('POST', paused ? '/api/agent/pause' : '/api/agent/resume'),
  agentConversations: (subject?: string) =>
    request<{ items: AgentConversationListed[] }>('GET', `/api/agent/conversations${query({ subject })}`),
  agentConversation: (id: string) =>
    request<AgentConversation>('GET', `/api/agent/conversations/${encodeURIComponent(id)}`),
  /**
   * A new conversation, about a run or a script when given, with what is attached to it: its first request queued;
   * told on Telegram when ``tell``.
   */
  startAgentConversation: (
    prompt: string,
    subject?: { kind: AgentSubject['kind']; id: string; version?: number; day?: string; at?: string },
    choice?: AgentChoice,
    tell = false,
    attach?: AgentAttach[],
  ) =>
    request<AgentConversationListed>('POST', '/api/agent/conversations', {
      body: { prompt, subject, ...choice, tell, attach: attach?.length ? attach : undefined },
    }),
  askAgent: (id: string, prompt: string, choice?: AgentChoice, tell = false, attach?: AgentAttach[]) =>
    request<AgentConversationListed>('POST', `/api/agent/conversations/${encodeURIComponent(id)}/requests`, {
      body: { prompt, ...choice, tell, attach: attach?.length ? attach : undefined },
    }),
  /** A file of the operator's computer, staged until the request that sends it (an hour at most). */
  uploadAgentFile: (file: Blob, name: string) => {
    const form = new FormData()
    form.append('file', file, name)
    return request<AgentFile>('POST', '/api/agent/files', { form })
  },
  removeAgentFile: (id: string) => request<void>('DELETE', `/api/agent/files/${encodeURIComponent(id)}`),
  /** What the next request would put in the model's context window: of a conversation, or of a new one. */
  agentContext: (id: string | null, model: string) =>
    request<AgentContext>('GET', id
      ? `/api/agent/conversations/${encodeURIComponent(id)}/context${query({ model })}`
      : `/api/agent/context${query({ model })}`),
  stopAgent: (id: string) => request<unknown>('POST', `/api/agent/conversations/${encodeURIComponent(id)}/stop`),
  retryAgent: (id: string) => request<unknown>('POST', `/api/agent/conversations/${encodeURIComponent(id)}/retry`),
  agentFeedback: (id: string, requestIndex: number, value: 'like' | 'dislike' | null) =>
    request<void>('POST', `/api/agent/conversations/${encodeURIComponent(id)}/feedback`, {
      body: { request: requestIndex, value },
    }),
  renameAgentConversation: (id: string, title: string) =>
    request<AgentConversationListed>('PATCH', `/api/agent/conversations/${encodeURIComponent(id)}`, { body: { title } }),
  removeAgentConversation: (id: string) =>
    request<void>('DELETE', `/api/agent/conversations/${encodeURIComponent(id)}`),
  /** The proposal applied through the stores' checks: a new version of the script, or the rule (not live) changed. */
  settleAgentProposal: (id: string, proposal: string, apply: boolean, intoEditor = false) =>
    request<AgentProposal>('POST', `/api/agent/conversations/${encodeURIComponent(id)}/proposals/${encodeURIComponent(proposal)}/${apply ? 'apply' : 'dismiss'}`,
      intoEditor ? { body: { into_editor: true } } : {}),
  /** The agent asked to review a change before it is saved: config.json's, a rule's, a script's draft. Nothing is saved. */
  reviewConfigWithAgent: (config: JsonObject) =>
    request<AgentConversationListed>('POST', '/api/agent/reviews/config', { body: { config } }),
  reviewRuleWithAgent: (ruleId: string | null, fields: TaRuleFields & { revision: string }) =>
    request<AgentConversationListed>('POST', '/api/agent/reviews/rule', { body: { rule_id: ruleId, fields } }),
  reviewScriptWithAgent: (scriptId: string, baseVersion: number, source: string) =>
    request<AgentConversationListed>('POST', '/api/agent/reviews/script', { body: { script_id: scriptId, base_version: baseVersion, source } }),
  startAgentTask: (body: { goal: string; budget: { usd: number; backtests: number; hours: number }; model?: string; effort?: string; tell?: boolean; attach?: AgentAttach[] }) =>
    request<AgentConversationListed>('POST', '/api/agent/tasks', { body }),
  /** The operator's answer to the question a research task asked: it goes on with it. */
  answerAgentTask: (id: string, answer: string) =>
    request<AgentConversationListed>('POST', `/api/agent/conversations/${encodeURIComponent(id)}/task/answer`, { body: { answer } }),
  agentRoutines: () => request<{ revision: string; max: number; routines: AgentRoutine[] }>('GET', '/api/agent/routines'),
  /** Routines ready to add: the research autopilot, and the LuxAlgo scout while the agent has LuxAlgo's tools. */
  agentRoutineTemplates: () => request<{ templates: AgentRoutineTemplate[] }>('GET', '/api/agent/routines/templates'),
  saveAgentRoutine: (routine: AgentRoutineDraft, revision: string, id?: string) =>
    request<{ revision: string; routine: AgentRoutine }>(id ? 'PUT' : 'POST',
      id ? `/api/agent/routines/${encodeURIComponent(id)}` : '/api/agent/routines', { body: { ...routine, revision } }),
  removeAgentRoutine: (id: string, revision: string) =>
    request<{ revision: string }>('DELETE', `/api/agent/routines/${encodeURIComponent(id)}${query({ revision })}`),
  runAgentRoutine: (id: string) =>
    request<{ conversation: string }>('POST', `/api/agent/routines/${encodeURIComponent(id)}/run`),
  // The research queue: the hypotheses the autopilot works through, the operator's first.
  researchQueue: () => request<ResearchQueue>('GET', '/api/agent/queue'),
  addHypothesis: (draft: QueueDraft, revision?: string) =>
    request<{ revision: string; item: QueueItem }>('POST', '/api/agent/queue', { body: { ...draft, revision } }),
  /** A hypothesis changed from the revision the page read: its words, waiting again or dropped, or its place. */
  changeHypothesis: (id: string, revision: string, change: Partial<QueueDraft> & { state?: 'waiting' | 'dropped'; move?: number }) =>
    request<{ revision: string; item: QueueItem }>('PATCH', `/api/agent/queue/${encodeURIComponent(id)}`, { body: { ...change, revision } }),
  removeHypothesis: (id: string, revision: string) =>
    request<{ revision: string }>('DELETE', `/api/agent/queue/${encodeURIComponent(id)}${query({ revision })}`),
  stopAgentTask: (id: string) =>
    request<AgentConversationListed>('POST', `/api/agent/conversations/${encodeURIComponent(id)}/task/stop`),
  /** A task Claude works on from outside WATA handed to the agent, with the dollars it may spend: it goes on. */
  handTaskToAgent: (id: string, body: { usd: number; model?: string; effort?: string }) =>
    request<AgentConversationListed>('POST', `/api/agent/conversations/${encodeURIComponent(id)}/task/agent`, { body }),
  /** A change of settings as a save of the Configuration page is previewed, with the file's revision it was read at. */
  previewAgentSettings: (id: string, proposal: string) =>
    request<ConfigPreview & { revision: string }>('POST', `/api/agent/conversations/${encodeURIComponent(id)}/proposals/${encodeURIComponent(proposal)}/preview`),
  saveAgentSettings: (id: string, proposal: string, revision: string) =>
    request<AgentProposal & { impact: ConfigImpact; restart_required: boolean }>(
      'POST', `/api/agent/conversations/${encodeURIComponent(id)}/proposals/${encodeURIComponent(proposal)}/apply`, { body: { revision } }),
  agentArtefacts: () => request<{ items: AgentArtefact[] }>('GET', '/api/agent/artefacts'),
  /** What the agent last concluded on each of these (run:<id>, rule:<id>, day:<date>, position:<id>). */
  agentVerdicts: (about: string[]) =>
    request<{ items: Record<string, AgentVerdict> }>('GET', `/api/agent/verdicts?${about.map((entry) => `about=${encodeURIComponent(entry)}`).join('&')}`),
  // Its memory: kept whether the agent is on or not, every change journaled and undoable.
  agentMemory: () => request<AgentMemoryState>('GET', '/api/agent/memory'),
  agentMemoryHistory: (name?: string) =>
    request<{ items: AgentMemoryChange[] }>('GET', `/api/agent/memory/history${query({ name })}`),
  createAgentMemory: (entry: AgentMemoryDraft) =>
    request<AgentMemoryEntry>('POST', '/api/agent/memory', { body: entry }),
  /** Changed, or renamed to entry.name, from the revision the page showed: refused (409) once it moved on. */
  changeAgentMemory: (name: string, entry: AgentMemoryDraft & { revision: number }) =>
    request<AgentMemoryEntry>('PUT', `/api/agent/memory/${encodeURIComponent(name)}`, { body: entry }),
  lockAgentMemory: (name: string, locked: boolean) =>
    request<AgentMemoryEntry>('POST', `/api/agent/memory/${encodeURIComponent(name)}/lock`, { body: { locked } }),
  forgetAgentMemory: (name: string, revision: number) =>
    request<void>('DELETE', `/api/agent/memory/${encodeURIComponent(name)}${query({ revision })}`),
  /** The entry as a line of the history left it, back. */
  restoreAgentMemory: (seq: number) => request<AgentMemoryEntry>('POST', '/api/agent/memory/restore', { body: { seq } }),
  pauseAgentMemory: (paused: boolean) =>
    request<{ pause: AgentMemoryState['pause'] }>('POST', paused ? '/api/agent/memory/pause' : '/api/agent/memory/resume'),

  // WATA's documentation, as this version of the admin holds it: it changes with a release alone.
  docs: () => request<Docs>('GET', '/api/docs'),
  doc: (section: string, page: string) =>
    request<DocWhole>('GET', `/api/docs/pages/${encodeURIComponent(section)}/${encodeURIComponent(page)}`),
  /** The parts of its pages that answer a question or some words, the best first. */
  docsSearch: (q: string) => request<{ query: string; found: DocFound[] }>('GET', `/api/docs/search${query({ q })}`),

  config: () => request<ConfigDocument>('GET', '/api/config'),
  /** Every parameter of config.json, fixed for a version of WATA. */
  configCatalog: () => request<ConfigCatalog>('GET', '/api/config/catalog'),
  configHistory: () => request<{ items: ConfigHistoryEntry[] }>('GET', '/api/config/history'),
  /** Checked as a save would be; nothing is written. */
  validateConfig: (config: JsonObject) => request<ConfigPreview>('POST', '/api/config/validate', { body: { config } }),
  saveConfig: (config: JsonObject, revision: string) =>
    request<ConfigSaved>('PUT', '/api/config', { body: { config, revision } }),
  configBackups: () => request<{ items: ConfigBackup[] }>('GET', '/api/config/backups'),
  configBackup: (name: string) =>
    request<{ name: string; config: JsonObject }>('GET', `/api/config/backups/${encodeURIComponent(name)}`),
  restoreConfigBackup: (name: string, revision: string) =>
    request<ConfigRestored>('POST', `/api/config/backups/${encodeURIComponent(name)}/restore`, {
      body: { revision },
    }),
}
