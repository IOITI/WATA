// A script's page, its How it works tab: what the script does, in Markdown, written by the operator, by the AI
// agent (its describe_script), or LuxAlgo's write-up of an indicator taken from its Library. Every save is a new
// revision, none written again: the history lists them, any one put back as a new one. The text being written is
// the page's (`draft`): another tab keeps it, and leaving the page asks first.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, AlertTitle, Button, ButtonLink, Columns, ErrorText, Fold, formatDateTime, Hint, Panel, QueryState, Textarea, Views } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { BookOpen, History, Pencil, RotateCcw, Save, Sparkles } from 'lucide-react'
import { useId, useState } from 'react'
import { Link, useSearchParams } from 'react-router'

import { NEW, withAgent } from '@/features/agent/model'
import { useAgentState } from '@/features/agent/useConversation'
import { useSession } from '@/features/auth/auth-context'
import { useLuxAlgoStatus } from '@/features/ta/luxalgo/useLuxAlgo'
import { api, ApiError } from '@/lib/api'
import type { TaScript, TaScriptHow, TaScriptHowMeta, TaScriptSummary } from '@/lib/types'

import { WriteUp } from '../WriteUp'
import { howBy, howShown } from './scriptPageModel'

/** The longest How it works kept (MAX_HOW of src/admin/script_details.py). */
export const MAX_HOW = 30_000

export interface HowDraft {
  text: string
  /** The revision it was started from: one saved meanwhile is not written over (409). */
  revision: number
  /** The text it was started from: unchanged, leaving loses nothing. */
  original: string
}

const howKey = (id: string) => ['ta-script-how', id]
const historyKey = (id: string) => ['ta-script-how-history', id]

/** "Written by you, 3 Nov 2026 14:02 · revision 2", leading to LuxAlgo's page or the agent's conversation. */
function Byline({ meta, timeZone, revision = true }: { meta: TaScriptHowMeta; timeZone: string; revision?: boolean }) {
  const by = howBy(meta)
  const who = !by.href ? by.said : by.href.startsWith('http') ? (
    <a href={by.href} target="_blank" rel="noreferrer" className="underline underline-offset-4">{by.said}</a>
  ) : (
    <Link to={by.href} className="underline underline-offset-4">{by.said}</Link>
  )
  const taken = meta.from?.provider === 'luxalgo' && meta.by === 'operator' ? ', taken by you' : ''
  return (
    <p className="text-xs text-muted-foreground">
      {meta.from?.provider === 'luxalgo' ? who : <>Written by {who}</>}
      {taken}
      {meta.at ? `, ${formatDateTime(meta.at, timeZone, false)}` : ''}
      {revision ? ` · revision ${meta.revision}` : ''}
    </p>
  )
}

/** Its revisions, the newest first: each shown on demand, and put back as a new one. */
function HowHistory({ script, current, onRestore, restoring }: {
  script: TaScriptSummary
  current: number
  onRestore: (entry: TaScriptHow) => void
  restoring: boolean
}) {
  const { timezone } = useSession()
  const history = useQuery({ queryKey: historyKey(script.id), queryFn: () => api.taScriptHowHistory(script.id) })
  const [open, setOpen] = useState<number | null>(null)
  const textId = useId()
  return (
    <Panel title="Its revisions" description="Every save is kept: one put back becomes the newest." density="compact">
      <QueryState query={history}>
        {({ items }) => (
          <ul aria-label="Its revisions" className="divide-y divide-border/60">
            {items.map((entry) => (
              <li key={entry.revision} className="flex flex-col gap-2 py-3">
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="text-sm font-medium">
                      Revision {entry.revision}
                      {entry.revision === current ? ' · now' : ''}
                      {!entry.text ? ' · emptied' : ''}
                    </p>
                    <Byline meta={entry} timeZone={timezone} revision={false} />
                  </div>
                  <div className="flex gap-2">
                    {entry.text && (
                      <Button variant="ghost" size="sm" aria-expanded={open === entry.revision} aria-controls={`${textId}-${entry.revision}`}
                        onClick={() => setOpen(open === entry.revision ? null : entry.revision)}>
                        {open === entry.revision ? 'Hide it' : 'Show it'}
                      </Button>
                    )}
                    {entry.revision !== current && (
                      <Button variant="outline" size="sm" leftIcon={<RotateCcw className="size-3.5" />} pending={restoring}
                        onClick={() => onRestore(entry)}>
                        Put this one back
                      </Button>
                    )}
                  </div>
                </div>
                <Fold id={`${textId}-${entry.revision}`} open={open === entry.revision}>
                  <div className="rounded-xl border border-border/70 p-4">
                    <WriteUp markdown={howShown(entry.text, entry.from)} />
                  </div>
                </Fold>
              </li>
            ))}
          </ul>
        )}
      </QueryState>
    </Panel>
  )
}

