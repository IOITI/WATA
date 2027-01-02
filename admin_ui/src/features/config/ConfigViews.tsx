import {
  Alert,
  AlertDescription,
  AnnotatedSection,
  Badge,
  cn,
  EmptyText,
  FilterBar,
  formatDateTime,
  Input,
  PageHeader,
  Panel,
  param,
  ShowMore,
  Switch,
  Tabs,
  TextLink,
  Views,
} from 'ioiti-ui'
import { RouterLink, useAddressParam } from 'ioiti-ui/react-router'
import { Search } from 'lucide-react'
import { useEffect, useId, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router'

import type { MenuSection } from '@/components/navigation'
import { NotFoundState } from '@/components/NotFoundState'
import { useAddressSearch } from '@/components/useAddressSearch'
import { useSession } from '@/features/auth/auth-context'
import { plural } from '@/lib/plural'
import type { CatalogParam } from '@/lib/types'

import { ApplyCard } from './ApplyCard'
import { BackupsPanel } from './BackupsPanel'
import {
  blockAnchorOf,
  blocksOf,
  differsFromDefault,
  groupCounts,
  hrefOf,
  lookup,
  notDefault,
  searchParams,
  sectionsOf,
  segmentsOf,
  shownValue,
  valueOf,
  valueSaid,
} from './catalog'
import type { PlacedBlock } from './catalog'
import { BlockMark, GroupIcon, SectionIcon } from './configIcons'
import { CredentialsPanel } from './CredentialsPanel'
import { useConfigEditor } from './editor-context'
import { ParamRow, RuleBlock } from './ParamRow'

const VIEWS = [
  { id: 'settings', label: 'Settings', href: '/config' },
  { id: 'versions', label: 'Previous versions', href: '/config/versions' },
]

/** What every view of the page shows above itself: its title, the last save, the views. */
function ConfigFrame({ title, description, view, children }: { title: string; description: ReactNode; view: string; children: ReactNode }) {
  const { catalog, doc, lastSaved, dismissSaved, disabled } = useConfigEditor()
  const { timezone } = useSession()
  const navigate = useNavigate()
  return (
    <>
      <PageHeader title={title} description={description} />
      {lastSaved && <ApplyCard catalog={catalog} saved={lastSaved} onDismiss={dismissSaved} />}
      {disabled && (
        <Alert tone="neutral">
          <AlertDescription>
            Editing is switched off in the configuration (<code>admin.config_edit_enabled</code>). The file is shown
            read-only.
          </AlertDescription>
        </Alert>
      )}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Tabs
          tabs={VIEWS}
          value={view}
          renderContent={false}
          linkComponent={RouterLink}
          // A plain click is the page's to follow; a click with a modifier opens the link where the browser says.
          onChange={(id) => navigate(VIEWS.find((candidate) => candidate.id === id)?.href ?? '/config')}
        />
        <p className="text-xs text-muted-foreground">File last written {formatDateTime(doc.modified_at, timezone)}</p>
      </div>
      {children}
    </>
  )
}

/** A section of the menu, as the page heads the groups it holds. */
function SectionHeading({ section, id }: { section: MenuSection; id?: string }) {
  return (
    <h2 id={id} className="flex items-center gap-2 text-sm font-semibold text-foreground">
      <span className="flex size-7 items-center justify-center rounded-lg border border-border/70 bg-surface-raised/60">
        <SectionIcon section={section} />
      </span>
      {section}
    </h2>
  )
}

/** How many settings found are listed before "Show all". */
const FOUND_FIRST = 50

/** Settings found, each leading to its row: what it is now, and its default where it is another. */
function SettingsFound({ found, none }: { found: CatalogParam[]; none: string }) {
  const { catalog, draft, unsaved } = useConfigEditor()
  const [whole, setWhole] = useState(false)
  const listId = useId()
  if (found.length === 0) return <EmptyText>{none}</EmptyText>
  const titles = new Map(catalog.groups.map((group) => [group.id, group.title]))
  const shown = whole ? found : found.slice(0, FOUND_FIRST)
  return (
    <div className="space-y-3">
      <ul id={listId} aria-label="Settings found" className="divide-y divide-border/60 overflow-hidden rounded-2xl border border-border/70">
        {shown.map((param) => {
          const value = valueOf(draft, param.path)
          // One of each rule (`trade.rules[*]`): several values, none of them the setting's.
          const ofEach = param.path.includes('[*]')
          return (
            <li key={param.path}>
              <Link
                to={hrefOf(param)}
                className="grid gap-x-6 gap-y-1 px-4 py-3 text-sm hover:bg-surface-hover focus-ring sm:grid-cols-[minmax(0,1fr)_minmax(0,15rem)]"
              >
                <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="font-medium">{param.label}</span>
                  <span className="text-xs text-muted-foreground">{titles.get(param.group)}</span>
                  {unsaved.has(param.path) && <Badge tone="warning">Unsaved</Badge>}
                </span>
                {/* At the end of the line; under the name on a phone. */}
                <span className="min-w-0 [overflow-wrap:anywhere] sm:col-start-2 sm:row-span-2 sm:row-start-1 sm:text-right">
                  <span className="font-medium tabular-nums sm:block">{ofEach ? 'One for each rule' : valueSaid(param, value)}</span>
                  {differsFromDefault(param, value) && (
                    <span className="text-xs text-muted-foreground max-sm:ml-2">Default: {valueSaid(param, undefined)}</span>
                  )}
                </span>
                <span className="min-w-0">
                  <span className="block text-text-secondary">{param.help}</span>
                  <code className="block break-all text-xs text-muted-foreground">{param.path}</code>
                </span>
              </Link>
            </li>
          )
        })}
      </ul>
      {found.length > FOUND_FIRST && (
        <ShowMore shown={shown.length} total={found.length} controls={listId} onShowAll={() => setWhole(true)} onShowFewer={() => setWhole(false)} />
      )}
    </div>
  )
}

/** The knobs that are not in config.json, so that this page leads to all of them. */
const ELSEWHERE: { label: string; where: string; href?: string; what: string }[] = [
  { label: 'Pause of new entries', where: 'The dashboard', href: '/', what: 'Kept in the database: it survives restarts.' },
  { label: "Claude's pause", where: 'System › Claude', href: '/system', what: 'Every MCP call refused until resumed.' },
  { label: 'Research export', where: 'Backtests', href: '/backtests', what: 'Each finished day written for the lab.' },
  { label: "Dukascopy's keeper", where: 'Data › Dukascopy', href: '/data/providers/dukascopy', what: 'Prices kept up to date while the market is closed.' },
  { label: 'Signal rules', where: 'Technical Analysis › Signal rules', href: '/ta/signals', what: 'Live or shadow, their scripts, a rule’s own days of history.' },
  // Each browser's own, kept beside its light or dark theme (wata.theme.accent, .material).
  { label: 'Theme, accent and material', where: 'The Operator menu, top right', what: 'How this interface looks in this browser: nothing to save.' },
]

/** Which settings the list shows, kept in the address with the words searched: every one, or those changed from their default. */
const SHOWN = param.oneOf(['all', 'changed'] as const, 'all')

/** The page's start: a search over every parameter, its groups, and what the file holds that nothing reads. */
export function ConfigOverview() {
  const { catalog, draft, unsaved, doc } = useConfigEditor()
  const [query, setQuery] = useAddressSearch()
  const [shown, setShown] = useAddressParam('show', SHOWN)
  const changed = useMemo(() => notDefault(catalog, draft), [catalog, draft])
  const changedOnly = shown === 'changed'
  const searching = query.trim() !== ''
  const found = useMemo(() => {
    if (!searching) return changed
    const said = searchParams(catalog, query)
    return changedOnly ? said.filter((param) => changed.includes(param)) : said
  }, [catalog, query, searching, changed, changedOnly])

  return (
    <ConfigFrame
      title="Configuration"
      view="settings"
      description={`The ${catalog.params.length} settings of config.json: what each changes, and which services read it.`}
    >
      <FilterBar
        label="Find a setting"
        end={
          <Switch
            label={`Not the default (${changed.length})`}
            checked={changedOnly}
            onChange={(on) => setShown(on ? 'changed' : 'all')}
            className="gap-2"
          />
        }
      >
        <Input
          type="search"
          aria-label="Search the settings"
          placeholder="Name, effect or key…"
          leftIcon={<Search className="size-4" aria-hidden />}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="w-80 max-w-full"
        />
      </FilterBar>
      <Views value={searching || changedOnly ? 'found' : 'groups'}>
        {searching || changedOnly ? (
          <SettingsFound
            key={`${shown} ${query.trim()}`}
            found={found}
            none={!searching ? 'Every setting is at its default.' : changedOnly ? 'No setting changed from its default says that.' : 'No setting says that.'}
          />
        ) : (
          <div className="flex flex-col gap-6">
            {sectionsOf(catalog).map(({ section, groups }) => (
              <section key={section} aria-labelledby={`section-${section}`} className="space-y-3">
                <SectionHeading section={section} id={`section-${section}`} />
                <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
                  {groups.map((group) => {
                    const params = catalog.params.filter((param) => param.group === group.id)
                    const counts = groupCounts(params, draft, unsaved)
                    return (
                      <Link
                        key={group.id}
                        to={`/config/${group.id}`}
                        // A card as a Panel is, glass under the glass material, which still shows the pointer over it.
                        className="rounded-2xl border border-border/70 bg-surface/50 p-4 transition-colors hover:bg-surface-hover focus-ring dark:bg-surface/25 glass-card glass:hover:bg-surface-hover"
                      >
                        <p className="flex items-center gap-2 text-sm font-semibold">
                          <GroupIcon group={group.id} className="text-text-secondary" />
                          {group.title}
                        </p>
                        <p className="mt-1 text-sm text-muted-foreground">{group.summary}</p>
                        <div className="mt-3 flex flex-wrap gap-1.5">
                          <Badge variant="outline">{plural(counts.total, 'setting')}</Badge>
                          {counts.unsaved > 0 && <Badge tone="warning">{counts.unsaved} unsaved</Badge>}
                          {counts.changedFromDefault > 0 && <Badge>{counts.changedFromDefault} not the default</Badge>}
                          {counts.serverOnly > 0 && <Badge variant="outline">{counts.serverOnly} set on the server</Badge>}
                          {counts.unused > 0 && <Badge variant="outline">{counts.unused} read by nothing</Badge>}
                        </div>
                      </Link>
                    )
                  })}
                </div>
              </section>
            ))}
            {doc.unknown.length > 0 && (
              <Panel
                title="Unknown keys"
                description="In the file but read by no service: a typo, or a leftover of an earlier WATA. Nothing uses them."
              >
                <ul className="space-y-2 text-sm">
                  {doc.unknown.map((entry) => {
                    const nearest = entry.nearest ? lookup(catalog, entry.nearest) : undefined
                    return (
                      <li key={entry.path}>
                        <code className="break-all">{entry.path}</code>
                        {nearest && (
                          <span className="text-muted-foreground">
                            {' '}
                            — perhaps{' '}
                            <TextLink href={hrefOf(nearest)}>
                              {nearest.label}
                            </TextLink>
                            ?
                          </span>
                        )}
                      </li>
                    )
                  })}
                </ul>
              </Panel>
            )}
            <Panel title="Settings kept elsewhere" description="What changes WATA's work without being in config.json.">
              <ul className="grid gap-3 sm:grid-cols-2">
                {ELSEWHERE.map((entry) => (
                  <li key={entry.label} className="text-sm">
                    {entry.href ? (
                      <TextLink variant="hover" href={entry.href} className="font-medium" data-page-name={undefined}>
                        {entry.label}
                      </TextLink>
                    ) : (
                      <span className="font-medium text-foreground">{entry.label}</span>
                    )}{' '}
                    <span className="text-muted-foreground">({entry.where})</span>
                    <p className="text-text-secondary">{entry.what}</p>
                  </li>
                ))}
              </ul>
            </Panel>
          </div>
        )}
      </Views>
    </ConfigFrame>
  )
}

/** The groups of parameters by section of the menu: down the side on a wide screen, across the top on a phone. */
function GroupsNav({ current }: { current: string }) {
  const { catalog, unsaved } = useConfigEditor()
  const navRef = useRef<HTMLElement>(null)
  // On a phone the list runs across: the group shown is brought into it.
  useEffect(() => {
    navRef.current?.querySelector('[aria-current="page"]')?.scrollIntoView?.({ block: 'nearest', inline: 'center' })
  }, [current])
  return (
    <nav
      ref={navRef}
      aria-label="Groups of settings"
      className="min-w-0 lg:sticky lg:top-4 lg:max-h-[calc(100dvh-7rem)] lg:self-start lg:overflow-y-auto"
    >
      <div className="flex gap-3 overflow-x-auto pb-1 lg:block lg:space-y-4 lg:overflow-visible">
        {sectionsOf(catalog).map(({ section, groups }) => (
          <div key={section} className="flex shrink-0 items-center gap-1 lg:block">
            <p className="flex shrink-0 items-center gap-1.5 px-2 text-xs font-medium uppercase tracking-wide text-muted-foreground lg:mb-1 lg:px-3">
              <SectionIcon section={section} className="size-3.5" />
              {section}
            </p>
            <ul className="flex gap-1 lg:flex-col lg:gap-0.5">
              {groups.map((candidate) => {
                const waiting = catalog.params.filter((param) => param.group === candidate.id && unsaved.has(param.path)).length
                return (
                  <li key={candidate.id} className="shrink-0">
                    <Link
                      to={`/config/${candidate.id}`}
                      aria-current={candidate.id === current ? 'page' : undefined}
                      className={cn(
                        'flex items-center gap-2 rounded-lg px-3 py-1.5 text-sm hover:bg-surface-hover focus-ring',
                        // The group shown, in the accent where the look has one, as the menu's page is.
                        candidate.id === current
                          ? 'bg-surface-hover font-medium text-foreground accent:bg-brand-soft accent:text-brand-text'
                          : 'text-text-secondary',
                      )}
                    >
                      <GroupIcon group={candidate.id} className="size-3.5" />
                      <span className="whitespace-nowrap">{candidate.title}</span>
                      {waiting > 0 && <Badge tone="warning">{waiting}</Badge>}
                    </Link>
                  </li>
                )
              })}
            </ul>
          </div>
        ))}
      </div>
    </nav>
  )
}

/** Parameters of a group that go together, its heading and what they do beside them (above them where there is no room). */
function BlockView({ group, placed }: { group: string; placed: PlacedBlock }) {
  const { block, params } = placed
  return (
    <AnnotatedSection
      id={blockAnchorOf(block.id)}
      className="scroll-mt-18"
      title={
        <span className="inline-flex items-center gap-2">
          <BlockMark group={group} block={block.id} />
          {block.title}
        </span>
      }
      description={block.summary || undefined}
    >
      <div className="space-y-3">
        {segmentsOf(params).map((segment) =>
          segment.rule ? (
            <RuleBlock key={segment.rule} ruleType={segment.rule} params={segment.params} />
          ) : (
            segment.params.map((param) => <ParamRow key={param.path} param={param} />)
          ),
        )}
      </div>
    </AnnotatedSection>
  )
}

/**
 * One group of parameters, beside the list of groups: its blocks, each under its heading. The one the address names
 * (#p-…) is brought in sight and marked by the shell.
 */
export function ConfigGroupPage() {
  const { group: groupId } = useParams()
  const { catalog, formVersion } = useConfigEditor()
  const group = catalog.groups.find((candidate) => candidate.id === groupId)

  if (!group) {
    return (
      <NotFoundState
        title="No such group of settings"
        description="The configuration has no group of that name."
        suggestions={catalog.groups.slice(0, 3).map((candidate) => ({ label: candidate.title, href: `/config/${candidate.id}` }))}
      />
    )
  }
  const blocks = blocksOf(catalog, group.id)

  return (
    <ConfigFrame
      title={group.title}
      view="settings"
      description={
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <span className="inline-flex items-center gap-1.5 rounded-full border border-border/70 px-2 py-0.5 text-xs font-medium text-text-secondary">
            <SectionIcon section={group.section} className="size-3" />
            {group.section}
          </span>
          <span className="inline-flex items-center gap-1.5">
            <GroupIcon group={group.id} className="size-3.5" />
            {group.summary}
          </span>
        </span>
      }
    >
      <div className="grid grid-cols-[minmax(0,1fr)] gap-6 lg:grid-cols-[15rem_minmax(0,1fr)]">
        <GroupsNav current={group.id} />
        <div key={formVersion} className="min-w-0 space-y-6">
          {group.id === 'credentials' && <CredentialsPanel />}
          {/* The AI agent's provider: its key's card above its parameters. */}
          {group.id === 'agent' && <CredentialsPanel only={['anthropic.api']} />}
          {blocks.length > 1 && (
            <nav aria-label="In this group" className="flex flex-wrap gap-1.5">
              {blocks.map(({ block }) => (
                <Link
                  key={block.id}
                  to={`#${blockAnchorOf(block.id)}`}
                  className="rounded-full border border-border/70 px-2.5 py-1 text-xs text-text-secondary hover:bg-surface-hover focus-ring"
                >
                  {block.title}
                </Link>
              ))}
            </nav>
          )}
          {blocks.map((placed) => (
            <BlockView key={placed.block.id} group={group.id} placed={placed} />
          ))}
        </div>
      </div>
    </ConfigFrame>
  )
}

/** The versions kept beside the file, and what each save changed, key by key. */
export function ConfigVersionsView() {
  const { doc, history, catalog } = useConfigEditor()
  const { timezone } = useSession()
  return (
    <ConfigFrame title="Previous versions" view="versions" description="Each save keeps the file it replaces, and writes down what it changed.">
      <BackupsPanel configDoc={doc} timeZone={timezone} />
      <Panel bar title="History of changes" description="Newest first: the keys of each save, their values masked as the page shows them.">
        {history === undefined ? (
          <p className="text-sm text-muted-foreground">Reading…</p>
        ) : history.length === 0 ? (
          <p className="text-sm text-muted-foreground">No save written down yet.</p>
        ) : (
          <ol className="space-y-3">
            {history.map((entry) => (
              <li key={`${entry.at}-${entry.revision_after}`} className="rounded-lg border border-border/70 p-3 text-xs">
                <p className="font-medium text-foreground">
                  {formatDateTime(entry.at, timezone)} · {entry.action}
                  {entry.by && <span className="font-normal text-muted-foreground"> · from {entry.by}</span>}
                </p>
                <ul className="mt-1 space-y-0.5">
                  {entry.changes.map((change) => {
                    const param = lookup(catalog, change.path)
                    return (
                      <li key={change.path} className="break-all text-text-secondary">
                        {param ? (
                          <TextLink variant="hover" href={hrefOf(param)} className="text-foreground" data-page-name={undefined}>
                            {param.label}
                          </TextLink>
                        ) : (
                          <code>{change.path}</code>
                        )}
                        : {change.added ? 'set to ' : ''}
                        {change.added ? shownValue(change.after) : change.removed ? `taken out (was ${shownValue(change.before)})` : `${shownValue(change.before)} → ${shownValue(change.after)}`}
                      </li>
                    )
                  })}
                  {entry.changes.length === 0 && <li className="text-muted-foreground">Nothing changed.</li>}
                </ul>
              </li>
            ))}
          </ol>
        )}
      </Panel>
    </ConfigFrame>
  )
}

