// Switching a signal rule to live, taking it out of live, or switching off one that loses its days in shadow: the
// confirmation of the Signal rules page, and the AI agent's proposal of the first two (its card), sent with the proposal
// it applies so that the audit trail says so. Going live says what the rule's alerts become, the web server's one signal per indice, and its readiness: short of it,
// only "Go live anyway" goes past, which the audit trail records with what was missing. A script taken from LuxAlgo
// under a non-commercial licence, or one WATA could not read, goes live only once its licence is said to be checked:
// "Go live anyway" does not skip that, and the server refuses it otherwise.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, AlertDescription, Checkbox, CheckList, useDescribeError } from 'ioiti-ui'
import type { Check } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'
import type { ReactNode } from 'react'

import { ConfirmLiveAction } from '@/components/ConfirmLiveAction'
import { api } from '@/lib/api'

import { goLiveSaid, licenceToCheck } from '../luxalgo/luxalgoModel'
import { protectionsLine } from './protections'
import { ProtectionList } from './ProtectionsPanel'
import { useRuleProtections } from './useRuleProtections'
import { holdingBack, weekdaysSaid } from './readiness'
import { barsLabel, conflictText, MODE_LABEL, mappedAlerts, notReadyRefusal } from './ruleModel'
import type { ModeChange } from './useRuleActions'

