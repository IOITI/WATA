import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { IoitiProvider, Skeleton } from 'ioiti-ui'
import { RouterErrorPage, RouterRoot } from 'ioiti-ui/react-router'
import { lazy, Suspense, useState } from 'react'
import type { ReactNode } from 'react'
import { createBrowserRouter, createRoutesFromElements, Navigate, Route, RouterProvider, useLocation } from 'react-router'

import { AppShell } from '@/components/AppShell'
import { APP_NAME } from '@/components/navigation'
import { AuditPage } from '@/features/audit/AuditPage'
import { AuthProvider } from '@/features/auth/AuthProvider'
import { BacktestsPage } from '@/features/backtests/BacktestsPage'
import { NewBacktestPage } from '@/features/backtests/NewBacktestPage'
import { LoginPage } from '@/features/auth/LoginPage'
import { RequireAuth } from '@/features/auth/RequireAuth'
import { ClusterPage } from '@/features/cluster/ClusterPage'
import { ConfigPage } from '@/features/config/ConfigPage'
import { ConfigGroupPage, ConfigOverview, ConfigVersionsView } from '@/features/config/ConfigViews'
import { DashboardPage } from '@/features/dashboard/DashboardPage'
import { legacyPricesTarget } from '@/features/data/assets'
import { ProviderPage } from '@/features/data/ProviderPage'
import { ProvidersPage } from '@/features/data/ProvidersPage'
import { DiskPage } from '@/features/disk/DiskPage'
import { LogsPage } from '@/features/logs/LogsPage'
import { MarketCalendarPage } from '@/features/market/MarketCalendarPage'
import { NotFoundPage } from '@/features/NotFoundPage'
import { OrdersPage } from '@/features/positions/OrdersPage'
import { PositionsPage } from '@/features/positions/PositionsPage'
import { SignalPage } from '@/features/signals/SignalPage'
import { SignalsPage } from '@/features/signals/SignalsPage'
import { SystemPage } from '@/features/system/SystemPage'
import { TimingPage } from '@/features/timing/TimingPage'
import { WatchlistPage } from '@/features/watchlist/WatchlistPage'
import { ApiError } from '@/lib/api'
import { errorReporter } from '@/lib/clientErrors'
import { describeError } from '@/lib/errorWords'

// Pages of charts, loaded when they are opened.
const PerformancePage = lazy(() =>
  import('@/features/performance/PerformancePage').then((module) => ({ default: module.PerformancePage })),
)
const ReportPage = lazy(() =>
  import('@/features/report/ReportPage').then((module) => ({ default: module.ReportPage })),
)
const ExitsPage = lazy(() => import('@/features/exits/ExitsPage').then((module) => ({ default: module.ExitsPage })))
// Their own charting library, for candles: loaded with the pages as well.
const AssetsPage = lazy(() => import('@/features/data/AssetsPage').then((module) => ({ default: module.AssetsPage })))
const AssetPage = lazy(() => import('@/features/data/AssetPage').then((module) => ({ default: module.AssetPage })))
// Technical Analysis: an editor and charts of their own (CodeMirror, Vela, PineTS), loaded with these pages only.
const IndicatorsPage = lazy(() => import('@/features/ta/IndicatorsPage').then((module) => ({ default: module.IndicatorsPage })))
const ScriptEditorPage = lazy(() =>
  import('@/features/ta/ScriptEditorPage').then((module) => ({ default: module.ScriptEditorPage })),
)
const ChartsPage = lazy(() => import('@/features/ta/ChartsPage').then((module) => ({ default: module.ChartsPage })))
const LuxAlgoPage = lazy(() => import('@/features/ta/luxalgo/LuxAlgoPage').then((module) => ({ default: module.LuxAlgoPage })))
const LuxAlgoIndicatorPage = lazy(() =>
  import('@/features/ta/luxalgo/LuxAlgoIndicatorPage').then((module) => ({ default: module.LuxAlgoIndicatorPage })),
)
const LuxAlgoConceptPage = lazy(() =>
  import('@/features/ta/luxalgo/LuxAlgoConceptPage').then((module) => ({ default: module.LuxAlgoConceptPage })),
)
const SignalRulesPage = lazy(() =>
  import('@/features/ta/signals/SignalRulesPage').then((module) => ({ default: module.SignalRulesPage })),
)
const SignalRulePage = lazy(() =>
  import('@/features/ta/signals/SignalRulePage').then((module) => ({ default: module.SignalRulePage })),
)
const LiveCheckDayPage = lazy(() =>
  import('@/features/ta/signals/LiveCheckDayPage').then((module) => ({ default: module.LiveCheckDayPage })),
)
const MonitorPage = lazy(() => import('@/features/ta/monitor/MonitorPage').then((module) => ({ default: module.MonitorPage })))

