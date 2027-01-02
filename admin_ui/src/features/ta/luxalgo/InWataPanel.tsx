// What WATA knows of an indicator of LuxAlgo's Library (src/admin/luxalgo_knowledge.py): the scripts taken from it,
// their backtests and the verdicts on them, the signal rules running them and their days on paper, and what WATA's
// check found, with "Check it". The agent's verdict on the indicator itself is the page's (AgentVerdict).

import { Badge, Button, formatDateTime, formatPercent, Hint, Panel, Section, TextLink } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'

import { ClaudeBadge } from '@/components/status'
import { useSession } from '@/features/auth/auth-context'
import { VERDICT_SAID, verdictTone } from '@/features/agent/model'
import { MODE_LABEL, rulePath } from '@/features/ta/signals/ruleModel'
import { api } from '@/lib/api'
import type { LuxAlgoKnown, LuxAlgoVerdict } from '@/lib/types'

import { COMPAT_LABEL, COMPAT_TONE, compatSaid, knowsNothing } from './luxalgoModel'
import { useIndicatorCheck, useLuxAlgoChecks } from './useLuxAlgo'

function Verdict({ verdict }: { verdict?: LuxAlgoVerdict | null }) {
  if (!verdict) return null
  return (
    <Hint content={verdict.line} wrap>
      <Badge tone={verdictTone(verdict.tone)}>{VERDICT_SAID[verdict.tone]}</Badge>
    </Hint>
  )
}

export function InWataPanel({ slug, known }: { slug: string; known: LuxAlgoKnown }) {
  const { timezone } = useSession()
  const checks = useLuxAlgoChecks()
  const compat = useIndicatorCheck(slug, known.compat)
  const available = !!checks.data?.checks.available
  const queued = !!checks.data?.checks.queued?.includes(slug) || checks.data?.checks.checking === slug
  const check = useAction({
    mutationFn: () => api.checkLuxalgo([slug]),
    invalidates: [['luxalgo', 'compat']],
    success: { title: 'Asked to be checked', description: 'Once no Pine study runs: its line here says what came of it.', tone: 'neutral' },
  })
  const checkButton = (
    <Button variant="outline" size="sm" disabled={!available || queued} pending={check.isPending} onClick={() => check.mutate()}>
      {queued ? 'Waiting for its check' : compat ? 'Check it again' : 'Check it'}
    </Button>
  )

  return (
    <Panel
      title="In WATA"
      description={knowsNothing({ ...known, compat }) ? 'Nothing yet: take it as your script, or ask the AI agent to test it.' : undefined}
      action={available ? checkButton : <Hint content="The checks need the Pine studies, which this admin does not run" wrap>{checkButton}</Hint>}
    >
      <div className="space-y-4 text-sm">
        {compat && (
          <p className="flex flex-wrap items-center gap-2">
            <Badge tone={COMPAT_TONE[compat.state]} dot>
              {COMPAT_LABEL[compat.state]}
            </Badge>
            <span className="text-text-secondary">
              {compatSaid(compat)} Checked {formatDateTime(compat.checked_at, timezone)}.
            </span>
          </p>
        )}
        {known.scripts.length > 0 && (
          <Section title="Scripts taken from it">
            <ul className="flex flex-col gap-1">
              {known.scripts.map((script) => (
                <li key={script.id}>
                  <TextLink variant="hover" href={`/ta/indicators/${script.id}`}>
                    {script.name}
                  </TextLink>
                  {script.made_by === 'claude' && <ClaudeBadge className="ml-2" />}
                </li>
              ))}
            </ul>
          </Section>
        )}
        {known.runs.length > 0 && (
          <Section title="Backtests">
            <ul className="flex flex-col gap-1">
              {known.runs.map((run) => (
                <li key={run.id} className="flex flex-wrap items-center gap-2">
                  <TextLink variant="hover" href={`/backtests/${run.id}`} data-page-name={run.name ? '' : undefined}>
                    {run.name ?? run.id}
                  </TextLink>
                  {typeof run.headline?.total_percent === 'number' && (
                    <span className="tabular-nums text-text-secondary">{formatPercent(run.headline.total_percent, true)}</span>
                  )}
                  <Verdict verdict={run.verdict} />
                </li>
              ))}
              {!!known.more_runs && <li className="text-muted-foreground">and {known.more_runs} more</li>}
            </ul>
          </Section>
        )}
        {known.rules.length > 0 && (
          <Section title="Signal rules running them">
            <ul className="flex flex-col gap-1">
              {known.rules.map((rule) => (
                <li key={rule.id} className="flex flex-wrap items-center gap-2">
                  <TextLink variant="hover" href={rulePath(rule.id)}>
                    {rule.name}
                  </TextLink>
                  <Badge variant="outline">{MODE_LABEL[rule.mode]}</Badge>
                  {rule.paper.days > 0 && (
                    <span className="text-text-secondary">
                      {rule.paper.days} day{rule.paper.days === 1 ? '' : 's'} on paper
                      {rule.paper.outside ? `, ${rule.paper.outside} outside its reference's range` : ''}
                    </span>
                  )}
                  <Verdict verdict={rule.verdict} />
                </li>
              ))}
            </ul>
          </Section>
        )}
      </div>
    </Panel>
  )
}
