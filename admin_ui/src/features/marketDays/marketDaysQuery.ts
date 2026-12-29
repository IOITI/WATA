// What the Market days page reads. Its keys start with 'backtests': a run that ends, is removed or is made again
// reads the page again, as the lists of runs are read again (features/live/liveEvents.ts, `staleQueries`).

import { keepPreviousData } from '@tanstack/react-query'

import { api } from '@/lib/api'
import type { CausesParams, MarketDaysParams } from '@/lib/api'

export const MARKET_DAYS_KEY = ['backtests', 'market-days'] as const

export function marketDaysQuery(params: MarketDaysParams) {
  return {
    queryKey: [...MARKET_DAYS_KEY, 'overview', params],
    queryFn: () => api.marketDays(params),
    // Another month, window or view: the answer before stays, dimmed, until the next one comes.
    placeholderData: keepPreviousData,
    staleTime: 30_000,
    // Sessions are computed a few at a time after a start or a recompute, and today's goes on.
    refetchInterval: 120_000,
  } as const
}

export function marketDayQuery(
  day: string,
  params: { asset?: string; configurations?: readonly string[]; every?: boolean; real?: boolean },
) {
  return {
    queryKey: [...MARKET_DAYS_KEY, 'day', day, params],
    queryFn: () => api.marketDay(day, params),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  } as const
}

/** A session's looks after its first minutes and the sessions like it, through one window. */
export function marketDayAlikeQuery(
  day: string,
  params: { asset?: string; window?: string; configurations?: readonly string[]; real?: boolean },
) {
  return {
    queryKey: [...MARKET_DAYS_KEY, 'alike', day, params],
    queryFn: () => api.marketDayAlike(day, params),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  } as const
}

/** What was noted of a session. */
export function marketDayNotesQuery(day: string) {
  return {
    queryKey: [...MARKET_DAYS_KEY, 'notes', day],
    queryFn: () => api.marketDayNotes(day),
    staleTime: 30_000,
  } as const
}

/** The causes of a strategy's sessions, the live rule's unless one is named. */
export function dayCausesQuery(params: CausesParams) {
  return {
    queryKey: [...MARKET_DAYS_KEY, 'causes', params],
    queryFn: () => api.dayCauses(params),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  } as const
}

/** One cause of a strategy. */
export function dayCauseQuery(cause: string, params: CausesParams) {
  return {
    queryKey: [...MARKET_DAYS_KEY, 'cause', cause, params],
    queryFn: () => api.dayCause(cause, params),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  } as const
}

/** The session of now, for the dashboard's line: it goes on, so it is read again each minute. */
export const MARKET_DAYS_TODAY_QUERY = {
  queryKey: [...MARKET_DAYS_KEY, 'today'],
  queryFn: api.marketDaysToday,
  staleTime: 30_000,
  refetchInterval: 60_000,
} as const

export const MARKET_DAY_SETTINGS_QUERY = {
  queryKey: [...MARKET_DAYS_KEY, 'settings'],
  queryFn: api.marketDaySettings,
} as const

export function marketDayCalibrationQuery(window: string | undefined) {
  return {
    queryKey: [...MARKET_DAYS_KEY, 'calibration', window ?? null],
    queryFn: () => api.marketDayCalibration({ window }),
    staleTime: 300_000,
  } as const
}
