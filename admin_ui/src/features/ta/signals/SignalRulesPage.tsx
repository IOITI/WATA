// Technical Analysis › Signal rules: WATA's own signals. A rule runs a script on
// the bars of an asset of the Capital.com feed, and maps its alerts to signals:
// journaled only in shadow, sent to the trader once the rule is live. The TA
// engine (internal/engine) runs them; this page makes and switches them, and says
// of each what it still needs before it goes live. The rest is on its own page.

import { useQuery } from '@tanstack/react-query'
import {
  AdvancedDataTable,
  Alert,
  AlertDescription,
  Badge,
  Button,
  ConfirmAction,
  formatDay,
  PageHeader,
  QueryState,
  RelativeTime,
  Select,
  Skeleton,
  Dialog,
  TextLink,
  useDescribeError,
} from 'ioiti-ui'
import type { ColumnDef } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { Eye, Plus, PowerOff, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useSearchParams } from 'react-router'

import { ClaudeBadge } from '@/components/status'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AgentVerdict, VerdictBadge } from '@/features/agent/AgentVerdict'
import { ABOUT_PARAM, subjectOf } from '@/features/agent/model'
import { useVerdicts } from '@/features/agent/useConversation'
import { useSession } from '@/features/auth/auth-context'
import { useEdgeWatch } from '@/features/edgeWatch/useEdgeWatch'
import { madeByClaude } from '@/features/system/claude'
import { EngineLine } from '@/features/ta/monitor/EngineLine'
import { monitorHref } from '@/features/ta/monitor/monitorModel'
import { api } from '@/lib/api'
import type { TaRule, TaRuleMode, TaRules, TaRuleState } from '@/lib/types'

import { ComparisonPanel } from './ComparisonPanel'
import { DeleteRuleDialog } from './DeleteRuleDialog'
import { RuleDialog } from './RuleDialog'
import type { RuleDialogStart } from './RuleDialog'
import { barsLabel, byMode, conflictText, ENGINE_STATE, MODE_LABEL, newDraft, ruleDraftOfRun, rulePath, signalsSaid, updatesOf, wholeLine } from './ruleModel'
import type { RuleDraft } from './ruleModel'
import { dayIn } from '../data/wataBars'
import { paperCell } from './paper'
import { useRuleChecks } from '../ruleCheck/useRuleCheck'
import { edgeOf, entryOf, liveReadiness, needsSaid, NOT_READ, readingOf, shadowDays, stillNeeds, weekdaysSaid } from './readiness'
import { RuleMenu } from './RuleMenu'
import { RuleModeDialog } from './RuleModeDialog'
import { SignalJournal } from './SignalJournal'
import { useRuleActions } from './useRuleActions'

/** How the engine runs a rule: its state, and its last signal, or what is wrong with it. */
function EngineCell({ rule, state, timeZone }: { rule: TaRule; state: TaRuleState | null | undefined; timeZone: string }) {
  if (!state) {
    return <span className="text-xs text-muted-foreground">{rule.mode === 'off' ? 'Off' : state === null ? 'Not seen yet' : 'Not read yet'}</span>
  }
  const shown = ENGINE_STATE[state.state] ?? { label: state.state, tone: 'neutral' as const }
  const whole = wholeLine(state.figures, timeZone)
  return (
    <div className="min-w-0 max-w-56 whitespace-normal text-xs">
      <Badge tone={shown.tone}>{shown.label}</Badge>
      {state.state !== 'running' && state.detail ? (
        <p className="mt-0.5 line-clamp-2 text-muted-foreground">{state.detail}</p>
      ) : whole?.letGo ? (
        // Why, and the setting that holds its run, are on its page.
        <p className="mt-0.5">
          <TextLink href={`${rulePath(rule.id)}#engine`} className="text-warning accent:text-warning">Each new bar runs it whole</TextLink>
        </p>
      ) : (
        <p className="mt-0.5 text-muted-foreground">
          {state.last_alert_at ? <>Last signal <RelativeTime value={state.last_alert_at} timeZone={timeZone} past /></> : 'No signal yet'}
        </p>
      )}
    </div>
  )
}

