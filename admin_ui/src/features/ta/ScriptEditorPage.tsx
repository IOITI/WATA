// Technical Analysis › Indicators › a script: the Pine editor, its checks as the
// script is written and a test on WATA's prices; and, each a tab with its address
// (`?tab=`), the script drawn on a chart as it is written (its code beside it), what
// it does (its How it works), whether it can become a signal rule as it is, its
// backtests, the signal rules that run it and its versions. Its star and its family
// in the header, as the Indicators list shows them.

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, AlertTitle, Tabs, Button, ButtonLink, ErrorText, Fold, formatDateTime, Hint, Input, PageHeader, QueryState, TabPanel, WorkState } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { RouterLeaveGuard, RouterLink } from 'ioiti-ui/react-router'
import { ChartSpline, FlaskConical, History, Radar, Save, Sparkles } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'

import { FavouriteStar } from '@/components/FavouriteStar'
import { NotFoundState } from '@/components/NotFoundState'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { NEW, withAgent } from '@/features/agent/model'
import { useAgentState } from '@/features/agent/useConversation'
import { useSession } from '@/features/auth/auth-context'
import { isSignIn } from '@/features/auth/returnPath'
import { api, ApiError, isNotFound } from '@/lib/api'
import { LuxAlgoBadge } from '@/features/ta/luxalgo/LuxAlgoBadge'
import { indicatorPath, originSaid } from '@/features/ta/luxalgo/luxalgoModel'
import type { TaScript, TaScriptKind } from '@/lib/types'

import { chartsPath } from './chartLinks'
import { DiagnosticsList } from './editor/DiagnosticsList'
import { HistoryDialog } from './editor/HistoryDialog'
import { PineEditor } from './editor/PineEditor'
import { TestPanel } from './editor/TestPanel'
import type { TestDone } from './editor/TestPanel'
import { TestResult, TestRunning } from './editor/TestResult'
import { usePineReference, usePineWorker, useScriptCheck } from './editor/useScriptCheck'
import { ScriptBacktestsTab } from './script/ScriptBacktestsTab'
import { ScriptChartTab } from './script/ScriptChartTab'
import { ScriptFamily } from './script/ScriptFamily'
import { ScriptHistoryTab } from './script/ScriptHistoryTab'
import { ScriptHowTab } from './script/ScriptHowTab'
import type { HowDraft } from './script/ScriptHowTab'
import { lineOf, scriptTabHref, scriptTabOf, TAB_LABEL, tabsOf, versionOf } from './script/scriptPageModel'
import type { ScriptTab } from './script/scriptPageModel'
import { ScriptRulesTab } from './script/ScriptRulesTab'
import { ScriptRuleTab } from './script/ScriptRuleTab'
import { withAlerts } from './engine/ruleCheck'
import { declaredKind, declaredTitle, isKind, KIND_LABEL, TEMPLATES } from './templates'
import { useFavouriteScripts } from './useScriptDetails'

interface Draft {
  source: string
  name: string
  description: string
  /** The version the text was started from: a save made meanwhile is not overwritten (409). */
  base: number
}

function fromScript(script: TaScript): Draft {
  return { source: script.source, name: script.name, description: script.description, base: script.version }
}

/** One editor per script: another script, or the one just created, starts from its own text. */
export function ScriptEditorPage() {
  const { id } = useParams()
  return <ScriptEditor key={id ?? 'new'} id={id} />
}

