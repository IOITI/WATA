import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ThemeProvider, ToastProvider } from 'ioiti-ui'
import { createMemoryRouter, Link, RouterProvider } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthContext } from '@/features/auth/auth-context'
import type { ConfigDocument, ConfigPreview, JsonObject, Session } from '@/lib/types'
import { CATALOG, configFile, FRESH, NEWS, START, STOPLOSS } from '@/test/configCatalog'
import { WithTrail } from '@/test/WithTrail'

import { anchorOf, lookup, withRuleOf } from './catalog'
import { setAt } from './configModel'
import { ConfigPage } from './ConfigPage'
import { ConfigGroupPage, ConfigOverview, ConfigVersionsView } from './ConfigViews'

const SESSION: Session = {
  authenticated: true,
  version: '0.41.0',
  timezone: 'Europe/Paris',
  actions_enabled: true,
  config_edit_enabled: true,
  backtests_enabled: true,
  totp_enabled: false,
  restart_required: false,
}

let doc: ConfigDocument
let sent: { method: string; path: string; body: unknown }[] = []

const PREVIEW: ConfigPreview = {
  valid: true,
  changes: [{ path: START, before: 8, after: 9, added: false, removed: false }],
  impact: { services: ['trader', 'scheduler'], consumers: ['dashboard'], risk: 'trading', unknown: [] },
  warnings: [{ path: START, message: 'The close of the day comes after trading ends.' }],
}

function serve() {
  sent = []
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init: RequestInit = {}) => {
      const method = init.method ?? 'GET'
      const body = typeof init.body === 'string' ? JSON.parse(init.body) : undefined
      sent.push({ method, path, body })
      if (path === '/api/config/catalog') return json(CATALOG)
      if (path === '/api/config' && method === 'GET') return json(doc)
      if (path === '/api/config/history') return json({ items: [] })
      if (path === '/api/config/backups') return json({ items: [] })
      if (path === '/api/config/validate') return json(PREVIEW)
      if (path === '/api/config' && method === 'PUT') {
        doc = { ...doc, config: body.config as JsonObject, revision: 'r2' }
        return json({ revision: 'r2', backup: 'config.json.bak-20261024-120000', restart_required: true,
          changes: PREVIEW.changes, impact: PREVIEW.impact })
      }
      return json({ detail: `Not served: ${method} ${path}` }, 404)
    }),
  )
}

function renderPage(at: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createMemoryRouter(
    [
      {
        path: '/config',
        element: (
          <WithTrail>
            <ConfigPage />
          </WithTrail>
        ),
        children: [
          { index: true, element: <ConfigOverview /> },
          { path: 'versions', element: <ConfigVersionsView /> },
          { path: ':group', element: <ConfigGroupPage /> },
        ],
      },
      { path: '/elsewhere', element: <p>Elsewhere</p> },
      { path: '/login', element: <p>Sign in</p> },
      { path: '/leave', element: <Link to="/elsewhere">Away</Link> },
    ],
    { initialEntries: [at] },
  )
  render(
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <ToastProvider>
          <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
            <RouterProvider router={router} />
          </AuthContext.Provider>
        </ToastProvider>
      </ThemeProvider>
    </QueryClientProvider>,
  )
  return router
}

beforeEach(() => {
  doc = {
    config: configFile(),
    revision: 'r1',
    editable_paths: ['trade.rules', 'trade.config', 'reporting', 'logging.level'],
    protected_paths: [],
    unknown: [{ path: 'trade.config.position_management.performance_thresholds.trailing_stopp', nearest: FRESH }],
    editable: true,
    restart_required: false,
    modified_at: '2026-10-24T08:00:00Z',
  }
  serve()
})

afterEach(() => {
  vi.unstubAllGlobals()
  // What the look's test left on the page and in the browser.
  for (const name of ['data-accent', 'data-material', 'data-theme-storage-key']) document.documentElement.removeAttribute(name)
  window.localStorage.clear()
})