/** Whether a rule could go live now, or what it still needs, under its mode: leads to its checks. */
function GoingLive({ href, needs }: { href: string; needs: string[] }) {
  return (
    <TextLink variant="hover" data-page-name={undefined} href={href} className="block">
      {needs.length === 0 ? <Badge tone="success">Ready to go live</Badge> : needsSaid(needs, 2)}
    </TextLink>
  )
}

/** What the selection basket does to the rules selected: never live, which is one rule at a time. */
type BulkAction = 'off' | 'shadow' | 'delete'

interface BulkOutcome {
  action: BulkAction
  /** Rules changed or deleted, and those asked. */
  done: number
  asked: number
  /** What stopped it before the end, if anything did. */
  error: Error | null
}

/** A live rule is switched or deleted alone, with its confirmation: it has no box. */
const selectableRule = (rule: TaRule) => rule.mode !== 'live'
const ruleName = (rule: TaRule) => rule.name

const BULK_DONE: Record<BulkAction, { verb: string; description: string }> = {
  off: { verb: 'switched off', description: 'The engine stops running them.' },
  shadow: { verb: 'switched to shadow', description: 'Their signals are journaled, never sent.' },
  delete: { verb: 'deleted', description: 'Their signals stay in the journal; their scripts stay on the Indicators page.' },
}

function rulesCounted(count: number): string {
  return `${count} rule${count === 1 ? '' : 's'}`
}