function ScriptEditor({ id }: { id: string | undefined }) {
  const [searchParams, setSearchParams] = useSearchParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { timezone, backtests_enabled: backtestsEnabled } = useSession()
  const newKind: TaScriptKind = isKind(searchParams.get('kind')) ? (searchParams.get('kind') as TaScriptKind) : 'indicator'

  const scriptQuery = useQuery({
    queryKey: ['ta-script', id],
    queryFn: () => api.taScript(id as string),
    enabled: !!id,
    // What is being edited is not replaced by a refetch behind its back.
    refetchOnWindowFocus: false,
  })
  const script = id ? scriptQuery.data : undefined
  // The script's views, each a tab with its address; a new script is its editor alone.
  const tabs = script ? tabsOf(script.kind, backtestsEnabled) : []
  const views = tabs.map((entry: ScriptTab) => ({ id: entry, label: TAB_LABEL[entry], href: scriptTabHref(entry) }))
  const tab = scriptTabOf(searchParams.get('tab'), tabs)
  const setTab = (next: string) =>
    setSearchParams(
      (current) => {
        const params = new URLSearchParams(current)
        if (next === 'editor') params.delete('tab')
        else params.set('tab', next)
        if (next !== 'backtests' && next !== 'rule') params.delete('version')
        params.delete('line')
        return params
      },
      { replace: true },
    )
  // What the History tab says each version was used by: the script's runs and the rules.
  const historyRuns = useQuery({
    queryKey: ['backtests', 'script', id],
    queryFn: () => api.scriptBacktests(id as string),
    enabled: tab === 'history' && tabs.includes('backtests'),
  })
  const historyRules = useQuery({ queryKey: ['ta-rules'], queryFn: api.taRules, enabled: tab === 'history' })

  const [draft, setDraft] = useState<Draft | null>(() =>
    id ? null : { source: TEMPLATES[newKind], name: '', description: '', base: 0 },
  )
  const [conflict, setConflict] = useState<string | null>(null)
  // The draft last sent to the AI agent for review: a change it proposes on it goes into the editor while it holds it.
  const [reviewed, setReviewed] = useState<string | null>(null)
  const [historyOpen, setHistoryOpen] = useState(false)
  // The last test that ran, drawn under the editor, and whether one is running.
  const [tested, setTested] = useState<TestDone | null>(null)
  const [testing, setTesting] = useState(false)
  // Its How it works being written: the page's, so that another tab keeps it and leaving asks first.
  const [howDraft, setHowDraft] = useState<HowDraft | null>(null)
  const howDirty = howDraft !== null && howDraft.text !== howDraft.original
  const favourite = useFavouriteScripts()
  // A script just created, or the changes saved as a copy: the page goes to it once that is drawn,
  // and what it leaves is saved, so the guard against losing changes lets it go.
  const [leavingTo, setLeavingTo] = useState<string | null>(null)
  useEffect(() => {
    if (leavingTo) navigate(`/ta/indicators/${leavingTo}`, { replace: !id })
  }, [leavingTo, navigate, id])

  // The script read (first, or again after a conflict): what the editor starts from.
  useEffect(() => {
    if (script && (draft === null || draft.base === 0)) setDraft(fromScript(script))
    // Only a script read for the first time replaces the draft.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [script])

  const source = draft?.source ?? ''
  const kind = declaredKind(source) ?? script?.kind ?? newKind
  const libraryName = kind === 'library' ? declaredTitle(source) ?? 'Library' : null

  const worker = usePineWorker()
  const reference = usePineReference()
  const check = useScriptCheck(source, libraryName, draft ? worker : null, reference)
  const libraries = check.result?.prepared?.libraries ?? []

  const dirty = useMemo(() => {
    if (!draft) return false
    if (!script) return draft.source !== TEMPLATES[newKind] || draft.name.trim() !== ''
    return draft.source !== script.source || draft.name !== script.name || draft.description !== script.description
  }, [draft, script, newKind])

  const update = useCallback((changes: Partial<Draft>) => setDraft((before) => (before ? { ...before, ...changes } : before)), [])

  // The unsaved draft sent to the AI agent for review: its conversation opens beside the editor.
  const agentOn = !!useAgentState().data?.enabled
  const review = useMutation({
    mutationFn: (sent: Draft) => api.reviewScriptWithAgent(script!.id, sent.base, sent.source),
    onSuccess: (made, sent) => {
      setReviewed(sent.source)
      navigate(withAgent(searchParams, made.id))
    },
  })

  const saveMutation = useAction({
    mutationFn: async (): Promise<TaScript> => {
      if (!draft) throw new Error('Nothing to save')
      const name = draft.name.trim() || declaredTitle(draft.source) || `Untitled ${KIND_LABEL[kind].toLowerCase()}`
      if (!id) return api.createTaScript({ name, source: draft.source, description: draft.description })
      return api.saveTaScript(id, { base_version: draft.base, source: draft.source, name, description: draft.description })
    },
    invalidates: [['ta-scripts'], ['ta-library']],
    failure: 'inline',
    onSuccess: (saved) => {
      setConflict(null)
      queryClient.setQueryData(['ta-script', saved.id], saved)
      setDraft(fromScript(saved))
      if (!id) setLeavingTo(saved.id)
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409 && error.message.includes('saved meanwhile')) {
        setConflict(error.message)
      }
    },
  })

  const copyMutation = useAction({
    mutationFn: () => {
      if (!draft) throw new Error('Nothing to save')
      return api.createTaScript({
        name: `${draft.name.trim() || 'Script'} (copy)`,
        source: draft.source,
        description: draft.description,
      })
    },
    invalidates: [['ta-scripts']],
    onSuccess: (copy) => {
      setConflict(null)
      setLeavingTo(copy.id)
    },
  })

  const reload = async () => {
    const fresh = await queryClient.fetchQuery({ queryKey: ['ta-script', id], queryFn: () => api.taScript(id as string) })
    setDraft(fromScript(fresh))
    setConflict(null)
  }

  const save = useCallback(() => {
    if (dirty && !saveMutation.isPending) saveMutation.mutate()
  }, [dirty, saveMutation])

  const title = draft?.name.trim() || script?.name || `New ${KIND_LABEL[newKind].toLowerCase()}`
  const errors = check.diagnostics.filter((diagnostic) => diagnostic.severity === 'error').length

  const saveButton = (
    <Button
      size="sm"
      leftIcon={<Save className="size-3.5" />}
      pending={saveMutation.isPending}
      done={saveMutation.isSuccess}
      doneText="Saved"
      disabled={!dirty}
      onClick={save}
    >
      {dirty ? 'Save' : 'Saved'}
    </Button>
  )

  if (id && isNotFound(scriptQuery.error)) {
    return (
      <NotFoundState
        title="No such script"
        description="No indicator, strategy or library has this address: it may have been deleted, or the address is mistyped."
        suggestions={[
          { label: 'Indicators', href: '/ta/indicators', description: 'Every script kept' },
          { label: 'New script', href: '/ta/indicators/new', description: 'Write one' },
        ]}
      />
    )
  }

  return (
    <>
      <PageHeader
        // A script kept has its own name, once it is read: until then the one its link said.
        title={id && !script ? (scriptQuery.isError ? 'Script' : undefined) : title}
        description={
          script ? (
            <>
              <span className="flex flex-wrap items-center gap-x-2">
                <FavouriteStar on={!!script.favourite} name={script.name} className="-ml-1"
                  onToggle={() => favourite.mutate({ ids: [script.id], favourite: !script.favourite })} />
                {`${KIND_LABEL[script.kind]} · Pine v${script.pine_version} · version ${script.version}, saved ${formatDateTime(script.updated_at, timezone, false)}`}
                <ScriptFamily script={script} />
              </span>
              {script.origin && (
                <span className="mt-1 flex flex-wrap items-center gap-x-2">
                  <LuxAlgoBadge origin={script.origin} />
                  {script.origin.slug ? (
                    <Link to={indicatorPath(script.origin.slug)} className="underline-offset-4 hover:underline">
                      {originSaid(script.origin)}
                    </Link>
                  ) : (
                    originSaid(script.origin)
                  )}
                </span>
              )}
            </>
          ) : id ? undefined : (
            `A new ${KIND_LABEL[newKind].toLowerCase()}: it is kept once saved.`
          )
        }
        actions={
          <>
            {script && (
              <Button variant="outline" size="sm" leftIcon={<History className="size-3.5" />} onClick={() => setHistoryOpen(true)}>
                History
              </Button>
            )}
            {/* The next steps of a script that runs, each a page of its own: as saved, not as being edited. */}
            {script && kind !== 'library' && (
              <>
                <ButtonLink href={chartsPath({ script: script.id })} variant="outline" size="sm" leftIcon={<ChartSpline className="size-3.5" />}>
                  Open in Charts
                </ButtonLink>
                {backtestsEnabled && (
                  <Hint content={`Backtest version ${script.version}, the one saved last`}>
                    <ButtonLink
                      href={`/backtests/new?script=${script.id}&version=${script.version}`}
                      variant="outline"
                      size="sm"
                      leftIcon={<FlaskConical className="size-3.5" />}
                    >
                      Backtest v{script.version}
                    </ButtonLink>
                  </Hint>
                )}
                <ButtonLink href={`/ta/signals?new=${script.id}`} variant="outline" size="sm" leftIcon={<Radar className="size-3.5" />}>
                  New signal rule
                </ButtonLink>
                <ButtonLink href={withAgent(searchParams, NEW)} variant="outline" size="sm" leftIcon={<Sparkles className="size-3.5" />}>
                  Ask the AI agent
                </ButtonLink>
                {dirty && agentOn && (
                  <Hint content="The agent reads your changes, unsaved, checks them and proposes a fix you put in here, or not">
                    <Button variant="outline" size="sm" leftIcon={<Sparkles className="size-3.5" />} pending={review.isPending}
                      onClick={() => draft && review.mutate(draft)}>
                      Ask about this draft
                    </Button>
                  </Hint>
                )}
              </>
            )}
            <Hint content={errors > 0 ? 'It can be saved with its errors, and fixed later' : null} wrap={!dirty}>
              {saveButton}
            </Hint>
          </>
        }
      />

      {script && (
        <AgentSheet
          subject={{ kind: 'script', id: script.id, label: script.name, version: script.version }}
          // A new version of this script, while the editor holds changes not saved: they would be left behind. One made
          // on a draft reviewed goes into the editor instead, while the editor holds that draft.
          blockedFor={(proposal, conversation) => {
            if (proposal.kind !== 'script' || proposal.script?.id !== script.id || !dirty) return null
            if (conversation.subject?.kind === 'draft') {
              return draft?.source === reviewed ? null : 'The editor changed since you asked: ask again, or make the change by hand.'
            }
            return 'Save or drop your changes in the editor first: applying it saves a new version.'
          }}
          // A new version saved from its proposal: the editor starts again from it; one put in the editor: unsaved there.
          onApplied={(proposal) => {
            if (proposal.kind !== 'script' || proposal.script?.id !== script.id) return
            if (proposal.result?.into_editor && proposal.draft) {
              void api.taScriptVersion(proposal.draft.id, proposal.draft.version)
                .then((version) => setDraft((current) => (current ? { ...current, source: version.source } : current)))
              return
            }
            void queryClient.fetchQuery({ queryKey: ['ta-script', script.id], queryFn: () => api.taScript(script.id) })
              .then((fresh) => setDraft(fromScript(fresh)))
          }}
        />
      )}
      <QueryState isPending={!!id && scriptQuery.isPending} error={id ? scriptQuery.error : null} hasData={!!draft}>
        {draft && (
          <>
            {script && (
              <Tabs
                label="Views of the script"
                tabs={views}
                value={tab}
                onChange={setTab}
                linkComponent={RouterLink}
                renderContent={false}
              />
            )}
            {conflict && (
              <Alert tone="warning">
                <AlertTitle>Changed elsewhere</AlertTitle>
                <p className="text-sm">{conflict}.</p>
                <div className="mt-2 flex flex-wrap gap-2">
                  <Button size="sm" variant="outline" onClick={() => void reload()}>
                    Reload it (drop these changes)
                  </Button>
                  <Button size="sm" pending={copyMutation.isPending} onClick={() => copyMutation.mutate()}>
                    Save these changes as a copy
                  </Button>
                </div>
              </Alert>
            )}
            {!conflict && <ErrorText error={saveMutation.error} />}

            {/* Kept while another tab is shown: its draft, its undo and the test's choices stay. */}
            <div hidden={tab !== 'editor'} className="flex flex-col gap-4">
              <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_24rem]">
                <div className="flex min-w-0 flex-col gap-3">
                  <div className="grid gap-2 sm:grid-cols-[minmax(0,16rem)_minmax(0,1fr)]">
                    <Input
                      aria-label="Name"
                      placeholder={declaredTitle(source) ?? 'Name'}
                      value={draft.name}
                      onChange={(event) => update({ name: event.target.value })}
                    />
                    <Input
                      aria-label="Description"
                      placeholder="What it shows, in a sentence"
                      value={draft.description}
                      onChange={(event) => update({ description: event.target.value })}
                    />
                  </div>
                  <PineEditor
                    value={draft.source}
                    onChange={(next) => update({ source: next })}
                    diagnostics={check.diagnostics}
                    label={`Pine source of ${title}`}
                    onSave={save}
                    functions={reference?.functions}
                    reveal={tab === 'editor' ? lineOf(searchParams.get('line')) : null}
                    className="h-[60vh] min-h-[420px]"
                  />
                  <DiagnosticsList diagnostics={check.diagnostics} checking={check.checking} />
                  <Fold open={libraries.length > 0}>
                    <p className="text-xs text-muted-foreground">
                      Libraries inlined: {libraries.map((library) => `${library.name} (version ${library.version})`).join(', ')}.
                    </p>
                  </Fold>
                </div>
                <div className="flex min-w-0 flex-col gap-4">
                  {kind === 'library' ? (
                    <section className="rounded-2xl border border-border/70 p-5 text-sm text-text-secondary glass-card">
                      A library runs inside the scripts that import it:{' '}
                      <code className="font-mono text-xs">
                        import you/{libraryName}/1 as {libraryName ? libraryName.charAt(0).toLowerCase() + libraryName.slice(1) : 'lib'}
                      </code>
                      . It is checked here inside an empty indicator.
                    </section>
                  ) : (
                    <TestPanel
                      prepared={check.result?.compiled ? check.result.prepared : null}
                      inputs={check.result?.compiled?.inputs ?? []}
                      worker={worker}
                      scriptId={script?.id ?? null}
                      scriptName={title}
                      onStart={() => setTesting(true)}
                      onResult={(result) => {
                        setTesting(false)
                        setTested(result)
                      }}
                    />
                  )}
                </div>
              </div>
              {/* The test at work, then what it found; run again, the last one stays until the next is there. */}
              <Fold open={kind !== 'library' && (testing || tested !== null)}>
                <WorkState pending={testing && tested === null} done={tested !== null} doneText="Test done" work={<TestRunning scriptName={title} />}>
                  {tested && <TestResult run={tested} scriptName={title} timeZone={timezone} />}
                </WorkState>
              </Fold>
            </div>
            {/* The other views, one in place of another. The editor, there all along, is shown in their place at once. */}
            {script && (
              <div hidden={tab === 'editor'}>
                <TabPanel tabs={views} value={tab}>
                  {tab === 'rule' && (
                    <ScriptRuleTab
                      script={script}
                      version={versionOf(searchParams.get('version'), script) ?? script.version}
                      dirty={dirty}
                      draftCheck={check.result?.ruleCheck ?? null}
                      onAddAlerts={(chosen) => {
                        const taken = (check.result?.ruleCheck?.alerts ?? []).map((alert) => alert.title).filter((title): title is string => title !== null)
                        update({ source: withAlerts(source, chosen, taken) })
                        setTab('editor')
                      }}
                    />
                  )}
                  {tab === 'chart' && (
                    <ScriptChartTab
                      script={script}
                      value={draft.source}
                      onChange={(next) => update({ source: next })}
                      prepared={check.result?.compiled ? check.result.prepared : null}
                      diagnostics={check.diagnostics}
                      checking={check.checking}
                      dirty={dirty}
                      title={title}
                      onSave={save}
                      functions={reference?.functions}
                    />
                  )}
                  {tab === 'how' && <ScriptHowTab script={script} draft={howDraft} onDraft={setHowDraft} />}
                  {tab === 'backtests' && <ScriptBacktestsTab script={script} version={versionOf(searchParams.get('version'), script)} />}
                  {tab === 'rules' && <ScriptRulesTab script={script} />}
                  {tab === 'history' && (
                    <ScriptHistoryTab
                      script={script}
                      runs={historyRuns.data?.items ?? []}
                      rules={historyRules.data?.rules ?? []}
                      backtests={tabs.includes('backtests')}
                      onRestore={(restored) => {
                        update({ source: restored })
                        setTab('editor')
                      }}
                    />
                  )}
                </TabPanel>
              </div>
            )}
          </>
        )}
      </QueryState>

      {script && draft && (
        <HistoryDialog
          open={historyOpen}
          onClose={() => setHistoryOpen(false)}
          script={script}
          current={draft.source}
          onRestore={(restored) => {
            update({ source: restored })
            setHistoryOpen(false)
          }}
        />
      )}
      <RouterLeaveGuard
        when={(dirty || howDirty) && leavingTo === null}
        allowed={isSignIn}
        message={
          dirty && howDirty
            ? 'The script and its How it works have changes. Nothing of them has been saved.'
            : dirty
              ? 'The script has changes. Nothing of it has been saved.'
              : 'Its How it works has changes. Nothing of them has been saved.'
        }
        stayLabel="Stay on this page"
        leaveLabel="Leave and discard"
      />
    </>
  )
}
