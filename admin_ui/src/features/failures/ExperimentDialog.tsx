// "Open an experiment": a hypothesis written down before any run of it (POST /api/research/experiments). From a cause
// that recurs, the days the idea comes from are the noted ones, filled in: every run of the experiment is then judged
// without them too, and once it is concluded its cause's page says what was noted since.

import { useQuery } from '@tanstack/react-query'
import { Button, Checkbox, Dialog, ErrorText, Field, Hint, Input, Textarea } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useId, useState } from 'react'

import { parseDays } from '@/features/agent/queueModel'
import { MARKET_DAYS_KEY } from '@/features/marketDays/marketDaysQuery'
import { api } from '@/lib/api'
import type { OpenExperimentBody } from '@/lib/types'

import { experimentProblem } from './failures'

export function ExperimentDialog({ title, initial, daysSaid, onClose, onOpened }: {
  title: string
  /** What is filled in already. */
  initial: OpenExperimentBody
  /** What to know of the days filled in. */
  daysSaid?: string | null
  onClose: () => void
  onOpened?: (experiment: string) => void
}) {
  const list = useId()
  const [draft, setDraft] = useState<OpenExperimentBody>(initial)
  const [days, setDays] = useState(() => draft.motivated_by.join(', '))
  const [own, setOwn] = useState(false)
  const experiments = useQuery({ queryKey: ['experiments'], queryFn: api.experiments })
  const families = [...new Set((experiments.data?.experiments ?? []).map((one) => one.family))].sort()
  const filled: OpenExperimentBody = { ...draft, plan: draft.plan?.trim() || undefined, motivated_by: parseDays(days), new_family: own }
  const problem = experimentProblem(filled)
  const open = useAction({
    mutationFn: () => api.openExperiment(filled),
    invalidates: [['experiments'], MARKET_DAYS_KEY],
    failure: 'inline',
    success: () => ({ title: 'Experiment opened', description: 'Ask the AI agent or Claude to try it: each run they make for it counts as a try.' }),
    onSuccess: (opened) => {
      onOpened?.(opened.id)
      onClose()
    },
  })
  const change = (part: Partial<OpenExperimentBody>) => setDraft((before) => ({ ...before, ...part }))
  return (
    <Dialog
      open
      size="lg"
      title={title}
      description="A correction the data could refute, written before any run of it."
      onClose={open.isPending ? () => {} : onClose}
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose} disabled={open.isPending}>Cancel</Button>
          <Hint content={problem ?? undefined} wrap={!!problem}>
            <Button size="sm" pending={open.isPending} disabled={!!problem} onClick={() => open.mutate()}>Open it</Button>
          </Hint>
        </>
      }
    >
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault()
          if (!problem) open.mutate()
        }}
      >
        <Field label="Title">
          <Input value={draft.title} maxLength={200} placeholder="e.g. A wider stop on expansion sessions" onChange={(event) => change({ title: event.target.value })} />
        </Field>
        <Field label="The hypothesis" description="What should happen if it is right, and what would show it is wrong.">
          <Textarea rows={3} value={draft.hypothesis} maxLength={2000} onChange={(event) => change({ hypothesis: event.target.value })} />
        </Field>
        <Field label="Family of ideas" description="The one the journal has when the idea is the same: every try of a family counts against its later runs.">
          <Input value={draft.family} maxLength={80} list={list} spellCheck={false} className="font-mono" onChange={(event) => change({ family: event.target.value })} />
        </Field>
        <datalist id={list}>
          {families.map((family) => (
            <option key={family} value={family} />
          ))}
        </datalist>
        <Checkbox checked={own} onChange={(event) => setOwn(event.target.checked)} label="A family of its own, though its name is close to one that exists" />
        <Field label="What will be tried (optional)">
          <Textarea rows={2} value={draft.plan ?? ''} maxLength={2000} onChange={(event) => change({ plan: event.target.value })} />
        </Field>
        <Field
          label="The days it came from"
          description={`Its runs are judged without them too: a correction that only holds on them is not believed.${daysSaid ? ` ${daysSaid}` : ''}`}
        >
          <Input value={days} spellCheck={false} placeholder="2026-11-11, 2026-11-12" onChange={(event) => setDays(event.target.value)} />
        </Field>
        <ErrorText error={open.error} />
      </form>
    </Dialog>
  )
}