export function SignalRulesPage() {
  const { timezone, actions_enabled: actionsEnabled, backtests_enabled: backtestsEnabled } = useSession()
  const describe = useDescribeError()
  const rulesQuery = useQuery({ queryKey: ['ta-rules'], queryFn: api.taRules, refetchOnWindowFocus: false })
  const scriptsQuery = useQuery({ queryKey: ['ta-scripts'], queryFn: api.taScripts })
  const engineQuery = useQuery({ queryKey: ['ta-engine'], queryFn: api.taEngine, refetchInterval: 10_000 })
  // Each shadow rule's finished days traded on paper, by the backtests.
  const paperQuery = useQuery({ queryKey: ['backtest-paper'], queryFn: api.backtestPaper, enabled: backtestsEnabled, staleTime: 60_000 })
  const paper = paperQuery.data
  // Each rule's paper trades against its reference: the list's line and its readiness to go live.
  const edgesQuery = useEdgeWatch(backtestsEnabled)
  const edges = edgesQuery.data
  const rules: TaRules | undefined = rulesQuery.data
  const listed = useMemo(() => [...(rules?.rules ?? [])].sort(byMode), [rules])
  // What the AI agent last concluded on each rule (its go-live dossier, say).
  const verdictsQuery = useVerdicts((rules?.rules ?? []).map((rule) => `rule:${rule.id}`))
  const verdicts = verdictsQuery.data?.items
  const scripts = useMemo(() => scriptsQuery.data?.items ?? [], [scriptsQuery.data])
  const states = engineQuery.data?.rules
  // Each rule's script as a rule, as going live reads it.
  const ruleChecks = useRuleChecks()
  const needsOf = (rule: TaRule) =>
    stillNeeds(rule, entryOf(states, rule.id), edgeOf(edges, rule.id, backtestsEnabled), Date.now(), timezone, entryOf(ruleChecks.data?.rules, rule.id))

  const [dialog, setDialog] = useState<{ rule: TaRule | null; start: RuleDialogStart } | null>(null)

  // A rule asked for from elsewhere: from a script's page (?new=<script>), or made from a backtest
  // (?from-run=<run>). Its dialog opens once what it is made of is read, and the address forgets it as it closes.
  const [params, setParams] = useSearchParams()
  const askedScript = params.get('new')
  const askedRun = params.get('from-run')
  const fromRunQuery = useQuery({
    queryKey: ['backtest', askedRun],
    queryFn: () => api.backtest(askedRun ?? ''),
    enabled: Boolean(askedRun) && backtestsEnabled,
  })
  // An asset's tick, for a range read on another asset than the rule's.
  const assetsQuery = useQuery({ queryKey: ['data-assets', 'all'], queryFn: () => api.dataAssets('all'), enabled: Boolean(askedRun), staleTime: 60_000 })
  const askedDraft = useMemo((): RuleDraft | null => {
    if (!rules) return null
    if (askedScript) {
      const script = scripts.find((entry) => entry.id === askedScript && entry.kind !== 'library')
      return script ? newDraft(script, rules.instruments[0], rules.indices) : null
    }
    if (askedRun && fromRunQuery.data && assetsQuery.data) {
      const ticks = new Map(assetsQuery.data.items.map((asset) => [asset.ref, asset.tick]))
      return ruleDraftOfRun(fromRunQuery.data, rules.instruments, (ref) => ticks.get(ref))
    }
    return null
  }, [rules, scripts, askedScript, askedRun, fromRunQuery.data, assetsQuery.data])
  const shownDialog = dialog ?? (askedDraft ? { rule: null, start: 'edit' as const, draft: askedDraft } : null)
  // A rule asked about from its row: named by its name before the agent names it.
  const about = subjectOf(params.get(ABOUT_PARAM))
  const aboutRule = about?.kind === 'rule' ? rules?.rules.find((rule) => rule.id === about.id) : undefined
  const closeDialog = () => {
    setDialog(null)
    if (askedScript || askedRun) setParams({}, { replace: true })
  }
  const { changing, setChanging, deleting, setDeleting, askMode, askDelete, modeMutation, deleteMutation } =
    useRuleActions(rules?.revision)
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  // The rules the deletion of several is about, while it is asked.
  const [deletingMany, setDeletingMany] = useState<TaRule[] | null>(null)
  // The rules that lose days in shadow once those chosen are switched off, while it is asked.
  const [losing, setLosing] = useState<{ rule: TaRule; days: number }[] | null>(null)

  // A rule deleted meanwhile, or gone live, is no longer selected.
  const chosen = useMemo(() => (rules?.rules ?? []).filter((rule) => selected.has(rule.id) && selectableRule(rule)), [rules, selected])
  const chosenIds = useMemo(() => new Set(chosen.map((rule) => rule.id)), [chosen])
  /**
   * The rules chosen, one after the other, each with the revision the last change left (a deletion answers none:
   * the rules are read again). Stops at the first refusal, and says how far it went.
   */
  const bulkMutation = useAction({
    mutationFn: async ({ action, targets }: { action: BulkAction; targets: TaRule[] }): Promise<BulkOutcome> => {
      let revision = rules!.revision
      let done = 0
      try {
        for (const [index, rule] of targets.entries()) {
          if (action === 'delete') {
            await api.deleteTaRule(rule.id, revision)
            done += 1
            if (index < targets.length - 1) revision = (await api.taRules()).revision
          } else if (rule.mode !== action) {
            revision = (await api.setTaRuleMode(rule.id, action, revision)).revision
            done += 1
          }
        }
        return { action, done, asked: targets.length, error: null }
      } catch (error) {
        return { action, done, asked: targets.length, error: error instanceof Error ? error : new Error(String(error)) }
      }
    },
    invalidates: [['ta-rules'], ['ta-engine']],
    success: (outcome) =>
      outcome.error ? null : { title: `${rulesCounted(outcome.done)} ${BULK_DONE[outcome.action].verb}`, description: BULK_DONE[outcome.action].description },
    onSuccess: (outcome, { targets }) => {
      if (outcome.error && outcome.action === 'delete') {
        // The dialog stays, on what is left, with why.
        setDeletingMany(targets.slice(outcome.done))
      } else {
        setDeletingMany(null)
      }
      setLosing(null)
      if (!outcome.error) setSelected(new Set())
    },
  })
  /** Switches the rules chosen off: at once, unless some lose the weekdays they have in shadow. */
  const switchOff = () => {
    const now = Date.now()
    const lost = chosen.map((rule) => ({ rule, days: shadowDays(rule, now, timezone) })).filter((entry) => entry.days > 0)
    if (lost.length > 0) setLosing(lost)
    else bulkMutation.mutate({ action: 'off', targets: chosen })
  }
  const bulkError = bulkMutation.data?.error
    ? `Stopped after ${bulkMutation.data.done} of ${bulkMutation.data.asked}: ${conflictText(bulkMutation.data.error) ?? describe(bulkMutation.data.error)}`
    : null
  const allIn = (mode: TaRuleMode) => chosen.length > 0 && chosen.every((rule) => rule.mode === mode)

  // What its readiness reads besides the rule itself.
  const reading = readingOf([engineQuery, ruleChecks, ...(backtestsEnabled ? [edgesQuery] : [])])
  // Each cell two lines at most, what matters first: the rest is on the rule's own page.
  const columns = useMemo<ColumnDef<TaRule>[]>(
    () => [
      {
        id: 'name',
        header: 'Rule',
        accessorFn: (row) => `${row.name} ${row.script_name ?? ''} ${row.asset.key} ${barsLabel(row.bars)}`,
        sortable: true,
        cell: ({ row }) => {
          const verdict = verdicts?.[`rule:${row.id}`]
          const updates = updatesOf(row)
          const newer = updates.script !== null ? `v${updates.script}` : updates.libraries.map((entry) => `${entry.name} v${entry.to}`).join(', ')
          return (
            <div className="min-w-40 max-w-80 whitespace-normal">
              <p className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <TextLink variant="hover" className="min-w-0 break-words font-medium" href={rulePath(row.id)}>{row.name}</TextLink>
                {madeByClaude(row) && <ClaudeBadge />}
                {verdict && <VerdictBadge verdict={verdict} changedAt={row.run_changed_at} />}
              </p>
              <p className="break-words text-xs text-muted-foreground">
                {row.script_name ?? 'Deleted script'} v{row.script.version}{newer && ` (${newer} saved)`} · {row.asset.key}, {barsLabel(row.bars)}
              </p>
            </div>
          )
        },
      },
      {
        id: 'signals',
        header: 'Signals',
        accessorFn: (row) => row.indice,
        sortable: true,
        cell: ({ row }) => (
          <div className="min-w-0 whitespace-normal">
            {row.indice}
            <p className="text-xs text-muted-foreground">{signalsSaid(row) ?? 'no signal'}</p>
          </div>
        ),
      },
      {
        id: 'mode',
        header: 'Mode',
        accessorKey: 'mode',
        sortable: true,
        filterable: true,
        filterOptions: (['off', 'shadow', 'live'] as const).map((mode) => ({ value: mode, label: MODE_LABEL[mode] })),
        cell: ({ row }) => (
          <div className="w-44 max-w-full space-y-1 whitespace-normal text-xs">
            <div className="w-28">
              <Select
                aria-label={`Mode of ${row.name}`}
                value={row.mode}
                onChange={(event) => askMode(row, event.target.value as TaRuleMode)}
                options={(['off', 'shadow', 'live'] as const).map((mode) => ({
                  value: mode,
                  label: MODE_LABEL[mode],
                  disabled: mode === 'live' && row.mode !== 'live' && !actionsEnabled,
                }))}
              />
            </div>
            {row.mode === 'live' ? (
              <p className="text-muted-foreground">Since {formatDay(dayIn(Date.parse(row.mode_changed_at), timezone), false)}</p>
            ) : reading === 'read' ? (
              <GoingLive href={`${rulePath(row.id)}#going-live`} needs={needsOf(row)} />
            ) : reading === 'reading' ? (
              <Skeleton className="h-4 w-32" />
            ) : (
              <p className="text-muted-foreground">{NOT_READ}</p>
            )}
          </div>
        ),
      },
      {
        id: 'paper',
        header: 'On paper',
        cell: ({ row }) => {
          const line = paperCell(row.id, paper?.rules[row.id], row.mode, edges?.rules[row.id])
          if (!line) return <span className="text-xs text-muted-foreground">None yet</span>
          return (
            <div className="min-w-0 max-w-56 whitespace-normal text-xs">
              <TextLink variant="hover" data-page-name={undefined} href={line.href} className="whitespace-nowrap tabular-nums">{line.result}</TextLink>
              {line.verdict && <p className={line.warning ? 'text-warning' : 'text-muted-foreground'}>{line.verdict}</p>}
            </div>
          )
        },
      },
      {
        id: 'state',
        header: 'Engine',
        accessorFn: (row) => states?.[row.id]?.state ?? '',
        cell: ({ row }) => <EngineCell rule={row} state={entryOf(states, row.id)} timeZone={timezone} />,
      },
      {
        id: 'actions',
        header: 'Actions',
        align: 'right',
        cell: ({ row }) => <RuleMenu rule={row} onEdit={(start) => setDialog({ rule: row, start })} onDelete={() => askDelete(row)} />,
      },
    ],
    // askMode reads the latest rules through the mutation; the columns change with what they show.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [states, timezone, actionsEnabled, rules?.revision, paper, verdicts, edges, ruleChecks.data, reading],
  )

  const runnable = scripts.filter((script) => script.kind !== 'library')
  const change = changing
  const readiness =
    change?.mode === 'live'
      ? liveReadiness(change.rule, entryOf(states, change.rule.id), edgeOf(edges, change.rule.id, backtestsEnabled), Date.now(), timezone,
        entryOf(ruleChecks.data?.rules, change.rule.id))
      : []

  return (
    <>
      <PageHeader
        title="Signal rules"
        description="WATA's own signals: a script run on each bar of an asset as it closes, its alerts turned into signals for the trader."
        actions={
          <Button
            size="sm"
            leftIcon={<Plus className="size-4" />}
            disabled={!rules || runnable.length === 0}
            onClick={() => setDialog({ rule: null, start: 'edit' })}
          >
            New rule
          </Button>
        }
      />

      {engineQuery.data && (
        <EngineLine engine={engineQuery.data} timeZone={timezone}>
          <TextLink href={monitorHref({})}>Engine monitor</TextLink>
        </EngineLine>
      )}

      <QueryState query={rulesQuery}>
        {() => (
          <AdvancedDataTable<TaRule>
            title="Rules"
            searchPlaceholder="Search…"
            emptyTitle="No signal rule yet"
            emptyDescription="Make one with “New rule”: it starts in shadow, its signals journaled and never sent."
            data={listed}
            columns={columns}
            getRowId={(row) => row.id}
            defaultPageSize={20}
            rowLabel={ruleName}
            isRowSelectable={selectableRule}
            selectedRowIds={chosenIds}
            onSelectionChange={setSelected}
            selectionBasket={{
              noun: ['rule', 'rules'],
              actions: [
                {
                  id: 'off',
                  label: 'Switch off',
                  icon: <PowerOff className="size-3.5" />,
                  disabled: allIn('off') || bulkMutation.isPending,
                  title: allIn('off') ? 'They are off already' : undefined,
                  onClick: switchOff,
                },
                {
                  id: 'shadow',
                  label: 'Switch to shadow',
                  icon: <Eye className="size-3.5" />,
                  disabled: allIn('shadow') || bulkMutation.isPending,
                  title: allIn('shadow') ? 'They are in shadow already' : undefined,
                  onClick: () => bulkMutation.mutate({ action: 'shadow', targets: chosen }),
                },
                {
                  id: 'delete',
                  label: `Delete ${chosen.length}`,
                  icon: <Trash2 className="size-3.5" />,
                  variant: 'danger',
                  disabled: bulkMutation.isPending,
                  onClick: () => {
                    bulkMutation.reset()
                    setDeletingMany(chosen)
                  },
                },
              ],
            }}
          />
        )}
      </QueryState>
      {bulkError && !deletingMany && (
        <Alert tone="danger" role="alert">
          <AlertDescription>{bulkError}</AlertDescription>
        </Alert>
      )}
      {modeMutation.error && !changing && (
        <Alert tone="danger" role="alert">
          <AlertDescription>{conflictText(modeMutation.error) ?? describe(modeMutation.error)}</AlertDescription>
        </Alert>
      )}

      {rules && <SignalJournal rules={rules.rules} timeZone={timezone} />}
      {rules && rules.rules.length > 0 && <ComparisonPanel rules={rules.rules} timeZone={timezone} />}

      {rules && shownDialog && (
        <RuleDialog
          open
          rule={shownDialog.rule}
          draft={'draft' in shownDialog ? shownDialog.draft : undefined}
          start={shownDialog.start}
          rules={rules}
          scripts={scripts}
          onClose={closeDialog}
        />
      )}

      <RuleModeDialog change={change} revision={rules?.revision} readiness={readiness} onClose={() => setChanging(null)}
        verdict={change ? <AgentVerdict about={`rule:${change.rule.id}`} changedAt={change.rule.run_changed_at} /> : null} />
      <AgentSheet subject={about && aboutRule ? { ...about, label: aboutRule.name } : undefined} />

      <ConfirmAction
        open={losing !== null}
        title={`Switch ${rulesCounted(chosen.length)} off`}
        gesture="button"
        confirmLabel="Switch off"
        description={
          <div className="space-y-2">
            <p>Back in shadow, each of these starts its week again, and the paper trades it is judged on before it goes live:</p>
            <ul className="list-disc pl-5">
              {(losing ?? []).map(({ rule, days }) => (
                <li key={rule.id}>{rule.name}: {weekdaysSaid(days)} in shadow</li>
              ))}
            </ul>
          </div>
        }
        pending={bulkMutation.isPending}
        onConfirm={() => bulkMutation.mutate({ action: 'off', targets: chosen })}
        onClose={() => setLosing(null)}
      />

      <Dialog
        open={deletingMany !== null}
        onClose={() => setDeletingMany(null)}
        title={`Delete ${rulesCounted(deletingMany?.length ?? 0)}?`}
        size="sm"
        footer={
          <>
            <Button variant="ghost" size="sm" onClick={() => setDeletingMany(null)} disabled={bulkMutation.isPending}>
              Cancel
            </Button>
            <Button
              variant="danger"
              size="sm"
              pending={bulkMutation.isPending}
              onClick={() => deletingMany && bulkMutation.mutate({ action: 'delete', targets: deletingMany })}
            >
              Delete
            </Button>
          </>
        }
      >
        <p className="text-sm text-text-secondary">
          The engine stops running them. Their signals stay in the journal; their scripts stay on the Indicators page.
        </p>
        <ul className="mt-3 flex max-h-48 flex-col gap-1 overflow-auto text-sm">
          {(deletingMany ?? []).map((rule) => (
            <li key={rule.id} className="truncate">
              {rule.name}
            </li>
          ))}
        </ul>
        {bulkError && (
          <Alert tone="danger" role="alert" className="mt-3">
            <AlertDescription>{bulkError}</AlertDescription>
          </Alert>
        )}
      </Dialog>

      <DeleteRuleDialog
        rule={deleting}
        pending={deleteMutation.isPending}
        error={deleteMutation.error}
        onCancel={() => setDeleting(null)}
        onDelete={(rule) => deleteMutation.mutate(rule)}
      />
    </>
  )
}
