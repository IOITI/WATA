// "Try other sizes" of a run: what each would cost before it is run (its bars a day, counted on the run's last sessions
// as the engine builds them), then the run made again on those chosen, nothing else changed.

import { useQuery } from '@tanstack/react-query'
import { Alert, AlertDescription, Badge, Button, Checkbox, Dialog, ErrorText, Field, Hint, Input, QueryState, Select } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'

import { api } from '@/lib/api'
import type { SizeOffered, SizesOffer } from '@/lib/types'

import { askingProblem, askingSaid, notOffered, offeredSaid, sizeAsked, sizeName, waitUnknown } from './sizes'

function SizeChoiceRow({ size, own, ticked, onTick }: { size: SizeOffered; own: SizeOffered | undefined; ticked: boolean; onTick: (on: boolean) => void }) {
  const why = notOffered(size)
  return (
    <li className="py-3 first:pt-0 last:pb-0">
      <Checkbox
        checked={ticked || size.own}
        disabled={!!why}
        onChange={(event) => onTick(event.target.checked)}
        label={
          <span className="flex flex-wrap items-center gap-2">
            <span className="font-medium">{sizeName(size.bars)}</span>
            {size.own && <Badge tone="neutral" variant="outline">The run’s own</Badge>}
            {!size.own && size.taken && <Badge tone="neutral" variant="outline">There already</Badge>}
            {size.counted.under_data && (
              <Hint content="More than half of these bars end in the same ten seconds as another: what happened inside those seconds is not recorded, so they can be read, not kept.">
                <Badge tone="warning" variant="outline">Under the data’s resolution</Badge>
              </Hint>
            )}
          </span>
        }
        description={offeredSaid(size, own)}
      />
    </li>
  )
}

function Sizes({ offer, more, ticked, onTick }: { offer: SizesOffer; more: readonly SizeOffered[]; ticked: readonly string[]; onTick: (label: string, on: boolean) => void }) {
  const own = offer.sizes.find((size) => size.own)
  const shown = [...offer.sizes, ...more.filter((size) => !offer.sizes.some((one) => one.label === size.label))]
  return (
    <ul className="divide-y divide-border/60">
      {shown.map((size) => (
        <SizeChoiceRow key={size.label} size={size} own={own} ticked={ticked.includes(size.label) && !notOffered(size)} onTick={(on) => onTick(size.label, on)} />
      ))}
    </ul>
  )
}