export function RuleModeDialog({ change, revision, readiness, onClose, proposal, onDone, onRefused, verdict }: {
  /** The rule and the mode it goes to; none: the dialog is closed. */
  change: ModeChange | null
  /** The rules' revision the page read. */
  revision: string | undefined
  /** What the page knows of the rule's readiness (liveReadiness), going live only. */
  readiness: Check[]
  onClose: () => void
  /** The AI agent's proposal this applies (<conversation>/<proposal>). */
  proposal?: string
  onDone?: () => void
  /** What the server answered when it refused it. */
  onRefused?: (message: string) => void
  /** The AI agent's verdict on the rule (its go-live dossier), shown going live. */
  verdict?: ReactNode
}) {
  const describe = useDescribeError()
  const queryClient = useQueryClient()
  // "Go live anyway", ticked in the confirmation of a rule not ready.
  const [anyway, setAnyway] = useState(false)
  // "I checked the terms of its licence", for a script of LuxAlgo's under a licence that asks it.
  const [licenceChecked, setLicenceChecked] = useState(false)
  const refresh = () => Promise.all([['ta-rules'], ['ta-engine']].map((queryKey) => queryClient.invalidateQueries({ queryKey })))
  const mutation = useAction({
    mutationFn: ({ force, checked }: { force: boolean; checked: boolean }) =>
      api.setTaRuleMode(change!.rule.id, change!.mode, revision!, force, proposal, checked),
    invalidates: [['ta-rules'], ['ta-engine']],
    success: (saved, { force }) => ({
      title: `${saved.rule.name}: ${MODE_LABEL[saved.rule.mode].toLowerCase()}`,
      description:
        saved.rule.mode === 'live'
          ? `Its signals go to the trader from its next bar.${force ? ' Gone live without its readiness, as the audit trail records.' : ''}`
          : saved.rule.mode === 'shadow'
            ? 'Its signals are journaled, never sent.'
            : 'The engine stops running it.',
    }),
    failure: 'inline',
    onSuccess: () => {
      close()
      onDone?.()
    },
    onError: (error) => {
      void refresh()
      onRefused?.(conflictText(error) ?? describe(error))
    },
  })
  const close = () => {
    setAnyway(false)
    setLicenceChecked(false)
    mutation.reset()
    onClose()
  }
  const goingLive = change?.mode === 'live'
  // Nothing that trades: what it loses is its days in shadow.
  const leavingShadow = change?.rule.mode === 'shadow' && change.mode === 'off'
  const notReady = goingLive && (holdingBack(readiness).length > 0 || notReadyRefusal(mutation.error))
  // The version the rule pins, for where it came from: LuxAlgo's indicators come under their own licences.
  const pinned = useQuery({
    queryKey: ['ta-script-version', change?.rule.script.id, change?.rule.script.version],
    queryFn: () => api.taScriptVersion(change!.rule.script.id, change!.rule.script.version),
    enabled: goingLive,
    staleTime: 60_000,
  })
  const origin = goingLive ? pinned.data?.origin : undefined
  // What keeps the account safe once it trades: said beside its readiness, never holding the switch back.
  const protections = useRuleProtections(change?.rule.id, goingLive)
  const licence = licenceToCheck(origin)
  // Nothing of it is traded while its index takes another's signals: asked for first, unless it is known to take the engine's.
  const sourced = protections.data?.checks.find((check) => check.id === 'signal_source')?.state === 'pass'

  return (
    <ConfirmLiveAction
      open={change !== null}
      title={goingLive
        ? `Switch ${change?.rule.name} to live`
        : leavingShadow
          ? `Switch ${change?.rule.name} off`
          : `Take ${change?.rule.name} off live`}
      gesture={goingLive ? 'slide' : 'button'}
      confirmLabel={goingLive
        ? 'Slide to go live'
        : leavingShadow
          ? 'Switch off'
          : `Switch to ${change ? MODE_LABEL[change.mode].toLowerCase() : ''}`}
      doneLabel={goingLive ? 'Live' : 'Done'}
      pending={mutation.isPending}
      blocked={(notReady && !anyway) || (goingLive && pinned.isPending) || (!!licence && !licenceChecked)}
      error={conflictText(mutation.error) ?? mutation.error}
      warning={
        goingLive
          ? `Its signals are traded with the account’s money.${sourced ? '' : ` ${change?.rule.indice} has to take the engine’s signals first (Configuration › Signals): TradingView’s alerts for it are then ignored.`}`
          : leavingShadow
            ? null
            : undefined
      }
      description={
        change &&
        (goingLive ? (
          <div className="space-y-2">
            <p>
              From its next bar, the alerts of <strong>{change.rule.name}</strong> ({change.rule.asset.key},{' '}
              {barsLabel(change.rule.bars)}) become signals the trader acts on, for <strong>{change.rule.indice}</strong>:
            </p>
            <ul className="list-disc pl-5">
              {mappedAlerts(change.rule).map((entry) => (
                <li key={entry}>{entry}</li>
              ))}
            </ul>
            <p>The trader applies its usual rules to each of them. The switch is recorded in the audit trail.</p>
            {origin && (
              <Alert tone="neutral">
                <AlertDescription>{goLiveSaid(origin)}</AlertDescription>
              </Alert>
            )}
            {licence && (
              <Checkbox
                label={`I checked the terms of its licence (${licence})`}
                checked={licenceChecked}
                onChange={(event) => setLicenceChecked(event.target.checked)}
              />
            )}
            <div className="space-y-2 pt-2">
              <p className="font-medium">Is it ready?</p>
              <CheckList checks={readiness} label="Is it ready?" />
              {verdict}
              {notReady ? (
                <>
                  <p className="text-sm text-muted-foreground">
                    Not ready: the server checks the same, all but the script’s version, and refuses the switch unless you
                    go live anyway. The audit trail then records what was missing.
                  </p>
                  <Checkbox label="Go live anyway" checked={anyway} onChange={(event) => setAnyway(event.target.checked)} />
                </>
              ) : (
                <p className="text-sm text-muted-foreground">What this page knows of it; the server checks the same before the switch.</p>
              )}
            </div>
            <div className="space-y-2 pt-2">
              <p className="font-medium">WATA’s protections</p>
              {protections.data ? (
                <>
                  <p className="text-sm text-muted-foreground">
                    {protectionsLine(protections.data.checks)}: none of them holds the switch back. Each opens where it is set in a new tab.
                  </p>
                  <ProtectionList checks={protections.data.checks} newTab />
                </>
              ) : (
                <p className="text-sm text-muted-foreground">
                  {protections.error ? `Not read: ${protections.error.message}` : 'Reading them…'}
                </p>
              )}
            </div>
          </div>
        ) : leavingShadow ? (
          <p>
            It has spent {weekdaysSaid(change.days ?? 0)} in shadow. Back in shadow, its week starts again, and so do the paper
            trades it is judged on before it goes live.
          </p>
        ) : (
          <p>
            Its signals stop going to the trader from now on{change.mode === 'shadow' ? ': they are journaled only' : ''}.
          </p>
        ))
      }
      onConfirm={() => change && mutation.mutate({ force: notReady && anyway, checked: !!licence && licenceChecked })}
      onClose={close}
    />
  )
}
