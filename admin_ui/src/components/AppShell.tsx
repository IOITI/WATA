import { useQuery } from '@tanstack/react-query'
import { ShortcutsDialog, StateSummary, TextLink, useFreshness, UserMenu } from 'ioiti-ui'
import type { Menu } from 'ioiti-ui'
import { RouterAppShell, RouterLink } from 'ioiti-ui/react-router'
import { Keyboard } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'

import { CommandPalette, GoToButton } from '@/components/CommandPalette'
import { menuBadges } from '@/components/menuBadges'
import { MENU_ICONS } from '@/components/menuIcons'
import { ADMIN_MENU, isWidePage } from '@/components/navigation'
import type { MenuSection } from '@/components/navigation'
import { stateItems } from '@/components/stateItems'
import { WataBrand } from '@/components/WataBrand'
import { AGENT_EVERY_MS } from '@/features/agent/useConversation'
import { useAuth, useSession } from '@/features/auth/auth-context'
import { EventLogProvider } from '@/features/live/EventLogProvider'
import { PendingRemovalsProvider } from '@/features/backtests/PendingRemovalsProvider'
import { LivePill } from '@/features/dashboard/LivePill'
import { overviewEvery } from '@/features/dashboard/overviewEvery'
import { DocsButton } from '@/features/docs/DocsButton'
import { EventsBell } from '@/features/live/EventsBell'
import { FollowProvider } from '@/features/live/FollowProvider'
import { ClosePositionDialog } from '@/features/positions/ClosePositionDialog'
import { recordLiveValues } from '@/features/positions/liveSamples'
import { useLiveEvents } from '@/features/live/useLiveEvents'
import { api } from '@/lib/api'
import type { Position, Session } from '@/lib/types'

/** How often the shell asks how the services are: what tells, on every page, whether the server still answers. */
const HEALTH_EVERY = 15_000

/** Where the browser keeps the reader's choice of the folded sidebar (⌘B), beside the theme's `wata.theme`. */
const SIDEBAR_COLLAPSED_KEY = 'wata.sidebar.collapsed'

/**
 * ioiti-ui's shell (the sidebar, the top bar with the trail of where the page is, the page) with what
 * is WATA's in it: the states the operator must not miss, summed up in one control, the live pill, the
 * palette, the documentation of the page shown, the bell, the operator's menu (the look, the keys, signing out), and the
 * sidebar's badges.
 * On a phone, one bar at the foot of the page holds them all, the menu with them.
 */
export function AppShell() {
  return (
    <EventLogProvider>
      <FollowProvider>
        <PendingRemovalsProvider>
          <Shell />
        </PendingRemovalsProvider>
      </FollowProvider>
    </EventLogProvider>
  )
}

/**
 * Who is signed in: the admin has one operator. Under the name, what the configuration keeps them from doing, when
 * it keeps them from something: the usual (actions and settings) says nothing, and leaves the trail its room.
 */
function operatorDetail(session: Session): string | undefined {
  if (!session.actions_enabled) return 'Read only'
  return session.config_edit_enabled ? undefined : 'Settings locked'
}