// A run's pages: the performance charts, and a day's candles (Lightweight Charts).
const MarketDaysPage = lazy(() =>
  import('@/features/marketDays/MarketDaysPage').then((module) => ({ default: module.MarketDaysPage })),
)
const PortfoliosPage = lazy(() => import('@/features/portfolios/PortfoliosPage').then((module) => ({ default: module.PortfoliosPage })))
const PortfolioPage = lazy(() => import('@/features/portfolios/PortfolioPage').then((module) => ({ default: module.PortfolioPage })))
const TryPortfolioPage = lazy(() =>
  import('@/features/portfolios/TryPortfolioPage').then((module) => ({ default: module.TryPortfolioPage })),
)
const PartnersPage = lazy(() => import('@/features/portfolios/PartnersPage').then((module) => ({ default: module.PartnersPage })))
const RecurringFailuresPage = lazy(() =>
  import('@/features/failures/RecurringFailuresPage').then((module) => ({ default: module.RecurringFailuresPage })),
)
const CausePage = lazy(() => import('@/features/failures/CausePage').then((module) => ({ default: module.CausePage })))
const BacktestRunPage = lazy(() => import('@/features/backtests/RunPage').then((module) => ({ default: module.RunPage })))
const BacktestTwinPage = lazy(() => import('@/features/backtests/TwinPage').then((module) => ({ default: module.TwinPage })))
const BacktestSizesPage = lazy(() => import('@/features/backtests/SizesPage').then((module) => ({ default: module.SizesPage })))
const BacktestDayPage = lazy(() => import('@/features/backtests/DayPage').then((module) => ({ default: module.DayPage })))
const BacktestComparePage = lazy(() =>
  import('@/features/backtests/ComparePage').then((module) => ({ default: module.ComparePage })),
)
const ExperimentsPage = lazy(() =>
  import('@/features/backtests/ExperimentsPage').then((module) => ({ default: module.ExperimentsPage })),
)
const ForwardCheckPage = lazy(() =>
  import('@/features/backtests/ForwardCheckPage').then((module) => ({ default: module.ForwardCheckPage })),
)
const PaperTradingPage = lazy(() =>
  import('@/features/backtests/PaperTradingPage').then((module) => ({ default: module.PaperTradingPage })),
)
const PaperReportPage = lazy(() =>
  import('@/features/backtests/PaperTradingPage').then((module) => ({ default: module.PaperReportPage })),
)
// A configuration's page: its latest result, its nightly re-run, its runs.
const BacktestConfigurationPage = lazy(() =>
  import('@/features/backtests/ConfigurationPage').then((module) => ({ default: module.ConfigurationPage })),
)

// The AI agent: its conversations, their activity and answers (a proposal's diff in CodeMirror), what it made.
const AgentActivityPage = lazy(() =>
  import('@/features/agent/AgentActivityPage').then((module) => ({ default: module.AgentActivityPage })),
)
const AgentConversationPage = lazy(() =>
  import('@/features/agent/ConversationPage').then((module) => ({ default: module.ConversationPage })),
)
const AgentMemoryPage = lazy(() =>
  import('@/features/agent/MemoryPage').then((module) => ({ default: module.MemoryPage })),
)
const AgentArtefactsPage = lazy(() =>
  import('@/features/agent/ArtefactsPage').then((module) => ({ default: module.ArtefactsPage })),
)
const AgentRoutinesPage = lazy(() =>
  import('@/features/agent/RoutinesPage').then((module) => ({ default: module.RoutinesPage })),
)
const ResearchQueuePage = lazy(() =>
  import('@/features/agent/ResearchQueuePage').then((module) => ({ default: module.ResearchQueuePage })),
)

// WATA's documentation: its contents, and a page of it.
const DocsPage = lazy(() => import('@/features/docs/DocsPage').then((module) => ({ default: module.DocsPage })))
const DocPage = lazy(() => import('@/features/docs/DocPage').then((module) => ({ default: module.DocPage })))

/** An address of the former Prices page: to the Assets View, or to the asset it showed. */
function PricesRedirect() {
  const location = useLocation()
  return <Navigate to={legacyPricesTarget(location.search)} replace />
}

