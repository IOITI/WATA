import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter, Route, Routes } from 'react-router'

import { played, resetPlayed } from '@/test/fakeWataLogo'

import { useAuth, useSession } from './auth-context'
import { AuthProvider } from './AuthProvider'
import { LoginPage } from './LoginPage'
import { RequireAuth } from './RequireAuth'

const SESSION = {
  authenticated: true,
  version: '0.11.0',
  timezone: 'Europe/Paris',
  actions_enabled: true,
  config_edit_enabled: true,
  restart_required: false,
}

type Handler = (init: RequestInit | undefined) => Response

function json(status: number, body?: unknown, headers: Record<string, string> = {}) {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  })
}

const NO_SECOND_FACTOR: Record<string, Handler> = {
  'GET /api/healthz': () => json(200, { service: 'admin', totp: false }),
}

function stubApi(overrides: Record<string, Handler>) {
  const handlers = { ...NO_SECOND_FACTOR, ...overrides }
  const fetchMock = vi.fn(async (path: string, init?: RequestInit) => {
    const handler = handlers[`${init?.method ?? 'GET'} ${path}`]
    if (!handler) throw new Error(`Unexpected request: ${init?.method ?? 'GET'} ${path}`)
    return handler(init)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function Private() {
  const session = useSession()
  const { logout } = useAuth()
  return (
    <>
      <p>Private page, WATA {session.version}</p>
      <input aria-label="A note" />
      <button type="button" onClick={() => void logout()}>Sign out</button>
    </>
  )
}

function renderApp(initialPath: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialPath]}>
        <AuthProvider>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route
              path="/positions"
              element={
                <RequireAuth>
                  <Private />
                </RequireAuth>
              }
            />
            <Route path="/" element={<p>Dashboard</p>} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return queryClient
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('sign-in', () => {
  it('sends a signed-out visitor to the login page, then back to where they were going', async () => {
    let signedIn = false
    const fetchMock = stubApi({
      'GET /api/session': () => (signedIn ? json(200, SESSION) : json(401, { detail: 'Not authenticated' })),
      'POST /api/session': () => {
        signedIn = true
        return json(204)
      },
    })
    const user = userEvent.setup()
    renderApp('/positions')

    const password = await screen.findByLabelText('Password')
    expect(screen.queryByText(/Private page/)).not.toBeInTheDocument()

    await user.type(password, 'correct horse battery')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByText('Private page, WATA 0.11.0')).toBeInTheDocument()
    const login = fetchMock.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(JSON.parse(login?.[1]?.body as string)).toEqual({ password: 'correct horse battery' })
  })

  it('lets the theme be chosen before signing in', async () => {
    stubApi({
      'GET /api/session': () => json(401, { detail: 'Not authenticated' }),
      'GET /api/healthz': () => json(200, { service: 'admin', totp: false }),
    })
    renderApp('/login')

    expect(await screen.findByRole('button', { name: /^Theme:/ })).toBeInTheDocument()
  })

  it('shows WATA\'s logo above its name, playing it once', async () => {
    resetPlayed()
    stubApi({
      'GET /api/session': () => json(401, { detail: 'Not authenticated' }),
      'GET /api/healthz': () => json(200, { service: 'admin', totp: false }),
    })
    renderApp('/login')

    const heading = await screen.findByRole('heading', { level: 1, name: 'WATA Admin' })
    const logo = document.querySelector('wata-logo') as Element
    // For the eye alone, before the heading that says the name.
    expect(logo).toHaveAttribute('aria-hidden', 'true')
    expect(logo.compareDocumentPosition(heading) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(played).toEqual([{ logo, mode: 'intro' }])
  })

  it('shows why a sign-in was refused and clears the field', async () => {
    stubApi({
      'GET /api/session': () => json(401, { detail: 'Not authenticated' }),
      'POST /api/session': () => json(401, { detail: 'Invalid password' }),
    })
    const user = userEvent.setup()
    renderApp('/login')

    const password = await screen.findByLabelText('Password')
    await user.type(password, 'wrong')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Invalid password')
    expect(password).toHaveValue('')
  })

  it('says how long a locked-out sign-in has to wait', async () => {
    stubApi({
      'GET /api/session': () => json(401, { detail: 'Not authenticated' }),
      'POST /api/session': () => json(429, { detail: 'Too many failed attempts' }, { 'Retry-After': '840' }),
    })
    const user = userEvent.setup()
    renderApp('/login')

    await user.type(await screen.findByLabelText('Password'), 'wrong')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Try again in 14 min')
  })

  it('asks for a one-time code when the second factor is on, and sends it with the password', async () => {
    let signedIn = false
    const fetchMock = stubApi({
      'GET /api/session': () => (signedIn ? json(200, SESSION) : json(401, { detail: 'Not authenticated' })),
      'GET /api/healthz': () => json(200, { service: 'admin', totp: true }),
      'POST /api/session': () => {
        signedIn = true
        return json(204)
      },
    })
    const user = userEvent.setup()
    renderApp('/login')

    const code = await screen.findByRole('group', { name: 'One-time code' })
    const boxes = within(code).getAllByRole('textbox')
    expect(boxes).toHaveLength(6)
    await user.type(screen.getByLabelText('Password'), 'correct horse battery')
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeDisabled()

    // Each digit moves on to the next box; five are not a code yet.
    await user.type(boxes[0], '12345')
    expect(boxes.map((box) => (box as HTMLInputElement).value)).toEqual(['1', '2', '3', '4', '5', ''])
    expect(boxes[5]).toHaveFocus()
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeDisabled()
    expect(fetchMock.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(false)

    // The sixth signs in, the password being there.
    await user.keyboard('6')

    expect(await screen.findByText('Dashboard')).toBeInTheDocument()
    const login = fetchMock.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(JSON.parse(login?.[1]?.body as string)).toEqual({ password: 'correct horse battery', code: '123456' })
  })

  it('takes a code pasted or filled in whole, and empties the boxes when it is refused', async () => {
    const fetchMock = stubApi({
      'GET /api/session': () => json(401, { detail: 'Not authenticated' }),
      'GET /api/healthz': () => json(200, { service: 'admin', totp: true }),
      'POST /api/session': () => json(401, { detail: 'Invalid password or code' }),
    })
    const user = userEvent.setup()
    renderApp('/login')

    const codeBoxes = () => within(screen.getByRole('group', { name: 'One-time code' })).getAllByRole('textbox') as HTMLInputElement[]
    const typed = () => codeBoxes().map((box) => box.value).join('')
    await screen.findByRole('group', { name: 'One-time code' })
    const boxes = codeBoxes()
    // The label leads to the first box.
    expect(screen.getByText('One-time code').closest('label')).toHaveAttribute('for', boxes[0].id)

    // A code typed before the password waits for it.
    await user.click(boxes[0])
    await user.paste('654 321')
    expect(typed()).toBe('654321')
    expect(fetchMock.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(false)

    await user.type(screen.getByLabelText('Password'), 'wrong')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Invalid password or code')
    await waitFor(() => expect(typed()).toBe(''))

    // A password manager or a phone fills the whole code into the first box.
    fireEvent.change(codeBoxes()[0], { target: { value: '111222' } })
    expect(typed()).toBe('111222')
    const sent = fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST')
    expect(sent.map(([, init]) => JSON.parse(init?.body as string))).toEqual([{ password: 'wrong', code: '654321' }])
  })

  it('does not submit an empty password', async () => {
    const fetchMock = stubApi({ 'GET /api/session': () => json(401, { detail: 'Not authenticated' }) })
    renderApp('/login')

    const button = await screen.findByRole('button', { name: 'Sign in' })

    expect(button).toBeDisabled()
    expect(fetchMock.mock.calls.every(([, init]) => (init?.method ?? 'GET') === 'GET')).toBe(true)
  })

  it('takes a visitor who is already signed in away from the login page', async () => {
    stubApi({ 'GET /api/session': () => json(200, SESSION) })
    renderApp('/login')

    expect(await screen.findByText('Dashboard')).toBeInTheDocument()
  })

  it('says so when the server cannot be reached, instead of showing a login form', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        throw new TypeError('Failed to fetch')
      }),
    )
    renderApp('/positions')

    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('The admin server cannot be reached'))
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()
  })

  it('keeps the page and what is typed there while the server cannot be asked again, until it says the session is over', async () => {
    let session: () => Response = () => json(200, SESSION)
    stubApi({ 'GET /api/session': () => session() })
    const queryClient = renderApp('/positions')
    // Its answer, then the page drawn with it: the query's own notice comes a moment after.
    const askedAgain = () =>
      act(async () => {
        await queryClient.refetchQueries({ queryKey: ['session'] })
        await new Promise((drawn) => setTimeout(drawn, 20))
      })
    await userEvent.setup().type(await screen.findByLabelText('A note'), 'half a sentence')

    // A deploy, a restart: the server is gone for a while.
    session = () => {
      throw new TypeError('Failed to fetch')
    }
    await askedAgain()
    expect(queryClient.getQueryState(['session'])?.status).toBe('error')
    expect(screen.queryByText('The admin server cannot be reached')).not.toBeInTheDocument()
    expect(screen.getByLabelText('A note')).toHaveValue('half a sentence')

    session = () => json(401, { detail: 'Not authenticated' })
    await askedAgain()
    expect(await screen.findByLabelText('Password')).toBeInTheDocument()
  })
})

