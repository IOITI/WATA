import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'
import type { BacktestRun } from '@/lib/types'

import { newestModelCheck, newestStress, runChecks, verdictOf } from './verdict'
import type { Derived, Judged } from './verdict'

/**
 * Whether a run can be believed, as its page says it and as applying its settings to WATA says it first: the checks of
 * verdict.ts, from the runs made of it, read as the page's panels read them, through the same queries. Null for what is not
 * judged.
 */
export function useRunVerdict(run: BacktestRun): Judged | null {
  const listQuery = useQuery({ queryKey: ['backtests'], queryFn: api.backtests })
  const runs = listQuery.data?.items ?? []
  const stress = newestStress(runs, run.id)
  const stressQuery = useQuery({
    queryKey: ['backtest-sweep', stress?.id],
    queryFn: () => api.backtestSweep(stress?.id ?? ''),
    enabled: stress?.status.state === 'done',
    staleTime: Infinity,
  })
  const check = run.turbos === 'modelled' ? newestModelCheck(runs) : null
  const checkQuery = useQuery({ queryKey: ['backtest', check?.id], queryFn: () => api.backtest(check?.id ?? ''), enabled: Boolean(check) })
  const sweepQuery = useQuery({
    queryKey: ['backtest-sweep', run.id],
    queryFn: () => api.backtestSweep(run.id),
    enabled: run.kind === 'sweep',
    staleTime: Infinity,
  })

  const derived: Derived = {
    stress: stress ? { run: stress, sweep: stressQuery.data ?? null } : null,
    modelCheck: check ? { run: check, found: checkQuery.data?.summary?.model_check ?? null } : null,
    sweep: sweepQuery.data ?? null,
  }
  const checks = runChecks(run, derived)
  return checks.length > 0 ? { checks, verdict: verdictOf(checks) } : null
}
