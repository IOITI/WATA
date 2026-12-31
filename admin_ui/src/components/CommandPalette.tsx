import { useQuery } from '@tanstack/react-query'
import { IconButton, Kbd, SpotlightSearch } from 'ioiti-ui'
import { Search } from 'lucide-react'
import { useMemo, useState } from 'react'

import {
  assetItems,
  configurationItems,
  conversationItems,
  docItems,
  memoryItems,
  pageItems,
  paletteItems,
  ruleItems,
  runItems,
  scriptItems,
} from '@/components/commandItems'
import { useSession } from '@/features/auth/auth-context'
import { useHiddenRuns } from '@/features/backtests/pending-removals-context'
import { DOCS_QUERY } from '@/features/docs/docsQuery'
import { api } from '@/lib/api'
import { REMEMBERED } from '@/lib/remembered'

const PAGES = pageItems()

/** What opens the palette in the top bar: the look of its icon buttons, as the bell's. */
export function GoToButton({ onClick }: { onClick: () => void }) {
  return (
    <IconButton
      label="Go to a page, run, rule, script or asset"
      icon={<Search />}
      hint={<span className="inline-flex items-center gap-2">Go to… <Kbd keys="mod+k" /></span>}
      onClick={onClick}
    />
  )
}

/**
 * ⌘K (Ctrl+K) anywhere, the top bar's button, or "Go to a page…" in a phone's
 * bar: go to a page, a run, a rule, a script, an asset, a position or an order
 * by name or number, or open the list of one kind and search it alone. What the
 * pages list is read only once the palette is open, through the pages' own
 * queries. The entries chosen last are offered first, kept in this browser until
 * the operator signs out. An entry is followed through the application's router
 * (ioiti-ui's RouterRoot).
 */
export function CommandPalette({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { backtests_enabled: backtestsEnabled } = useSession()
  // What is typed at the top: a list opened is searched by the palette alone.
  const [query, setQuery] = useState('')
  // A run whose removal waits for its Undo is not offered.
  const hiddenRuns = useHiddenRuns()

  const runsQuery = useQuery({ queryKey: ['backtests'], queryFn: api.backtests, enabled: open && backtestsEnabled })
  const configurationsQuery = useQuery({
    queryKey: ['backtests', 'configurations'],
    queryFn: api.backtestConfigurations,
    enabled: open && backtestsEnabled,
  })
  const rulesQuery = useQuery({ queryKey: ['ta-rules'], queryFn: api.taRules, enabled: open })
  const scriptsQuery = useQuery({ queryKey: ['ta-scripts'], queryFn: api.taScripts, enabled: open })
  const assetsQuery = useQuery({ queryKey: ['data-assets', 'all'], queryFn: () => api.dataAssets('all'), enabled: open, staleTime: 60_000 })
  // The agent's conversations and memory: refused (403) while it is off, which lists none and is no failure.
  const conversationsQuery = useQuery({ queryKey: ['agent-conversations', 'all'], queryFn: () => api.agentConversations(), enabled: open, retry: false })
  const memoryQuery = useQuery({ queryKey: ['agent-memory'], queryFn: api.agentMemory, enabled: open, retry: false })
  const docsQuery = useQuery({ ...DOCS_QUERY, enabled: open })

  const lists = useMemo(() => ({
    configurations: !backtestsEnabled ? null : configurationsQuery.data ? configurationItems(configurationsQuery.data.items) : undefined,
    runs: !backtestsEnabled ? null : runsQuery.data ? runItems(runsQuery.data.items.filter((run) => !hiddenRuns.has(run.id))) : undefined,
    rules: rulesQuery.data ? ruleItems(rulesQuery.data.rules) : undefined,
    scripts: scriptsQuery.data ? scriptItems(scriptsQuery.data.items) : undefined,
    assets: assetsQuery.data ? assetItems(assetsQuery.data.items) : undefined,
    conversations: conversationsQuery.isError ? null : conversationsQuery.data ? conversationItems(conversationsQuery.data.items) : undefined,
    memory: memoryQuery.isError ? null : memoryQuery.data ? memoryItems(memoryQuery.data.entries) : undefined,
    docs: docsQuery.data ? docItems(docsQuery.data) : undefined,
  }), [backtestsEnabled, configurationsQuery.data, runsQuery.data, hiddenRuns, rulesQuery.data, scriptsQuery.data, assetsQuery.data, conversationsQuery.data,
    conversationsQuery.isError, memoryQuery.data, memoryQuery.isError, docsQuery.data])
  const items = useMemo(() => paletteItems({ query, pages: PAGES, lists }), [query, lists])

  // Said as the palette searches: a name typed before its list is read is not "No results".
  const read = [configurationsQuery, runsQuery, rulesQuery, scriptsQuery, assetsQuery, docsQuery]
  const loading = open && [...read, conversationsQuery, memoryQuery].some((entry) => entry.isFetching && entry.data === undefined)
  const failed = read.filter((entry) => entry.isError)

  return (
    <SpotlightSearch
      open={open}
      onOpenChange={onOpenChange}
      enableGlobalShortcut
      remember={REMEMBERED.goTo}
      items={items}
      onQueryChange={(text, scope) => setQuery(scope ? '' : text)}
      loading={loading}
      error={failed.length > 0 ? 'Some of what the pages list could not be read.' : undefined}
      onRetry={failed.length > 0 ? () => failed.forEach((entry) => void entry.refetch()) : undefined}
      label="Go to"
      placeholder="A page, a run, a rule, a script, an asset, a position's number…"
    />
  )
}
