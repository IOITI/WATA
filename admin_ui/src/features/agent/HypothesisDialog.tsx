// A hypothesis filed in the research queue by the operator: from the queue's page, or from a cause that recurs
// (features/failures), which fills in the days it comes from. The research autopilot tries it in its turn.

import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  FormDescription,
  FormItem,
  FormLabel,
  Input,
  Textarea,
  useDescribeError,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useId, useState } from 'react'

import { ApiError, api } from '@/lib/api'
import type { QueueDraft } from '@/lib/types'

import { draftProblem, emptyDraft, parseDays } from './queueModel'

/** A hypothesis of the operator's, filed last of theirs. */
export function HypothesisDialog({ onClose, onFiled, initial, daysSaid }: {
  onClose: () => void
  onFiled?: () => void
  /** What another page fills it in with. */
  initial?: QueueDraft
  /** What the days it is filled in with leave out. */
  daysSaid?: string | null
}) {
  const id = useId()
  const describe = useDescribeError()
  const [draft, setDraft] = useState<QueueDraft>(() => initial ?? emptyDraft())
  const [days, setDays] = useState(() => (initial?.motivated_by ?? []).join(', '))
  const filled = { ...draft, motivated_by: parseDays(days) }
  const problem = draftProblem(filled)
  const save = useAction({
    mutationFn: () => api.addHypothesis(filled),
    invalidates: [['research-queue']],
    failure: 'inline',
    onSuccess: () => {
      onFiled?.()
      onClose()
    },
  })
  const change = (part: Partial<QueueDraft>) => setDraft((before) => ({ ...before, ...part }))
  return (
    <Dialog
      open
      onClose={save.isPending ? () => {} : onClose}
      title="A hypothesis to try"
      size="lg"
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose} disabled={save.isPending}>
            Cancel
          </Button>
          <Button size="sm" pending={save.isPending} disabled={!!problem} onClick={() => save.mutate()}>
            File it
          </Button>
        </>
      }
    >
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault()
          if (!problem) save.mutate()
        }}
      >
        <FormItem>
          <FormLabel htmlFor={`${id}-title`}>Title</FormLabel>
          <Input id={`${id}-title`} value={draft.title} maxLength={120} placeholder="e.g. No entry in the open's first ten minutes"
            onChange={(event) => change({ title: event.target.value })} />
        </FormItem>
        <FormItem>
          <FormLabel htmlFor={`${id}-hypothesis`}>The hypothesis</FormLabel>
          <Textarea id={`${id}-hypothesis`} rows={4} value={draft.hypothesis} maxLength={2000}
            placeholder="What the data could refute: a run can say it is wrong."
            onChange={(event) => change({ hypothesis: event.target.value })} />
        </FormItem>
        <FormItem>
          <FormLabel htmlFor={`${id}-family`}>Family of ideas</FormLabel>
          <Input id={`${id}-family`} value={draft.family} maxLength={80} spellCheck={false} className="font-mono"
            placeholder="e.g. kernel-avg-vwap" onChange={(event) => change({ family: event.target.value })} />
          <FormDescription>
            One the experiment journal knows when the idea is the same: every try of a family counts against its later runs.
          </FormDescription>
        </FormItem>
        <FormItem>
          <FormLabel htmlFor={`${id}-rationale`}>What it comes from (optional)</FormLabel>
          <Textarea id={`${id}-rationale`} rows={3} value={draft.rationale ?? ''} maxLength={2000}
            onChange={(event) => change({ rationale: event.target.value || null })} />
        </FormItem>
        <FormItem>
          <FormLabel htmlFor={`${id}-days`}>The days it came from (optional)</FormLabel>
          <Input id={`${id}-days`} value={days} spellCheck={false} placeholder="2026-11-11, 2026-11-12"
            onChange={(event) => setDays(event.target.value)} />
          <FormDescription>
            A run of it is also judged without them: a result that needs them is not believed.{daysSaid && ` ${daysSaid}`}
          </FormDescription>
        </FormItem>
        {problem && filled.title && <p className="text-sm text-muted-foreground">{problem}</p>}
        {save.error && (
          <Alert tone="danger" role="alert">
            <AlertDescription>{save.error instanceof ApiError && save.error.status === 409 ? `${save.error.message}.` : describe(save.error)}</AlertDescription>
          </Alert>
        )}
      </form>
    </Dialog>
  )
}
