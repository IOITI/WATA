// What the Market days page reads. Its keys start with 'backtests': a run that ends, is removed or is made again
// reads the page again, as the lists of runs are read again (features/live/liveEvents.ts, `staleQueries`).

import { keepPreviousData } from '@tanstack/react-query'

import { api } from '@/lib/api'
import type { MarketDaysParams } from '@/lib/api'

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
