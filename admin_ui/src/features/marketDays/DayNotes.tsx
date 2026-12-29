// What was noted of a session (GET /api/market-days/notes, internal/admin/daynotes): why it failed or worked, as Claude,
// the AI agent or the operator wrote it once the result was known. A note is never changed: a later one answers it, and
// then stands for it wherever causes are counted (features/failures). The operator writes theirs here.

import { useQuery } from '@tanstack/react-query'
import {
  Badge,
  Button,
  cn,
  Combobox,
  ErrorText,
  Field,
  Fold,
  formatDateTime,
  Hint,
  MultiSelect,
  QueryState,
  Section,
  Textarea,
  TextLink,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { PencilLine } from 'lucide-react'
import { useState } from 'react'

import { useSession } from '@/features/auth/auth-context'
import { RunPeekLink } from '@/features/backtests/RunPeek'
import {
  answeredNotes,
  CAUSE_IDS,
  CAUSES,
  causePath,
  failuresPath,
  MOST_CAUSES,
  noteBy,
  strategyName,
  strategyPath,
  strategySaid,
} from '@/features/failures/failures'
import { api } from '@/lib/api'
import type { DayCause, DayNote, DayStrategy } from '@/lib/types'

import { dayCausesQuery, MARKET_DAYS_KEY, marketDayNotesQuery } from './marketDaysQuery'

const MOST_CHARACTERS = 2000
const CAUSE_OPTIONS = CAUSE_IDS.map((id) => ({ value: id, label: CAUSES[id].label, description: CAUSES[id].said }))

/** A cause of a strategy, leading to its page; of none, only named. */
export function CauseBadge({ cause, strategy }: { cause: DayCause; strategy?: string | null }) {
  const { label, said } = CAUSES[cause] ?? { label: cause, said: '' }
  const badge = <Badge tone={cause === 'worked' ? 'success' : 'neutral'}>{label}</Badge>
  return <Hint content={said}>{strategy ? <TextLink href={causePath(cause, { strategy })}>{badge}</TextLink> : <span>{badge}</span>}</Hint>
}

/** A note as it was written, with what it rests on. */
export function NoteItem({ note, about, answered = false, onAnswer }: {
  note: DayNote
  /** What it is about, named; left out where the page is about it. */
  about?: DayStrategy | null
  /** A later note stands for it. */
  answered?: boolean
  onAnswer?: () => void
}) {
  const { timezone } = useSession()
  const by = noteBy(note)
  const strategy = strategyPath(note.about)
  return (
    <article className={cn('space-y-1.5 text-sm', answered && 'text-muted-foreground')} aria-label={`Note by ${by.label}`}>
      <p className="flex flex-wrap items-center gap-1.5">
        {note.causes.map((cause) => (
          <CauseBadge key={cause} cause={cause} strategy={note.about} />
        ))}
        {answered && (
          <Hint content="A later note answers it, and is counted in its place">
            <Badge tone="neutral" variant="outline">Answered</Badge>
          </Hint>
        )}
      </p>
      <p className="whitespace-pre-wrap break-words">{note.text}</p>
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
        <span>
          {by.href ? <TextLink href={by.href}>{by.label}</TextLink> : by.label}, {formatDateTime(note.at, timezone, false)}
        </span>
        {about !== undefined && (
          <span>
            {strategy ? <>About <TextLink href={strategy}>{about ? strategyName(about) : note.about}</TextLink></> : 'Names no strategy: counted for none unless its runs are all of one'}
          </span>
        )}
        {note.runs.map((run) => (
          <RunPeekLink key={run} id={run} className="font-mono underline underline-offset-2">{run}</RunPeekLink>
        ))}
        {note.experiment && <TextLink href={`/backtests?experiment=${encodeURIComponent(note.experiment)}`}>Its experiment</TextLink>}
        {note.task && <TextLink href={`/agent/${encodeURIComponent(note.task)}`}>Its research task</TextLink>}
        {onAnswer && !answered && (
          <Button variant="link" size="sm" className="h-auto p-0 text-xs" onClick={onAnswer}>Answer it</Button>
        )}
      </p>
    </article>
  )
}

function NoteForm({ day, asset, answering, strategies, onWritten, onCancel }: {
  day: string
  asset: string
  answering: DayNote | null
  strategies: readonly DayStrategy[]
  onWritten: () => void
  onCancel: () => void
}) {
  const [causes, setCauses] = useState<string[]>(() => answering?.causes ?? [])
  const [text, setText] = useState('')
  // The live rule comes first: it is what a day is noted for, unless another is chosen.
  const [chosen, setChosen] = useState<string | null | undefined>(undefined)
  const fixed = answering?.about ?? null
  const about = fixed ?? (chosen === undefined ? strategies.find((one) => one.mode === 'live')?.strategy ?? null : chosen)
  const write = useAction({
    mutationFn: () => api.addDayNote({ day, asset, causes: causes as DayCause[], text: text.trim(), about: about ?? undefined, answers: answering?.id }),
    invalidates: [MARKET_DAYS_KEY],
    failure: 'inline',
    success: () => ({ title: 'Note written' }),
    onSuccess: onWritten,
  })
  const why = causes.length === 0 ? 'Choose at least one cause' : !text.trim() ? 'Say what shows it' : null
  return (
    <form
      className="space-y-3 pt-3"
      aria-label={answering ? 'Answer the note' : 'A note of yours'}
      onSubmit={(event) => {
        event.preventDefault()
        if (!why) write.mutate()
      }}
    >
      <Field label="Causes" htmlFor="day-note-causes" description="Only those you saw: they are counted.">
        <MultiSelect id="day-note-causes" value={causes} onChange={setCauses} max={MOST_CAUSES} options={CAUSE_OPTIONS} placeholder="What made the day what it was" />
      </Field>
      <Field label="What shows it">
        <Textarea rows={3} maxLength={MOST_CHARACTERS} value={text} onChange={(event) => setText(event.target.value)}
          placeholder="e.g. Two shorts in the first quarter hour, against a straight rise." />
      </Field>
      {!fixed && (
        <Field label="Whose day" htmlFor="day-note-about" description="A note that names no strategy is read, and counted for none.">
          <Combobox id="day-note-about" className="w-full" value={about} onChange={setChosen} placeholder="No strategy"
            options={strategies.map((one) => ({ value: one.strategy, label: strategyName(one), description: strategySaid(one) }))} />
        </Field>
      )}
      <div className="flex items-center justify-end gap-2">
        <Button type="button" variant="ghost" size="sm" onClick={onCancel} disabled={write.isPending}>Cancel</Button>
        <Hint content={why ?? undefined} wrap={!!why}>
          <Button type="submit" size="sm" disabled={!!why} pending={write.isPending}>Write it</Button>
        </Hint>
      </div>
      <p className="text-xs text-muted-foreground">A note is never changed once written: a later one answers it.</p>
      <ErrorText error={write.error} />
    </form>
  )
}

/** The notes of a session, and the operator's own to write. */
export function DayNotes({ day, asset, lockbox }: { day: string; asset: string; lockbox: boolean }) {
  const query = useQuery(marketDayNotesQuery(day))
  const [writing, setWriting] = useState<{ answering: DayNote | null } | null>(null)
  // The names of what the notes are about, and what a new one may be: read once they are needed.
  const named = useQuery({ ...dayCausesQuery({ asset }), enabled: writing !== null || (query.data?.notes.some((note) => note.about) ?? false) })
  const strategies = named.data?.strategies ?? []
  const answered = answeredNotes(query.data?.notes ?? [])
  return (
    <Section
      title="What was noted"
      description="Why the session failed or worked, written once its result was known."
      action={
        lockbox ? undefined : (
          <Button size="sm" variant="outline" leftIcon={<PencilLine className="size-3.5" />} aria-expanded={writing !== null}
            onClick={() => setWriting(writing ? null : { answering: null })}>
            Write a note
          </Button>
        )
      }
    >
      <div className="space-y-4">
        <Fold open={writing !== null}>
          {writing && (
            <NoteForm key={writing.answering?.id ?? 'new'} day={day} asset={asset} answering={writing.answering} strategies={strategies}
              onWritten={() => setWriting(null)} onCancel={() => setWriting(null)} />
          )}
        </Fold>
        <QueryState query={query}>
          {(found) =>
            found.notes.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {lockbox ? 'A session of the lock box is never noted: its results are kept for a candidate’s last check.' : 'Nobody noted this session.'}
              </p>
            ) : (
              <ul className="space-y-4">
                {found.notes.map((note) => (
                  <li key={note.id}>
                    <NoteItem note={note} about={strategies.find((one) => one.strategy === note.about) ?? null} answered={answered.has(note.id)}
                      onAnswer={lockbox ? undefined : () => setWriting({ answering: note })} />
                  </li>
                ))}
              </ul>
            )}
        </QueryState>
        <p className="text-xs">
          <TextLink href={failuresPath()}>What recurs, cause by cause</TextLink>
        </p>
      </div>
    </Section>
  )
}
