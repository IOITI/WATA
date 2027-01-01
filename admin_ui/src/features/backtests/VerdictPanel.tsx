import { CheckIcon, CheckList, Panel } from 'ioiti-ui'

import type { BacktestRun } from '@/lib/types'

import { useRunVerdict } from './useRunVerdict'

/**
 * Whether a run can be believed, at the top of its page: each check of the bar
 * Claude's research is held to (verdict.ts), each leading to the part of the
 * page that says more.
 */
export function VerdictPanel({ run }: { run: BacktestRun }) {
  const judged = useRunVerdict(run)
  if (!judged) return null
  const { checks, verdict } = judged

  return (
    <Panel bar title="Can it be believed?" description="The bar Claude’s research is held to, checked on this run. Each check leads to what says more of it.">
      <div className="flex flex-col gap-4">
        <p className="flex items-start gap-2 text-sm font-medium">
          <CheckIcon state={verdict.tone} named={false} />
          {verdict.sentence}
        </p>
        <CheckList checks={checks} label="Checks" hrefOf={(check) => `#${check.section}`} className="md:grid-cols-2" />
      </div>
    </Panel>
  )
}

/** A part of a long run's page, as the nav at its top lists it (each an anchor the checks above lead to). */
export interface PageSection {
  id: string
  label: string
}