describe('the overview of the configuration', () => {
  it('leads to each group with what it holds, and says the keys nothing reads', async () => {
    renderPage('/config')

    const hours = await screen.findByRole('link', { name: /Market hours and calendar/ })
    expect(hours).toHaveAttribute('href', '/config/hours')
    expect(hours).toHaveTextContent('6 settings')
    const infrastructure = screen.getByRole('link', { name: /Infrastructure/ })
    expect(infrastructure).toHaveTextContent('1 set on the server')
    expect(infrastructure).toHaveTextContent('1 read by nothing')
    expect(screen.getByText('Unknown keys')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: "Judge a new position on Saxo's next quote" })).toHaveAttribute(
      'href',
      `/config/exits#${anchorOf(FRESH)}`,
    )
  })

  it('lists the groups under the sections of the menu', async () => {
    renderPage('/config')

    const trading = (await screen.findByRole('heading', { name: 'Trading' })).closest('section') as HTMLElement
    expect(within(trading).getByRole('link', { name: /Market hours and calendar/ })).toBeInTheDocument()
    expect(within(trading).getByRole('link', { name: /^Exits/ })).toBeInTheDocument()
    const operations = screen.getByRole('heading', { name: 'Operations' }).closest('section') as HTMLElement
    expect(within(operations).getByRole('link', { name: /Infrastructure/ })).toBeInTheDocument()
    // A section without a group of its own is not shown.
    expect(screen.queryByRole('heading', { name: 'Data' })).not.toBeInTheDocument()
  })

  it('opens the previous versions from their tab, and comes back', async () => {
    const user = userEvent.setup()
    const router = renderPage('/config')

    await user.click(await screen.findByRole('link', { name: 'Previous versions' }))

    expect(router.state.location.pathname).toBe('/config/versions')
    expect(await screen.findByText('History of changes')).toBeInTheDocument()
    await user.click(screen.getByRole('link', { name: 'Settings' }))
    expect(router.state.location.pathname).toBe('/config')
  })

  it('finds a parameter by what it does, and leads to its row', async () => {
    const user = userEvent.setup()
    const router = renderPage('/config')

    await user.type(await screen.findByRole('searchbox', { name: 'Search the settings' }), 'entries hour')

    const found = await screen.findByRole('link', { name: /Trading starts at/ })
    expect(found).toHaveAttribute('href', `/config/hours#${anchorOf(START)}`)
    // What it is now, and the words searched in the address: Back from the setting comes to the same results.
    expect(found).toHaveTextContent('8 h')
    await waitFor(() => expect(router.state.location.search).toBe('?q=entries+hour'))
  })

  it('lists the settings that are not the default, with what they are and would be', async () => {
    const user = userEvent.setup()
    doc.config = withRuleOf(setAt(doc.config, ['trade', 'config', 'position_management', 'wait_for_fresh_quote'], false) as JsonObject, lookup(CATALOG, NEWS)!)
    const router = renderPage('/config')

    await user.click(await screen.findByRole('switch', { name: 'Not the default (2)' }))
    const list = await screen.findByRole('list', { name: 'Settings found' })
    expect(within(list).getAllByRole('link').map((link) => link.textContent)).toEqual([
      expect.stringMatching(/^No entry around US releasesMarket hours and calendarOnDefault: Off/),
      expect.stringMatching(/^Judge a new position on Saxo's next quoteExitsOffDefault: On/),
    ])
    expect(router.state.location.search).toBe('?show=changed')

    // The words searched look among them.
    await user.type(screen.getByRole('searchbox', { name: 'Search the settings' }), 'quote')
    await waitFor(() => expect(within(screen.getByRole('list', { name: 'Settings found' })).getAllByRole('link')).toHaveLength(1))
    await user.type(screen.getByRole('searchbox', { name: 'Search the settings' }), ' starts')
    expect(await screen.findByText('No setting changed from its default says that.')).toBeInTheDocument()
  })

  it('gives no value to a setting that each rule has its own of', async () => {
    renderPage('/config?q=name+of+a+rule')
    const found = within(await screen.findByRole('list', { name: 'Settings found' })).getByRole('link')
    expect(found).toHaveTextContent(/^Name of a ruleMarket hours and calendarOne for each rule/)
    expect(found).not.toHaveTextContent('Not set')
  })

  it('opens on what its address searches', async () => {
    renderPage('/config?q=stop')
    expect(await screen.findByRole('searchbox', { name: 'Search the settings' })).toHaveValue('stop')
    expect(within(await screen.findByRole('list', { name: 'Settings found' })).getAllByRole('link')[0]).toHaveTextContent(/^Stop-loss/)
  })

  it('says where the look of the interface is chosen, which is no part of the file', async () => {
    renderPage('/config')
    const elsewhere = (await screen.findByRole('heading', { name: 'Settings kept elsewhere' })).closest('section') as HTMLElement
    expect(elsewhere).toHaveTextContent('Theme, accent and material (The Operator menu, top right)')
  })
})

