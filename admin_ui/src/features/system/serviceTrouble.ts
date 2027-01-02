// A service that needs a look, and what can be done of it: the log that tells of it, and its restart. Pure, for the System
// page and the dashboard.

import type { ServiceHealth, ServicesState, ServiceStatus, WataService } from '@/lib/types'

const WORST_FIRST: Record<ServiceStatus, number> = { down: 0, warning: 1, unknown: 2, ok: 3, disabled: 4 }

/** The services as the health gives them, those that need a look first. */
export function worstFirst(services: readonly ServiceHealth[]): ServiceHealth[] {
  return [...services].sort((a, b) => WORST_FIRST[a.status] - WORST_FIRST[b.status])
}

/** Whether a service does not do its work, or not well. */
export function inTrouble(service: ServiceHealth): boolean {
  return service.status === 'down' || service.status === 'warning'
}

/**
 * The log that tells of each entry of the health: a service's own, or that of who works for it. The AI agent reads the
 * same ones (`logOf`, internal/admin/agent/conversations). The queues and the database have none the console shows.
 */
const LOG_OF: Record<string, string> = {
  trader: 'wata-trader-async',
  saxo: 'wata-trader-async',
  position_monitor: 'wata-position-monitor',
  web_server: 'wata-api',
  scheduler: 'wata-scheduler',
  telegram: 'wata-telegram',
  watchlist_manager: 'wata-watchlist-manager',
  capital_feed: 'wata-capital-feed',
  ta_engine: 'wata-ta-engine',
  admin: 'wata-admin',
  edge_watch: 'wata-admin',
  account_guard: 'wata-trader-async',
  backups: 'wata-admin',
}

/** The warnings and errors of the log that tells of a service; null when the console shows none. */
export function logHref(service: string): string | null {
  const log = LOG_OF[service]
  return log ? `/logs?${new URLSearchParams({ service: log, level: 'WARNING' })}` : null
}

/** The container of a service the control service may restart; null for what is not one of WATA's, or while it is not known. */
export function containerOf(service: string, state: ServicesState | undefined): WataService | null {
  return state?.services.find((entry) => entry.id === service) ?? null
}
