import { useMutation, useQuery } from '@tanstack/react-query'
import { Alert, AlertDescription, AlertTitle, Badge, Button, Checkbox, Dialog, DragToConfirm, Hint, QueryState, Section, useDescribeError } from 'ioiti-ui'
import { ArrowRight } from 'lucide-react'
import { useState } from 'react'

import { SettingsSteps } from '@/components/SettingsSteps'
import { useSession } from '@/features/auth/auth-context'
import { ReviewChanges } from '@/features/config/ReviewChanges'
import { api } from '@/lib/api'
import { CONFIG_SAVED_MEANWHILE, isConfigSavedMeanwhile } from '@/lib/errorWords'
import type { BacktestField, BacktestRun, ConfigSaved, RunSettingDifference, RunToLive } from '@/lib/types'

import { differencesSaid, differenceTag, differenceValue, initiallyTicked, reviewBlocked } from './applyToLive'
import { ownRulesOf, RULE_TITLE } from './ownRules'
import { useRunVerdict } from './useRunVerdict'
import type { RunVerdict } from './verdict'

const VERDICT_TONE = { pass: 'success', open: 'neutral', fail: 'warning' } as const satisfies Record<RunVerdict['tone'], string>

/**
 * A run's settings applied to WATA: the settings that differ from config.json's now, each ticked at first (WATA then
 * trades as the run did), then the change of config.json reviewed as the Configuration page reviews a save, and saved
 * by a slide. One dialog, its review a step inside it. Nothing is saved before the slide; once saved, each service
 * named applies it at its next start.
 */
export function ApplyToLiveDialog({ run, open, onClose, onSaved }: {
  run: BacktestRun
  open: boolean
  onClose: () => void
  onSaved: (saved: ConfigSaved) => void
}) {
  const toLive = useQuery({ queryKey: ['backtest-to-live', run.id], queryFn: () => api.backtestToLive(run.id), enabled: open })
  const options = useQuery({ queryKey: ['backtest-options'], queryFn: api.backtestOptions, enabled: open, staleTime: 60_000 })

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Apply this run’s settings to WATA"
      description="config.json is changed as the Configuration page changes it: checked by the services’ own validator, the file of before kept."
      size="xl"
      closeOnBackdrop={false}
    >
      <QueryState query={toLive}>
        {/* Another read of config.json, another choice: what was ticked against the old one is not kept. */}
        {(found) => open && (
          <ApplyForm key={found.revision} run={run} found={found} fields={options.data?.fields ?? []}
            onClose={onClose} onSaved={onSaved} onReread={() => void toLive.refetch()} />
        )}
      </QueryState>
    </Dialog>
  )
}