function ChartPage({ children }: { children: ReactNode }) {
  return <Suspense fallback={<Skeleton className="h-40 w-full rounded-2xl" />}>{children}</Suspense>
}

function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        // A 4xx will not get better by asking again; a network blip or a 5xx may.
        retry: (failureCount, error) =>
          !(error instanceof ApiError && error.status >= 400 && error.status < 500) && failureCount < 2,
        refetchOnWindowFocus: true,
        staleTime: 2_000,
      },
    },
  })
}

/**
 * What every page needs around it, the login included: the session, the router's links for
 * every component (ioiti-ui's RouterRoot), and the toasts, which rise above a page's SaveBar.
 */
function Root() {
  return (
    <AuthProvider>
      <RouterRoot />
    </AuthProvider>
  )
}

/** Where a session that ended signs in again, from the router's error page (a 401 a route answers). */
const SIGN_IN = { href: '/login' }

/** What failed in a page, said in the admin's log (the Logs page, Admin): src/lib/clientErrors.ts. */
const reportError = errorReporter()

/** ioiti-ui's words, but where the admin says more: an Undo comes before the server is asked to delete anything. */
const WORDS = { toast: { restored: 'Kept: nothing was deleted' } }

// A data router: the configuration page can then ask before unsaved changes are left behind.
const router = createBrowserRouter(
  createRoutesFromElements(
    // The last resort, outside the shell: what failed around every page (the session, the shell itself).
    <Route element={<Root />} errorElement={<RouterErrorPage signIn={SIGN_IN} />}>
      <Route path="/login" element={<LoginPage />} />
      <Route
        element={
          <RequireAuth>
            <AppShell />
          </RequireAuth>
        }
      >
        {/* A page that fails shows why inside the shell, and is reported (ioiti-ui's RouterErrorPage). */}
        <Route errorElement={<RouterErrorPage signIn={SIGN_IN} />}>
          <Route index element={<DashboardPage />} />
          <Route path="positions" element={<PositionsPage />} />
          <Route path="orders" element={<OrdersPage />} />
          <Route
            path="performance"
            element={
              <ChartPage>
                <PerformancePage />
              </ChartPage>
            }
          />
          <Route
            path="report"
            element={
              <ChartPage>
                <ReportPage />
              </ChartPage>
            }
          />
          <Route
            path="exits"
            element={
              <ChartPage>
                <ExitsPage />
              </ChartPage>
            }
          />
          <Route path="data" element={<Navigate to="/data/assets" replace />} />
          <Route
            path="data/assets"
            element={
              <ChartPage>
                <AssetsPage />
              </ChartPage>
            }
          />
          <Route
            path="data/assets/:provider/:key"
            element={
              <ChartPage>
                <AssetPage />
              </ChartPage>
            }
          />
          <Route path="data/providers" element={<ProvidersPage />} />
          <Route path="ta" element={<Navigate to="/ta/indicators" replace />} />
          <Route
            path="ta/indicators"
            element={
              <ChartPage>
                <IndicatorsPage />
              </ChartPage>
            }
          />
          <Route
            path="ta/indicators/new"
            element={
              <ChartPage>
                <ScriptEditorPage key="new" />
              </ChartPage>
            }
          />
          <Route
            path="ta/indicators/:id"
            element={
              <ChartPage>
                <ScriptEditorPage />
              </ChartPage>
            }
          />
          <Route path="ta/luxalgo" element={<LuxAlgoPage />} />
          <Route path="ta/luxalgo/indicators/:slug" element={<LuxAlgoIndicatorPage />} />
          <Route path="ta/luxalgo/concepts/:slug" element={<LuxAlgoConceptPage />} />
          <Route
            path="ta/charts"
            element={
              <ChartPage>
                <ChartsPage />
              </ChartPage>
            }
          />
          <Route
            path="ta/signals"
            element={
              <ChartPage>
                <SignalRulesPage />
              </ChartPage>
            }
          />
          <Route
            path="ta/signals/:id"
            element={
              <ChartPage>
                <SignalRulePage />
              </ChartPage>
            }
          />
          <Route
            path="ta/signals/:id/live/:day"
            element={
              <ChartPage>
                <LiveCheckDayPage />
              </ChartPage>
            }
          />
          <Route
            path="ta/monitor"
            element={
              <ChartPage>
                <MonitorPage />
              </ChartPage>
            }
          />
          <Route
            path="agent"
            element={
              <ChartPage>
                <AgentActivityPage />
              </ChartPage>
            }
          />
          <Route
            path="agent/memory"
            element={
              <ChartPage>
                <AgentMemoryPage />
              </ChartPage>
            }
          />
          <Route
            path="agent/artefacts"
            element={
              <ChartPage>
                <AgentArtefactsPage />
              </ChartPage>
            }
          />
          <Route
            path="agent/routines"
            element={
              <ChartPage>
                <AgentRoutinesPage />
              </ChartPage>
            }
          />
          <Route
            path="agent/queue"
            element={
              <ChartPage>
                <ResearchQueuePage />
              </ChartPage>
            }
          />
          <Route
            path="agent/:conversationId"
            element={
              <ChartPage>
                <AgentConversationPage />
              </ChartPage>
            }
          />
          <Route
            path="docs"
            element={
              <ChartPage>
                <DocsPage />
              </ChartPage>
            }
          />
          <Route
            path="docs/:section/:page"
            element={
              <ChartPage>
                <DocPage />
              </ChartPage>
            }
          />
          <Route path="data/providers/:providerId" element={<ProviderPage />} />
          <Route path="prices" element={<PricesRedirect />} />
          <Route path="backtests" element={<BacktestsPage />} />
          <Route path="backtests/new" element={<NewBacktestPage />} />
          <Route
            path="backtests/compare"
            element={
              <ChartPage>
                <BacktestComparePage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/experiments"
            element={
              <ChartPage>
                <ExperimentsPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/experiments/forward/:checkId"
            element={
              <ChartPage>
                <ForwardCheckPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/paper"
            element={
              <ChartPage>
                <PaperTradingPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/paper/:owner"
            element={
              <ChartPage>
                <PaperReportPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/configurations/:configId"
            element={
              <ChartPage>
                <BacktestConfigurationPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/portfolios"
            element={
              <ChartPage>
                <PortfoliosPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/portfolios/try"
            element={
              <ChartPage>
                <TryPortfolioPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/portfolios/partners"
            element={
              <ChartPage>
                <PartnersPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/portfolios/:portfolioId"
            element={
              <ChartPage>
                <PortfolioPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/:runId"
            element={
              <ChartPage>
                <BacktestRunPage />
              </ChartPage>
            }
          />
          <Route path="backtests/:runId/twins/:twinId" element={<BacktestTwinPage />} />
          <Route
            path="backtests/:runId/sizes"
            element={
              <ChartPage>
                <BacktestSizesPage />
              </ChartPage>
            }
          />
          <Route
            path="backtests/:runId/days/:day"
            element={
              <ChartPage>
                <BacktestDayPage />
              </ChartPage>
            }
          />
          <Route path="timing" element={<TimingPage />} />
          <Route
            path="market-days"
            element={
              <ChartPage>
                <MarketDaysPage />
              </ChartPage>
            }
          />
          <Route
            path="recurring-failures"
            element={
              <ChartPage>
                <RecurringFailuresPage />
              </ChartPage>
            }
          />
          <Route
            path="recurring-failures/:cause"
            element={
              <ChartPage>
                <CausePage />
              </ChartPage>
            }
          />
          <Route path="signals" element={<SignalsPage />} />
          <Route path="signals/:ref" element={<SignalPage />} />
          <Route path="watchlist" element={<WatchlistPage />} />
          <Route path="market-calendar" element={<MarketCalendarPage />} />
          <Route path="audit" element={<AuditPage />} />
          <Route path="system" element={<SystemPage />} />
          <Route path="system/cluster" element={<ClusterPage />} />
          <Route path="system/disk" element={<DiskPage />} />
          <Route path="logs" element={<LogsPage />} />
          <Route path="config" element={<ConfigPage />}>
            <Route index element={<ConfigOverview />} />
            <Route path="versions" element={<ConfigVersionsView />} />
            <Route path=":group" element={<ConfigGroupPage />} />
          </Route>
          <Route path="*" element={<NotFoundPage />} />
        </Route>
      </Route>
    </Route>,
  ),
)

export default function App() {
  const [queryClient] = useState(createQueryClient)

  return (
    <QueryClientProvider client={queryClient}>
      {/* Light or dark for every page, the login included, kept under the key of the pre-paint
          script (`ioiti({ themeStorageKey })` in vite.config.ts); animations as the system's
          "reduce motion" setting says; the name ending every tab's title; what a page failed
          with, to the admin's log; the admin's own words. */}
      <IoitiProvider appName={APP_NAME} onError={reportError} describeError={describeError} messages={WORDS}>
        <RouterProvider router={router} />
      </IoitiProvider>
    </QueryClientProvider>
  )
}
