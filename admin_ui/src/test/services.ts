// WATA's containers as the control service gives them (GET /api/system/services) for the tests.

import type { ServicesState, WataService } from '@/lib/types'

export function service(id: string, name: string, overrides: Partial<WataService> = {}): WataService {
  return {
    id,
    name,
    trading_path: false,
    container: `${id}1`,
    state: 'running',
    running: true,
    started_at: '2026-10-24T07:00:00.123456789Z',
    finished_at: null,
    exit_code: 0,
    oom_killed: false,
    restart_count: 2,
    image: 'wata-base:latest',
    restarting: false,
    last_restart: null,
    pending: { paths: [], outside: false },
    refusal: null,
    cost: `What a restart of the ${name.toLowerCase()} costs.`,
    ...overrides,
  }
}

export function servicesState(overrides: Partial<ServicesState> = {}): ServicesState {
  return {
    available: true,
    error: null,
    starts_known: true,
    actions_enabled: true,
    services: [
      service('telegram', 'Telegram', { pending: { paths: ['logging.level'], outside: false } }),
      service('ta_engine', 'TA engine', { state: 'absent', running: null, started_at: null, restart_count: null }),
      service('trader', 'Trader', {
        trading_path: true,
        pending: { paths: ['reporting.signal_silence_minutes', 'logging.level'], outside: false },
        refusal: '1 position open',
      }),
    ],
    plan: null,
    ...overrides,
  }
}