describe('a group of parameters', () => {
  it('shows each parameter with who reads it and what it changes', async () => {
    const user = userEvent.setup()
    renderPage('/config/hours')

    const row = await waitFor(() => {
      const element = document.getElementById(anchorOf(START))
      if (!element) throw new Error('not yet')
      return element
    })
    expect(within(row).getByRole('textbox', { name: /Trading starts at/ })).toHaveValue('8')
    expect(row).toHaveTextContent('Read by Trader, Scheduler')
    await user.click(within(row).getByRole('button', { name: 'What it changes' }))
    expect(row).toHaveTextContent('The trader takes entries from this hour.')
    expect(within(row).getByRole('link', { name: 'Trading ends at' })).toHaveAttribute('href', expect.stringContaining('/config/hours#'))
  })

  it('says what to watch of a parameter before it is opened, the rest once it is, and nothing twice', async () => {
    const user = userEvent.setup()
    renderPage('/config/exits')

    const row = (await screen.findByText('The sale fills at the live price, often further.')).closest(`#${CSS.escape(anchorOf(STOPLOSS))}`) as HTMLElement
    expect(row).toHaveTextContent('2 more warnings under “What it changes”')
    expect(within(row).queryByText('Always below zero.')).not.toBeInTheDocument()

    await user.click(within(row).getByRole('button', { name: 'What it changes' }))
    expect(within(row).getByText('Always below zero.')).toBeInTheDocument()
    expect(within(row).getByText('Judged on Saxo’s quote.')).toBeInTheDocument()
    expect(within(row).getAllByText('The sale fills at the live price, often further.')).toHaveLength(1)
  })

  it('says what to watch of an optional rule, on or off', async () => {
    renderPage('/config/hours')
    const news = (await screen.findByText('No entry around US releases')).closest('section') as HTMLElement
    expect(news).toHaveTextContent('Past the calendar’s last day nothing is known.')
  })

  it('puts the parameters that go together under one heading, and leads to each from the top', async () => {
    renderPage('/config/hours')

    // Each block under its heading, what it says beside its parameters.
    const news = (await screen.findByRole('heading', { level: 2, name: 'US releases' })).closest('section') as HTMLElement
    expect(news).toHaveAttribute('id', 'b-news')
    expect(news).toHaveTextContent('No entry around them.')
    // A rule is a part of its block, under its own heading, its switch beside it.
    const rule = within(news).getByRole('heading', { level: 3, name: 'No entry around US releases' }).closest('section') as HTMLElement
    expect(within(rule).getByRole('switch')).toBeInTheDocument()
    const day = screen.getByRole('heading', { name: 'The trading day' }).closest('section') as HTMLElement
    expect(day.contains(document.getElementById(anchorOf(START)))).toBe(true)
    const inGroup = screen.getByRole('navigation', { name: 'In this group' })
    expect(within(inGroup).getByRole('link', { name: 'US releases' })).toHaveAttribute('href', '/config/hours#b-news')
    // The groups beside it, by section.
    const groups = screen.getByRole('navigation', { name: 'Groups of settings' })
    expect(groups).toHaveTextContent('Trading')
    expect(groups).toHaveTextContent('Operations')
    expect(within(groups).getByRole('link', { name: /Market hours and calendar/ })).toHaveAttribute('aria-current', 'page')
  })

  it('ends a group with the keys nothing reads, under their own heading', async () => {
    renderPage('/config/infrastructure')

    const unused = (await screen.findByRole('heading', { name: 'Read by nothing' })).closest('section') as HTMLElement
    expect(unused).toHaveTextContent('DuckDB file')
    expect(screen.getByRole('heading', { name: 'PostgreSQL' })).toBeInTheDocument()
  })

  it('switches an optional rule on with its settings, and keeps the change through another group', async () => {
    const user = userEvent.setup()
    renderPage('/config/hours')

    const news = (await screen.findByText('No entry around US releases')).closest('section') as HTMLElement
    expect(news).toHaveTextContent('Off: none of its settings applies.')
    await user.click(within(news).getByRole('switch'))
    // The fields are drawn again for the rule added.
    expect(await screen.findByRole('textbox', { name: /From before a release/ })).toHaveValue('5')

    await user.click(screen.getByRole('link', { name: /^Exits/ }))
    const bar = await screen.findByRole('region', { name: 'Unsaved changes' })
    expect(await within(bar).findByText('2 unsaved changes')).toBeInTheDocument()
  })

  it('refuses a value out of its bounds before anything is sent', async () => {
    const user = userEvent.setup()
    renderPage('/config/hours')

    const field = await screen.findByRole('textbox', { name: /Trading starts at/ })
    await user.clear(field)
    await user.type(field, '25')

    expect(screen.getByText(/At most 23\./)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Review and save' })).toBeDisabled()
  })

  it('says a group that does not exist', async () => {
    renderPage('/config/nowhere')

    expect(await screen.findByRole('heading', { name: 'No such group of settings' })).toBeInTheDocument()
  })
})

describe('saving', () => {
  it('reviews what the server finds the change reaches, then saves and says where it applies', async () => {
    const user = userEvent.setup()
    renderPage('/config/hours')

    const field = await screen.findByRole('textbox', { name: /Trading starts at/ })
    await user.clear(field)
    await user.type(field, '9')
    await user.click(screen.getByRole('button', { name: 'Review and save' }))

    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByText('The close of the day comes after trading ends.')).toBeInTheDocument()
    expect(dialog).toHaveTextContent('Applies at the next start of: Trader, Scheduler.')
    const listed = within(dialog).getByRole('group', { name: 'What the save changes' })
    expect(within(listed).getByRole('heading', { name: 'Market hours and calendar' })).toBeInTheDocument()
    expect(within(listed).getByRole('listitem')).toHaveTextContent(/^Trading starts at.*from 8\s*to 9$/)
    const validated = sent.find((request) => request.path === '/api/config/validate')
    expect(validated?.body).toMatchObject({ config: { trade: { rules: [{}, { rule_config: { trading_start_hour: 9 } }] } } })

    // The slide, with the keyboard.
    const slider = within(dialog).getByRole('slider')
    slider.focus()
    await user.keyboard('{Enter}')

    expect(await screen.findByText('Saved: 1 change')).toBeInTheDocument()
    expect(screen.getByText('docker restart trader1 scheduler1')).toBeInTheDocument()
    expect(sent.some((request) => request.method === 'PUT' && request.path === '/api/config')).toBe(true)
  })

  it('lets the operator go from group to group with changes unsaved, and asks before leaving the page', async () => {
    const user = userEvent.setup()
    const router = renderPage('/config/hours')

    const field = await screen.findByRole('textbox', { name: /Trading starts at/ })
    await user.clear(field)
    await user.type(field, '9')
    await router.navigate('/config/exits')
    expect(router.state.location.pathname).toBe('/config/exits')

    await router.navigate('/elsewhere')
    const dialog = await screen.findByRole('dialog', { name: 'Leave without saving?' })
    expect(dialog).toHaveTextContent('1 unsaved change to the configuration will be lost. Nothing of it has been saved.')
    expect(router.state.location.pathname).toBe('/config/exits')

    await user.click(within(dialog).getByRole('button', { name: 'Leave and discard' }))
    expect(await screen.findByText('Elsewhere')).toBeInTheDocument()
  })

  it('does not hold back a session that ended, which sends the page to the sign-in', async () => {
    const user = userEvent.setup()
    const router = renderPage('/config/hours')

    const field = await screen.findByRole('textbox', { name: /Trading starts at/ })
    await user.clear(field)
    await user.type(field, '9')
    await router.navigate('/login')

    expect(await screen.findByText('Sign in')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('gives up the changes when asked, and the bar goes', async () => {
    const user = userEvent.setup()
    renderPage('/config/hours')

    const field = await screen.findByRole('textbox', { name: /Trading starts at/ })
    await user.clear(field)
    await user.type(field, '9')
    const bar = await screen.findByRole('region', { name: 'Unsaved changes' })
    await user.click(within(bar).getByRole('button', { name: 'Discard' }))

    await waitFor(() => expect(screen.queryByRole('region', { name: 'Unsaved changes' })).not.toBeInTheDocument())
    expect(await screen.findByRole('textbox', { name: /Trading starts at/ })).toHaveValue('8')
  })
})