function Shell() {
  const session = useSession()
  const { logout } = useAuth()
  const healthQuery = useQuery({ queryKey: ['health'], queryFn: api.health, refetchInterval: HEALTH_EVERY })
  const answers = useFreshness({ query: healthQuery, every: HEALTH_EVERY })
  const silentSince = answers?.stale ? answers.at : undefined // null: it never answered
  const silentWhy = healthQuery.error?.message
  // Shared with the dashboard, which refreshes it more often; a pause or a
  // resume is also announced by a live event, which refreshes it at once.
  const overviewQuery = useQuery({
    queryKey: ['overview'],
    queryFn: api.overview,
    refetchInterval: (query) => overviewEvery(query.state.data),
  })
  // The AI agent's state, for its entry's badge (a question waiting, its pause, what it does); its live events read
  // it again at once (liveEvents.ts).
  const agentQuery = useQuery({ queryKey: ['agent'], queryFn: api.agent, staleTime: 10_000, refetchInterval: AGENT_EVERY_MS })
  // Every page's reading of the live values, kept for the lines of the open positions.
  useEffect(() => {
    if (overviewQuery.data) recordLiveValues(overviewQuery.data.open_positions ?? [])
  }, [overviewQuery.data])
  const live = useLiveEvents()
  const [shortcutsOpen, setShortcutsOpen] = useState(false)
  const [goingTo, setGoingTo] = useState(false)
  // The close asked from the live pill. Held here, above both bars: a phone turned while it is confirmed, or on its way,
  // draws the other bar, and the question stays with what the server answers. Gone with its position, once it is sold.
  const [closing, setClosing] = useState<{ position: Position; asked: boolean } | null>(null)
  const stillOpen = overviewQuery.data?.open_positions?.find((each) => each.position_id === closing?.position.position_id)
  const livePill = <LivePill silent={silentSince !== undefined} onClose={(position) => setClosing({ position, asked: true })} />

  // The menu itself is in navigation.ts, which the trail of the top bar reads too; its icons in menuIcons.tsx, its
  // badges in menuBadges.ts. Each entry a link: it can be opened in another tab as well as followed.
  const badges = useMemo(
    () => menuBadges({ health: healthQuery.data, overview: overviewQuery.data, session, agent: agentQuery.data }),
    [healthQuery.data, overviewQuery.data, session, agentQuery.data],
  )
  const menu: Menu<MenuSection> = useMemo(
    () => ({ ...ADMIN_MENU, entries: ADMIN_MENU.entries.map((entry) => ({ ...entry, icon: MENU_ICONS[entry.id], ...badges[entry.id] })) }),
    [badges],
  )
  const states = useMemo(
    () => stateItems({ health: healthQuery.data, session, live, silent: silentSince === undefined ? undefined : { since: silentSince, why: silentWhy } }),
    [healthQuery.data, session, live, silentSince, silentWhy],
  )
  const operator = (
    <UserMenu
      name="Operator"
      detail={operatorDetail(session)}
      items={[{ label: 'Keyboard shortcuts', icon: <Keyboard />, shortcut: '?', onSelect: () => setShortcutsOpen(true) }]}
      // The theme, the accent and the material: each browser's own (wata.theme…), nothing of them in config.json.
      appearance
      onSignOut={() => void logout()}
    />
  )

  return (
    <>
      <RouterAppShell
        menu={menu}
        sidebarHeader={<WataBrand version={session.version} />}
        linkComponent={RouterLink}
        isWide={isWidePage}
        collapsedStorageKey={SIDEBAR_COLLAPSED_KEY}
        // Drawn below, so that the operator's menu opens it as ? does.
        shortcutsDialog={false}
        topBarChips={
          <StateSummary
            label="Status"
            items={states}
            footer={<TextLink href="/system" variant="quiet">Every service, on the System page</TextLink>}
          />
        }
        topBarEnd={
          <>
            {livePill}
            <GoToButton onClick={() => setGoingTo(true)} />
            <DocsButton />
            <EventsBell />
            {operator}
          </>
        }
        // On a phone, one bar under the thumb in place of the top bar and of the drawer: the states, the live result and
        // the bell beside the page's name, each opening in it; pressed or drawn up, the menu, the operator's at its head.
        phoneBar={{
          end: (
            <>
              {livePill}
              <EventsBell />
            </>
          ),
          menuEnd: (
            <>
              <DocsButton />
              {operator}
            </>
          ),
          onSearch: () => setGoingTo(true),
        }}
      />
      {closing && (
        <ClosePositionDialog
          key={closing.position.position_id}
          position={stillOpen ?? closing.position}
          open={closing.asked && !!stillOpen}
          onClose={() => setClosing((now) => (now === closing ? { ...closing, asked: false } : now))}
        />
      )}
      <CommandPalette open={goingTo} onOpenChange={setGoingTo} />
      <ShortcutsDialog open={shortcutsOpen} onOpenChange={setShortcutsOpen} />
    </>
  )
}