function ApplyForm({ run, found, fields, onClose, onSaved, onReread }: {
  run: BacktestRun
  found: RunToLive
  fields: readonly BacktestField[]
  onClose: () => void
  onSaved: (saved: ConfigSaved) => void
  onReread: () => void
}) {
  const { config_edit_enabled: editable } = useSession()
  const verdict = useRunVerdict(run)?.verdict
  const rules = ownRulesOf(found.backtest_only.map((entry) => entry.setting))
  const [ticked, setTicked] = useState<string[]>(() => initiallyTicked(found.differences))
  const [reviewing, setReviewing] = useState(false)
  const catalog = useQuery({ queryKey: ['config-catalog'], queryFn: api.configCatalog, enabled: reviewing, staleTime: Infinity })
  const preview = useMutation({ mutationFn: () => api.previewBacktestToLive(run.id, ticked) })
  const save = useMutation({
    mutationFn: (revision: string) => api.applyBacktestToLive(run.id, ticked, revision),
    onSuccess: (saved) => onSaved(saved),
  })
  const describe = useDescribeError()
  const conflict = isConfigSavedMeanwhile(save.error)
  const applicable = found.differences.filter((row) => row.apply)
  const refused = found.differences.filter((row) => !row.apply)
  const blocked = reviewBlocked(ticked, editable)

  return (
    <SettingsSteps
      reviewing={reviewing}
      review={(
        <div className="space-y-4">
          <p className="text-sm text-muted-foreground">
            What saving changes in <code>config.json</code>, key by key, as the server checked it. The current file is kept
            as a backup beside it.
          </p>
          <QueryState isPending={preview.isPending || catalog.isPending} error={preview.error ?? catalog.error}
            hasData={!!preview.data && !!catalog.data}>
            {preview.data && catalog.data && <ReviewChanges catalog={catalog.data} preview={preview.data} />}
          </QueryState>
          <Alert tone="warning">
            <AlertDescription>
              This acts on the live trading account: each service named applies it at its next start, a restart after a
              crash included.
            </AlertDescription>
          </Alert>
          {save.error && (
            <Alert tone="danger" role="alert">
              <AlertTitle>Not saved</AlertTitle>
              <AlertDescription>
                {conflict ? CONFIG_SAVED_MEANWHILE : describe(save.error)}
              </AlertDescription>
            </Alert>
          )}
          {conflict ? (
            <Button size="sm" onClick={() => {
              save.reset()
              setReviewing(false)
              onReread()
            }}>
              Review again
            </Button>
          ) : (
            <DragToConfirm
              // A fresh slider for each attempt.
              key={save.error?.message ?? 'first'}
              label="Slide to save"
              confirmedLabel={save.isPending ? 'Saving…' : 'Saved'}
              tone="warning"
              autoResetDelay={0}
              haptic={false}
              disabled={save.isPending || !preview.isSuccess || !catalog.data}
              onConfirm={() => preview.data && save.mutate(preview.data.revision)}
            />
          )}
          <div className="flex justify-end gap-2">
            <Button variant="ghost" size="sm" disabled={save.isPending} onClick={() => {
              save.reset()
              setReviewing(false)
            }}>
              Back to the settings
            </Button>
          </div>
        </div>
      )}
      settings={(
        <div className="space-y-5">
          {/* What the settings rest on, before them: it informs, the choice stays the operator's. */}
          {verdict && (
            <Alert tone={VERDICT_TONE[verdict.tone]}>
              <AlertTitle>Can this run be believed?</AlertTitle>
              <AlertDescription>{verdict.sentence}</AlertDescription>
            </Alert>
          )}
          <p className="text-sm text-muted-foreground">{differencesSaid(found.differences)}</p>
          {applicable.length > 0 && (
            <ul aria-label="Settings to apply" className="divide-y divide-border/60 rounded-lg border border-border/60">
              {applicable.map((row) => (
                <DifferenceRow key={row.setting} row={row} field={fields.find((field) => field.name === row.setting)}
                  checked={ticked.includes(row.setting)}
                  onChange={(on) => setTicked((current) => (on ? [...current, row.setting] : current.filter((name) => name !== row.setting)))} />
              ))}
            </ul>
          )}
          {refused.length > 0 && (
            <Section title="Different, but not applied from here">
              <ul aria-label="Settings not applied" className="divide-y divide-border/60 rounded-lg border border-border/60">
                {refused.map((row) => (
                  <DifferenceRow key={row.setting} row={row} field={fields.find((field) => field.name === row.setting)} />
                ))}
              </ul>
            </Section>
          )}
          {rules.length > 0 && (
            <Alert tone="warning">
              <AlertTitle>WATA will not trade as this run did</AlertTitle>
              <AlertDescription>
                {rules.map((rule) => RULE_TITLE[rule]).join(' and ')}: WATA has no such rule. What this run made rests on it, and the settings here do
                not bring it.
              </AlertDescription>
            </Alert>
          )}
          {found.backtest_only.length > 0 && (
            <p className="text-sm text-muted-foreground">
              Only a backtest has these, nothing to apply:{' '}
              {found.backtest_only.map((entry) => `${entry.label} ${differenceValue(entry.value, entry, fields.find((field) => field.name === entry.setting))}`).join(' · ')}.
            </p>
          )}
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/60 pt-4">
            <p className="text-xs text-muted-foreground">
              {ticked.length} of {applicable.length} ticked
            </p>
            <div className="flex gap-2">
              <Button variant="ghost" size="sm" onClick={onClose}>
                {found.differences.length === 0 ? 'Close' : 'Cancel'}
              </Button>
              {applicable.length > 0 && (
                <Hint content={blocked ?? undefined} wrap={!!blocked}>
                  <Button size="sm" disabled={!!blocked} onClick={() => {
                    setReviewing(true)
                    preview.mutate()
                  }}>
                    Review the changes
                  </Button>
                </Hint>
              )}
            </div>
          </div>
        </div>
      )}
    />
  )
}

function DifferenceRow({ row, field, checked, onChange }: {
  row: RunSettingDifference
  field?: BacktestField
  checked?: boolean
  onChange?: (on: boolean) => void
}) {
  const values = (
    <span className="inline-flex flex-wrap items-center gap-1.5 text-sm tabular-nums">
      <span className="text-muted-foreground">{differenceValue(row.before, row, field)}</span>
      <ArrowRight className="size-3.5 text-muted-foreground" aria-label="to" />
      <span className="font-medium">{differenceValue(row.after, row, field)}</span>
    </span>
  )
  return (
    <li className="flex flex-col gap-1.5 px-3 py-2.5 sm:flex-row sm:items-start sm:justify-between sm:gap-4">
      <div className="min-w-0 space-y-1">
        {onChange ? (
          <Checkbox label={row.label} checked={!!checked} onChange={(event) => onChange(event.target.checked)} />
        ) : (
          <p className="text-sm">{row.label}</p>
        )}
        {(row.why_not ?? row.note) && (
          <p className={row.why_not ? 'text-sm text-warning' : 'text-sm text-muted-foreground'}>{row.why_not ?? row.note}</p>
        )}
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-2 sm:justify-end">
        {values}
        <Badge variant="outline" tone={row.own ? 'neutral' : 'warning'}>{differenceTag(row)}</Badge>
      </div>
    </li>
  )
}
