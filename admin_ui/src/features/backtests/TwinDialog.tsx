// "Sell in two parts" or "Buy with a limit" of a run: the rule's own values asked for, then the run made again with it and
// nothing else changed.

import { Button, Dialog, ErrorText, Field, Hint } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'

import { api } from '@/lib/api'
import type { BacktestField, BacktestRunListed, BacktestValue, RuleOffered, SizesExperiment } from '@/lib/types'

import { CountedIn } from './CountedIn'
import { FieldInput } from './FieldInput'
import { fieldError, fieldValue } from './form'
import { MUST_BE_SAID, RULE_TITLE, ruleHints, settingShown } from './ownRules'
import { offerLabel } from './twins'

/** A value the rule cannot do without: how far the first target is, how far the limit. */
const asked = (name: string) => name === 'first_target_percent' || name === MUST_BE_SAID

/** What the rule starts from in this dialog: on, its other values as a backtest has them by default. */
const startOf = (offer: RuleOffered, field: BacktestField): string => {
  if (asked(field.name)) return ''
  return field.name === 'limit_reference' && !offer.on ? 'ask' : String(field.value)
}

export function TwinDialog({ runId, offer, settings, held, experiment, onAsked, onClose, onExperiment }: {
  runId: string
  offer: RuleOffered
  /** The run's own settings, which say what the rule would find beside it. */
  settings: Record<string, BacktestValue>
  /** The open experiment its run is of already. */
  held: SizesExperiment | null
  /** The experiment just opened. */
  experiment: string | null
  onAsked: (run: BacktestRunListed) => void
  onClose: () => void
  /** Opens an experiment in place of this dialog, which comes back with it chosen. */
  onExperiment: () => void
}) {
  const [typed, setTyped] = useState<Record<string, string>>({})
  const [counted, setCounted] = useState<string | null>(experiment)
  const joined = counted ?? held?.id ?? ''
  const fields = offer.on ? [] : offer.fields
  const value = (name: string) => {
    const field = fields.find((one) => one.name === name)
    return field ? (typed[name] ?? startOf(offer, field)) : String(settings[name] ?? '')
  }
  // On as soon as it is opened: its other values show before the first is said.
  const shown = fields.filter((field) => field.name !== 'rest_stop_percent' || settingShown(field.name, (name) => (name === 'first_target_percent' ? '1' : value(name))))
  const said = shown.filter((field) => asked(field.name)).every((field) => value(field.name).trim() !== '')
  const wrong = shown.some((field) => value(field.name).trim() !== '' && errorOf(field, value(field.name)) !== null)
  const ask = useAction({
    mutationFn: () => api.askTwin(runId, {
      rule: offer.rule,
      changes: Object.fromEntries(shown.map((field) => [field.name, fieldValue(field, value(field.name)) as BacktestValue])),
      experiment: joined || null,
    }),
    invalidates: [['run-twins', runId], ['backtests'], ['experiments']],
    failure: 'inline',
    success: (made) => ({ title: 'Asked', description: `“${made.name}” is set beside this run as it ends.` }),
    onSuccess: onAsked,
  })
  const problem = !said ? 'Say how far first' : wrong ? 'A value is not one it can take' : null
  return (
    <Dialog
      open
      size="lg"
      title={offer.on ? `${RULE_TITLE[offer.rule]}: without it` : RULE_TITLE[offer.rule]}
      description={`The same days, signals, settings and random entries, ${offer.on ? 'without this rule' : 'with this rule'} and nothing else changed. It is a run of its own.`}
      onClose={ask.isPending ? () => {} : onClose}
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose} disabled={ask.isPending}>Cancel</Button>
          <Hint content={problem ?? undefined} wrap={!!problem}>
            <Button size="sm" pending={ask.isPending} disabled={!!problem} onClick={() => ask.mutate()}>
              {offer.on ? offerLabel(offer) : 'Run it'}
            </Button>
          </Hint>
        </>
      }
    >
      <div className="flex flex-col gap-5">
        {shown.length > 0 && (
          <div className="grid items-end gap-4 sm:grid-cols-2">
            {shown.map((field) => {
              const text = value(field.name)
              return (
                <Field
                  key={field.name}
                  label={`${field.label}${field.unit ? ` (${field.unit})` : ''}`}
                  error={text.trim() === '' ? undefined : (errorOf(field, text) ?? undefined)}
                >
                  <FieldInput
                    // Off is not among the choices here: the dialog is the rule put on.
                    field={field.kind === 'choice' ? { ...field, choices: field.choices.filter((choice) => choice !== 'off') } : field}
                    value={text}
                    onChange={(next) => setTyped((before) => ({ ...before, [field.name]: next }))}
                  />
                </Field>
              )
            })}
          </div>
        )}
        {!offer.on && (
          <ul className="flex flex-col gap-1 text-sm text-muted-foreground">
            {ruleHints(offer.rule, value).map((hint) => (
              <li key={hint.text}>{hint.text}</li>
            ))}
          </ul>
        )}
        <CountedIn
          label="Count it in"
          description="It is a try of the experiment it is counted in, and lowers what its best run is worth."
          none={held ? null : 'No experiment: it is counted nowhere'}
          value={joined}
          onChange={setCounted}
          open={{ label: 'Open an experiment for it', onClick: onExperiment }}
        />
        <ErrorText error={ask.error} />
      </div>
    </Dialog>
  )
}

function errorOf(field: BacktestField, text: string): string | null {
  if (field.name === 'first_target_percent' && Number(text) <= 0) return 'Over 0: it is a gain.'
  return fieldError(field, text)
}