export function ScriptHowTab({ script, draft, onDraft }: {
  script: TaScript
  draft: HowDraft | null
  onDraft: (draft: HowDraft | null) => void
}) {
  const { timezone } = useSession()
  const [params] = useSearchParams()
  const queryClient = useQueryClient()
  const how = useQuery({ queryKey: howKey(script.id), queryFn: () => api.taScriptHow(script.id) })
  const agentOn = !!useAgentState().data?.enabled
  const luxalgoOn = !!useLuxAlgoStatus().data?.enabled
  const fromLuxAlgo = script.origin?.provider === 'luxalgo' && !!script.origin.slug
  const [showHistory, setShowHistory] = useState(false)
  const [conflict, setConflict] = useState<string | null>(null)
  const fieldId = useId()
  const historyId = useId()

  /** A revision saved: the list's and the page's scripts, and the history read again; then the tab shows it. */
  const savedKeys = [historyKey(script.id), ['ta-scripts'], ['ta-script', script.id]]
  const saved = (answer: TaScriptHow) => queryClient.setQueryData(howKey(script.id), answer)

  const save = useAction({
    mutationFn: ({ text, revision }: { text: string; revision: number }) => api.saveTaScriptHow(script.id, text, revision),
    invalidates: savedKeys,
    failure: 'inline',
    onSuccess: (answer) => {
      setConflict(null)
      saved(answer)
      onDraft(null)
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) setConflict(error.message)
    },
  })

  // Another's revision saved meanwhile: the text written here saved over it, the one before kept in the history.
  const overIt = async () => {
    if (!draft) return
    const fresh = await queryClient.fetchQuery({ queryKey: howKey(script.id), queryFn: () => api.taScriptHow(script.id) })
    save.mutate({ text: draft.text, revision: fresh.revision })
  }

  const restore = useAction({
    mutationFn: (entry: TaScriptHow) => api.saveTaScriptHow(script.id, entry.text, how.data?.revision ?? 0),
    invalidates: savedKeys,
    success: (answer, entry) => ({ title: `Revision ${entry.revision} put back, as revision ${answer.revision}` }),
    failureTitle: 'It was not put back',
    onSuccess: (answer) => saved(answer),
  })

  const take = useAction({
    mutationFn: () => api.takeLuxAlgoDetails(script.id, true),
    invalidates: [howKey(script.id), historyKey(script.id), ['ta-scripts']],
    success: (answer) => ({
      title: answer.filled.includes('how') ? "LuxAlgo's write-up taken" : 'LuxAlgo gave no write-up of it',
      tone: answer.filled.includes('how') ? 'success' : 'neutral',
    }),
    failureTitle: "LuxAlgo's write-up was not taken",
    onSuccess: (answer) =>
      queryClient.setQueryData<TaScript>(['ta-script', script.id], (before) => (before ? { ...before, ...answer.script } : before)),
  })

  const edit = () => {
    setConflict(null)
    onDraft({ text: how.data?.text ?? '', revision: how.data?.revision ?? 0, original: how.data?.text ?? '' })
  }

  // Beside its title only the edit: the panel's action never wraps, and a phone has no room for more.
  const editButton = !draft && how.data && (
    <Button size="sm" leftIcon={<Pencil className="size-3.5" />} onClick={edit}>
      {how.data.text ? 'Edit' : 'Write it'}
    </Button>
  )
  const actions = (
    <div className="flex flex-wrap gap-2">
      {agentOn && (
        <Hint content="Its requests include “Write its How it works”: what it writes is kept here, every revision too">
          <ButtonLink href={withAgent(params, NEW)} variant="outline" size="sm" leftIcon={<Sparkles className="size-3.5" />}>
            Ask the AI agent
          </ButtonLink>
        </Hint>
      )}
      {fromLuxAlgo && luxalgoOn && (
        <Hint content="LuxAlgo's write-up of the indicator it was taken from, as a new revision: this one stays in the history">
          <Button variant="outline" size="sm" leftIcon={<BookOpen className="size-3.5" />} pending={take.isPending} onClick={() => take.mutate()}>
            Take LuxAlgo&apos;s
          </Button>
        </Hint>
      )}
      {(how.data?.revision ?? 0) > 0 && (
        <Button variant="ghost" size="sm" leftIcon={<History className="size-3.5" />} aria-expanded={showHistory} aria-controls={historyId}
          onClick={() => setShowHistory((before) => !before)}>
          {showHistory ? 'Hide its revisions' : 'Its revisions'}
        </Button>
      )}
    </div>
  )

  const changed = draft !== null && draft.text !== draft.original
  // Read, then written in its place.
  return (
    <Views value={draft ? 'written' : 'read'} order={['read', 'written']}>
      {draft ? (
        <Panel
          bar
          title="How it works"
          description="In Markdown: what it shows, how it decides, what its inputs change. Saved as a new revision."
          action={
            <div className="flex flex-wrap gap-2">
              <Button variant="ghost" size="sm" onClick={() => { setConflict(null); onDraft(null) }}>
                {changed ? 'Drop the changes' : 'Cancel'}
              </Button>
              <Button size="sm" leftIcon={<Save className="size-3.5" />} pending={save.isPending} disabled={!changed}
                onClick={() => save.mutate({ text: draft.text, revision: draft.revision })}>
                Save
              </Button>
            </div>
          }
        >
          <div className="flex flex-col gap-3">
            {conflict && (
              <Alert tone="warning">
                <AlertTitle>Saved meanwhile</AlertTitle>
                <p className="text-sm">{conflict}. What you wrote is still here.</p>
                <div className="mt-2 flex flex-wrap gap-2">
                  <Button size="sm" variant="outline" onClick={() => { setConflict(null); onDraft(null); void how.refetch() }}>
                    Read theirs (drop mine)
                  </Button>
                  <Button size="sm" pending={save.isPending} onClick={() => void overIt()}>
                    Save mine over it
                  </Button>
                </div>
              </Alert>
            )}
            {!conflict && <ErrorText error={save.error} />}
            <Columns density="compact">
              <div className="flex flex-col gap-1 text-xs">
                <label htmlFor={fieldId} className="text-text-secondary">Its text, in Markdown</label>
                <Textarea
                  id={fieldId}
                  value={draft.text}
                  rows={18}
                  maxLength={MAX_HOW}
                  className="font-mono text-sm"
                  onChange={(event) => onDraft({ ...draft, text: event.target.value })}
                  onKeyDown={(event) => {
                    if ((event.metaKey || event.ctrlKey) && event.key === 's') {
                      event.preventDefault()
                      if (changed && !save.isPending) save.mutate({ text: draft.text, revision: draft.revision })
                    }
                  }}
                />
                <span className="text-muted-foreground">
                  {draft.text.length.toLocaleString('en-GB')} of {MAX_HOW.toLocaleString('en-GB')} characters
                </span>
              </div>
              <section aria-label="As it will be shown" className="min-w-0 rounded-xl border border-border/70 p-4">
                {draft.text.trim() ? (
                  <WriteUp markdown={howShown(draft.text, null)} />
                ) : (
                  <p className="text-sm text-muted-foreground">Saved empty, the script has no How it works.</p>
                )}
              </section>
            </Columns>
          </div>
        </Panel>
      ) : (
        <div className="flex flex-col gap-4">
          <Panel bar title="How it works" action={editButton || undefined}>
            <QueryState query={how}>
              {(written) => (
                <div className="flex flex-col gap-3">
                  {(agentOn || (fromLuxAlgo && luxalgoOn) || written.revision > 0) && actions}
                  {written.text ? (
                    <>
                      <Byline meta={written} timeZone={timezone} />
                      <WriteUp markdown={howShown(written.text, written.from)} />
                    </>
                  ) : (
                    <p className="text-sm text-muted-foreground">
                      Nothing says yet what {script.name} does: write it, or ask the AI agent to.
                      {fromLuxAlgo ? " LuxAlgo's write-up of the indicator it was taken from can be taken as it." : ''}
                    </p>
                  )}
                </div>
              )}
            </QueryState>
          </Panel>
          <Fold id={historyId} open={showHistory}>
            <HowHistory script={script} current={how.data?.revision ?? 0} restoring={restore.isPending}
              onRestore={(entry) => restore.mutate(entry)} />
          </Fold>
        </div>
      )}
    </Views>
  )
}
