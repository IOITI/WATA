import { Alert, AlertDescription, AlertTitle, Badge, ChangeList, Hint } from 'ioiti-ui'
import type { ReactNode } from 'react'

import type { BacktestFate, BacktestRunListed, BacktestState, BacktestStatus, OwnRule } from '@/lib/types'

import { FATE_LABEL, FATE_TONE, STATE_LABEL, STATE_TONE } from './model'
import type { Change } from './model'
import { RULE_TITLE } from './ownRules'
import { staleDayHint } from './paperModel'

/** What the pages of this section share. */

export function StateBadge({ status }: { status: BacktestStatus }) {
  return <RunStateBadge state={status.state} />
}

/** A run's state alone: a configuration lists no more of its runs' status. Done in front of the reader, its dot becomes a check. */
export function RunStateBadge({ state }: { state: BacktestState }) {
  return (
    <Badge tone={STATE_TONE[state]} dot pulse={state === 'running'} done={state === 'done'}>
      {STATE_LABEL[state]}
    </Badge>
  )
}

export function FateBadge({ fate }: { fate: BacktestFate }) {
  return <Badge tone={FATE_TONE[fate]}>{FATE_LABEL[fate]}</Badge>
}

/** A day on paper made with older backtest code, beside its day: which, and what becomes of it, on hover, focus or a tap. */
export function OlderCodeBadge({ madeWith, madeAgain }: { madeWith: string | null | undefined; madeAgain: boolean }) {
  return (
    <Hint content={staleDayHint(madeWith, madeAgain)} wrap>
      <Badge tone="warning">Older code</Badge>
    </Hint>
  )
}

const NOT_WATAS = 'WATA does not trade by this rule: the run is a study, no reference of a live rule.'

/**
 * What a run was made with that WATA does not trade by, and what it rests on that nobody recorded: said wherever it is
 * named. In a list, one badge a rule, a model said on it.
 */
export function OwnRuleBadges({ run, brief = false }: { run: Pick<BacktestRunListed, 'own_rules' | 'assumed'>; brief?: boolean }) {
  const rules = run.own_rules ?? []
  if (rules.length === 0) return null
  // The only model a rule of its own brings is the limit's fill.
  const modelled = (rule: OwnRule) => (brief && rule === 'limit' ? run.assumed?.find((model) => model.id === 'limit_fill') : undefined)
  return (
    <>
      {rules.map((rule) => {
        const model = modelled(rule)
        return (
          <Hint key={rule} content={model ? `${NOT_WATAS} ${model.said}` : NOT_WATAS} wrap>
            <Badge tone={model ? 'warning' : 'neutral'} variant="outline">{RULE_TITLE[rule]}{model ? ', a model' : ''}</Badge>
          </Hint>
        )
      })}
      {!brief && run.assumed?.map((model) => (
        <Hint key={model.id} content={model.said} wrap>
          <Badge tone="warning" variant="outline">{model.name}</Badge>
        </Hint>
      ))}
    </>
  )
}

/** Each setting a run changed, from what it was live (ioiti-ui's ChangeList), or what it means when it changed none. */
export function SettingChanges({ changes, none, label }: { changes: readonly Change[]; none: string; label: string }) {
  if (changes.length === 0) return <p className="text-sm text-muted-foreground">{none}</p>
  return <ChangeList label={label} numeric changes={changes.map(({ label, before, after }) => ({ label, before, after }))} />
}

export function Measure({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      {/* A figure keeps its width, its term folding beside it; a name wider than three quarters of the row folds. */}
      <dd className="max-w-3/4 break-words text-right tabular-nums">{children}</dd>
    </div>
  )
}

export function BacktestsDisabled() {
  return (
    <Alert tone="warning">
      <AlertTitle>Backtests are switched off</AlertTitle>
      <AlertDescription>
        Set <code>admin.backtests_enabled</code> to <code>true</code> in the configuration, then restart the admin
        service.
      </AlertDescription>
    </Alert>
  )
}
