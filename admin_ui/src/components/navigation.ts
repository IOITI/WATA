import type { Menu, MenuEntry, MenuSection as MenuSectionOptions } from 'ioiti-ui'

/**
 * The menu of the interface, and where each page stands in it: the sidebar
 * lists it (with its icons, AppShell.tsx, and its badges, menuBadges.ts), and
 * the trail of the top bar says it, from this one table. ioiti-ui's shell
 * reads it (`ADMIN_MENU`): which entry a page is under (`menuEntry`) and its
 * trail (`trailFor`) are the package's. An entry under another (`parent`) is
 * listed under it in the sidebar, and its trail goes through it.
 */

/** The interface's name: in the sidebar, and at the end of every tab's title ("Orders · WATA Admin"). */
export const APP_NAME = 'WATA Admin'

export type MenuSection = 'Trading' | 'Results' | 'Research' | 'Data' | 'Technical Analysis' | 'AI agent' | 'Documentation' | 'Operations'

// Results: what the trades that were made gave. Research: what is tried before it trades.
export const MENU_SECTIONS: MenuSection[] = ['Trading', 'Results', 'Research', 'Data', 'Technical Analysis', 'AI agent', 'Documentation', 'Operations']

// How the sidebar draws each section. Trading stays open; the others fold under their heading, each reader's choice
// kept by the browser, the one of the page shown always open. The AI agent and the documentation are one entry each, at the
// sidebar's foot above Collapse, apart from the sections (without a heading there, they read as one of the section above's):
// no step of a section in their trails ("Home › AI agent › Memory").
const SECTION_OPTIONS: Record<MenuSection, Omit<MenuSectionOptions<MenuSection>, 'id'>> = {
  Trading: {},
  Results: { foldable: true },
  Research: { foldable: true },
  Data: { foldable: true },
  'Technical Analysis': { foldable: true },
  'AI agent': { place: 'footer' },
  Documentation: { place: 'footer' },
  Operations: { foldable: true },
}

export const MENU: MenuEntry<MenuSection>[] = [
  { id: 'dashboard', path: '/', label: 'Dashboard', section: 'Trading' },
  { id: 'positions', path: '/positions', label: 'Positions', section: 'Trading' },
  { id: 'orders', path: '/orders', label: 'Orders', section: 'Trading' },
  // Not "Signals": the Signal rules, which raise some of them, are a page of their own.
  { id: 'signals', path: '/signals', label: 'Signals received', section: 'Trading' },
  { id: 'watchlist', path: '/watchlist', label: 'Watchlist', section: 'Trading' },
  // Every day the trader takes no entry, or fewer: US holidays and early closes, closed dates, release windows.
  { id: 'market-calendar', path: '/market-calendar', label: 'Market calendar', section: 'Trading' },
  { id: 'performance', path: '/performance', label: 'Performance', section: 'Results' },
  { id: 'report', path: '/report', label: 'Report', section: 'Results' },
  { id: 'exits', path: '/exits', label: 'Exits', section: 'Results' },
  { id: 'timing', path: '/timing', label: 'Execution timing', section: 'Results' },
  { id: 'backtests', path: '/backtests', label: 'Backtests', section: 'Research' },
  // Each shadow rule's paper days and report, and the signals WATA received, traded on paper.
  { id: 'paper', path: '/backtests/paper', label: 'Paper trading', section: 'Research', parent: 'backtests' },
  // Several configurations on one account, beside the best of them alone.
  { id: 'portfolios', path: '/backtests/portfolios', label: 'Portfolios', section: 'Research', parent: 'backtests' },
  { id: 'experiments', path: '/backtests/experiments', label: 'Experiments', section: 'Research', parent: 'backtests' },
  // What kind of day each session of the index was, and how each backtest configuration did on it.
  { id: 'market-days', path: '/market-days', label: 'Market days', section: 'Research' },
  // What the notes on those sessions say of a strategy, cause by cause: which failures come back, and after which change.
  { id: 'recurring-failures', path: '/recurring-failures', label: 'Recurring failures', section: 'Research' },
  { id: 'providers', path: '/data/providers', label: 'Providers', section: 'Data' },
  { id: 'assets', path: '/data/assets', label: 'Assets View', section: 'Data' },
  { id: 'ta-indicators', path: '/ta/indicators', label: 'Indicators', section: 'Technical Analysis' },
  // LuxAlgo's concepts and indicators, read through the admin; an indicator taken becomes one of the Indicators.
  { id: 'ta-luxalgo', path: '/ta/luxalgo', label: 'LuxAlgo Library', section: 'Technical Analysis', parent: 'ta-indicators' },
  { id: 'ta-charts', path: '/ta/charts', label: 'Charts', section: 'Technical Analysis' },
  { id: 'ta-signals', path: '/ta/signals', label: 'Signal rules', section: 'Technical Analysis' },
  // How the engine runs the rules, under them.
  { id: 'ta-monitor', path: '/ta/monitor', label: 'Engine monitor', section: 'Technical Analysis', parent: 'ta-signals' },
  // Claude from these pages: its conversations (its page, a conversation's under it), what it keeps between them,
  // what they made, what it does by itself.
  { id: 'agent', path: '/agent', label: 'AI agent', section: 'AI agent' },
  { id: 'agent-memory', path: '/agent/memory', label: 'Memory', section: 'AI agent', parent: 'agent' },
  { id: 'agent-artefacts', path: '/agent/artefacts', label: 'Artefacts', section: 'AI agent', parent: 'agent' },
  { id: 'agent-routines', path: '/agent/routines', label: 'Routines', section: 'AI agent', parent: 'agent' },
  { id: 'agent-queue', path: '/agent/queue', label: 'Research queue', section: 'AI agent', parent: 'agent' },
  // How WATA works and is used, a page's documentation also opened from its top bar (features/docs/DocsButton.tsx).
  { id: 'docs', path: '/docs', label: 'Documentation', section: 'Documentation' },
  { id: 'system', path: '/system', label: 'System', section: 'Operations' },
  // The servers WATA runs on, once there are several: who leads, and whether another would take over.
  { id: 'cluster', path: '/system/cluster', label: 'Cluster', section: 'Operations', parent: 'system' },
  // The server's disk, as watadisk samples it every hour on the host, and where it goes.
  { id: 'disk', path: '/system/disk', label: 'Disk', section: 'Operations', parent: 'system' },
  { id: 'logs', path: '/logs', label: 'Logs', section: 'Operations', parent: 'system' },
  { id: 'audit', path: '/audit', label: 'Audit trail', section: 'Operations', parent: 'system' },
  { id: 'config', path: '/config', label: 'Configuration', section: 'Operations' },
]

/** The menu as ioiti-ui's shell takes it. */
export const ADMIN_MENU: Menu<MenuSection> = {
  sections: MENU_SECTIONS.map((id) => ({ id, ...SECTION_OPTIONS[id] })),
  entries: MENU,
}

/** The way home of the admin's 404s: the dashboard is its home page. */
export const DASHBOARD_HOME = { href: '/', label: 'Back to the dashboard' }

// The pages that take the whole width: an editor beside its test, a chart.
const WIDE_PAGES = [/^\/ta\/indicators\/[^/]+\/?$/, /^\/ta\/charts\/?$/]

/** A page without the width cap of the others. */
export function isWidePage(pathname: string): boolean {
  return WIDE_PAGES.some((pattern) => pattern.test(pathname))
}