export function SizesDialog({ runId, onClose, onExperiment, experiment }: {
  runId: string
  onClose: () => void
  /** Opens an experiment in place of this dialog, which comes back with it chosen. */
  onExperiment: () => void
  /** The experiment just opened. */
  experiment: string | null
}) {
  const [ticked, setTicked] = useState<string[]>([])
  const [text, setText] = useState('')
  const [named, setNamed] = useState<string[]>([])
  const [counted, setCounted] = useState<string | null>(experiment)
  const offerQuery = useQuery({ queryKey: ['run-sizes-offer', runId, ''], queryFn: () => api.sizesOffer(runId), staleTime: 60_000 })
  const moreQuery = useQuery({
    queryKey: ['run-sizes-offer', runId, named.join(',')],
    queryFn: () => api.sizesOffer(runId, named),
    enabled: named.length > 0,
    staleTime: 60_000,
    placeholderData: (before) => before,
  })
  const experiments = useQuery({ queryKey: ['experiments'], queryFn: api.experiments })
  const open = (experiments.data?.experiments ?? []).filter((one) => one.verdict === null)
  const offer = offerQuery.data
  const more = moreQuery.data?.sizes.filter((size) => !size.own) ?? []
  const all = [...(offer?.sizes ?? []), ...more]
  const chosen = ticked.flatMap((label) => all.find((size) => size.label === label && !notOffered(size)) ?? [])
  const problem = offer ? askingProblem(offer, chosen.length) : 'Counting the bars…'
  const joined = counted ?? offer?.experiment?.id ?? ''
  const ask = useAction({
    mutationFn: () => api.askSizes(runId, { sizes: chosen.map((size) => size.label), experiment: joined || undefined }),
    invalidates: [['run-sizes'], ['run-sizes-offer', runId], ['backtests'], ['experiments']],
    failure: 'inline',
    success: ({ runs }) => ({ title: `${runs.length} run${runs.length === 1 ? '' : 's'} asked`, description: 'Each shows here as it ends.' }),
    onSuccess: onClose,
  })
  const asked = sizeAsked(text)
  const unknownWait = waitUnknown(all)
  const unknown = text.trim() !== '' && !asked
  const add = () => {
    if (!asked) return
    if (!named.includes(asked) && !offer?.sizes.some((size) => size.label === asked)) setNamed([...named, asked])
    // Named, so wanted: ticked, unless its bars say it cannot be run.
    setTicked((before) => (before.includes(asked) ? before : [...before, asked]))
    setText('')
  }
  return (
    <Dialog
      open
      size="lg"
      title="Try other bar sizes"
      description="The same script, inputs, days, settings and random entries, on bars of another size. Each is a run of its own."
      onClose={ask.isPending ? () => {} : onClose}
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose} disabled={ask.isPending}>Cancel</Button>
          <Hint content={problem ?? undefined} wrap={!!problem}>
            <Button size="sm" pending={ask.isPending} disabled={!!problem} onClick={() => ask.mutate()}>
              {chosen.length > 0 ? `Run ${chosen.length} size${chosen.length === 1 ? '' : 's'}` : 'Run them'}
            </Button>
          </Hint>
        </>
      }
    >
      <QueryState query={offerQuery}>
        {(found) => (
          <div className="flex flex-col gap-5">
            {found.refused && (
              <Alert tone="warning">
                <AlertDescription>{found.refused}.</AlertDescription>
              </Alert>
            )}
            <Sizes offer={found} more={more} ticked={ticked} onTick={(label, on) => setTicked((before) => (on ? [...before, label] : before.filter((one) => one !== label)))} />
            <div className="flex flex-col gap-1.5">
              <div className="flex items-end gap-2">
                <Field label="Another size" className="w-44">
                  <Input
                    value={text}
                    maxLength={12}
                    spellCheck={false}
                    placeholder="R45, 45s or 5m"
                    onChange={(event) => setText(event.target.value)}
                    onKeyDown={(event) => {
                      if (event.key === 'Enter') {
                        event.preventDefault()
                        add()
                      }
                    }}
                  />
                </Field>
                <Button variant="outline" disabled={!asked} pending={moreQuery.isFetching} onClick={add}>Count its bars</Button>
              </div>
              {unknown && <p className="text-xs text-muted-foreground">R and its ticks for a range, or a length of time from 10 seconds to a day.</p>}
            </div>
            <ErrorText error={moreQuery.error} />
            <p className="text-sm text-muted-foreground">
              The bars are counted on the run’s last sessions. A smaller range costs more than it seems: half the size makes up to four times the bars, and more signals, each paying its spread.
              {unknownWait && ` ${unknownWait}`}
            </p>
            <Field label="Count them in" description="Each size is a try of the experiment they are counted in, and lowers what its best run is worth.">
              <Select value={joined} onChange={(event) => setCounted(event.target.value)}>
                {!found.experiment && <option value="">No experiment: they count among themselves</option>}
                {open.map((one) => (
                  <option key={one.id} value={one.id}>{one.title}</option>
                ))}
              </Select>
            </Field>
            <Button size="sm" variant="ghost" className="self-start" onClick={onExperiment}>Open an experiment for them</Button>
            {chosen.length > 0 && <p className="text-sm font-medium">{askingSaid(chosen)}</p>}
            <ErrorText error={ask.error} />
          </div>
        )}
      </QueryState>
    </Dialog>
  )
}