describe('sign-out', () => {
  // ioiti-ui's palettes keep the entries chosen last under the theme's key (ioiti.theme in jsdom, wata.theme built).
  const KEPT = ['ioiti.theme.spotlight.go-to', 'ioiti.theme.spotlight.attach']

  afterEach(() => {
    window.localStorage.clear()
  })

  it('forgets the entries the palettes kept when the operator signs out', async () => {
    let signedIn = true
    stubApi({
      'GET /api/session': () => (signedIn ? json(200, SESSION) : json(401, { detail: 'Not authenticated' })),
      'DELETE /api/session': () => {
        signedIn = false
        return json(204)
      },
    })
    for (const key of KEPT) window.localStorage.setItem(key, '[{"id":"page-backtests","title":"Backtests","category":"Research"}]')
    window.localStorage.setItem('ioiti.theme', 'dark')
    const user = userEvent.setup()
    renderApp('/positions')

    await user.click(await screen.findByRole('button', { name: 'Sign out' }))

    await waitFor(() => expect(KEPT.map((key) => window.localStorage.getItem(key))).toEqual([null, null]))
    // The theme chosen is the browser's, not the operator's: kept.
    expect(window.localStorage.getItem('ioiti.theme')).toBe('dark')
  })

  /** A server that keeps the session of the browser's cookie, and answers or not. */
  function aServer() {
    const server = { there: true, session: true, ended: 0 }
    const answers = (answer: () => Response) => () => {
      if (!server.there) throw new TypeError('Failed to fetch')
      return answer()
    }
    stubApi({
      'GET /api/healthz': answers(() => json(200, { service: 'admin', totp: false })),
      'GET /api/session': answers(() => (server.session ? json(200, SESSION) : json(401, { detail: 'Not authenticated' }))),
      'DELETE /api/session': answers(() => {
        if (!server.session) return json(401, { detail: 'Not authenticated' })
        server.session = false
        server.ended++
        return json(204)
      }),
      'POST /api/session': answers(() => {
        server.session = true
        return json(204)
      }),
    })
    return server
  }
  const lookedAt = (queryClient: QueryClient) => act(() => queryClient.refetchQueries({ queryKey: ['session'] }))

  it('stays signed out while the server does not answer, and has the session ended once it does', async () => {
    const server = aServer()
    const user = userEvent.setup()
    const queryClient = renderApp('/positions')
    const button = await screen.findByRole('button', { name: 'Sign out' })

    server.there = false
    await user.click(button)
    expect(await screen.findByLabelText('Password')).toBeInTheDocument()
    await lookedAt(queryClient)
    expect(screen.getByLabelText('Password')).toBeInTheDocument()

    // It is back, where the cookie would still open the session.
    server.there = true
    await lookedAt(queryClient)
    expect(server).toMatchObject({ session: false, ended: 1 })
    expect(screen.getByLabelText('Password')).toBeInTheDocument()

    // Whoever signs in then stays signed in.
    await user.type(screen.getByLabelText('Password'), 'correct horse battery')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByText(/Private page|Dashboard/)).toBeInTheDocument()
    await lookedAt(queryClient)
    expect(server).toMatchObject({ session: true, ended: 1 })
  })

  it('ends the session that was to be, on a page opened later, and not the one of who signs in first', async () => {
    const server = aServer()
    window.localStorage.setItem('ioiti.theme.signing-out', '1')
    renderApp('/positions')
    expect(await screen.findByLabelText('Password')).toBeInTheDocument()
    expect(server).toMatchObject({ session: false, ended: 1 })
    expect(window.localStorage.getItem('ioiti.theme.signing-out')).toBeNull()

    window.localStorage.setItem('ioiti.theme.signing-out', '1')
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Password'), 'correct horse battery')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByText(/Private page|Dashboard/)).toBeInTheDocument()
    expect(server).toMatchObject({ session: true, ended: 1 })
  })
})
