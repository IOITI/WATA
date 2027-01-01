import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ThemeProvider } from 'ioiti-ui'
import type { ReactNode } from 'react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthContext } from '@/features/auth/auth-context'
import { RequireAuth } from '@/features/auth/RequireAuth'
import type { ClusterView, Session } from '@/lib/types'
import { answering, clusterView, KEY, silent, waitingView } from '@/test/cluster'
import { WithTrail } from '@/test/WithTrail'

import { ClusterPage } from './ClusterPage'

const SESSION = { authenticated: true, version: '1.3.0', timezone: 'Europe/Paris', actions_enabled: true } as Session

let view: ClusterView
let asked: { path: string; body: unknown }[]

beforeEach(() => {
  view = clusterView()
  asked = []
  const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init: RequestInit = {}) => {
      if (path === '/api/system/cluster') return json(view)
      if (path.startsWith('/api/system/cluster/')) {
        asked.push({ path: path.slice('/api/system/cluster/'.length), body: init.body ? JSON.parse(String(init.body)) : null })
        return path.endsWith('/invite') ? json({ code: 'wata-code' }) : json({ done: true })
      }
      return json({ detail: `Not served: ${path}` }, 404)
    }),
  )
})
afterEach(() => vi.unstubAllGlobals())

let client: QueryClient

function show(session: Session = SESSION, element: ReactNode = <ClusterPage />) {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createMemoryRouter([{ path: '*', element: <WithTrail>{element}</WithTrail> }], { initialEntries: ['/system/cluster'] })
  render(
    <ThemeProvider storageKey="wata.theme">
      <QueryClientProvider client={client}>
        <AuthContext.Provider value={{ session, login: vi.fn(), logout: vi.fn(), error: null }}>
          <RouterProvider router={router} />
        </AuthContext.Provider>
      </QueryClientProvider>
    </ThemeProvider>,
  )
  return userEvent.setup()
}

const slide = async (user: ReturnType<typeof userEvent.setup>) => {
  within(await screen.findByRole('dialog')).getByRole('slider').focus()
  await user.keyboard('{Enter}')
}

describe('the Cluster page', () => {
  it('says who leads, whether the other would take over, and what happened', async () => {
    show()
    expect(await screen.findByRole('heading', { name: 'srv1 leads. srv2 is ready to take over.' })).toBeInTheDocument()
    expect(screen.getByText('Its copy holds every confirmed write.')).toBeInTheDocument()
    expect(screen.getByText('The cluster was set up on srv1')).toBeInTheDocument()
    expect(screen.getByRole('switch', { name: /Automatic takeover/ })).toBeChecked()
  })

  it('moves the lead, over what holds it back only once it is ticked', async () => {
    view = clusterView({}, { holds: 'a position is open, and nothing would watch it while the lead moves' })
    const user = show()
    await user.click(await screen.findByRole('button', { name: 'Have srv2 lead' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('A position is open, and nothing would watch it while the lead moves.')
    await slide(user)
    expect(asked).toEqual([])
    await user.click(within(dialog).getByRole('checkbox', { name: 'Move the lead anyway' }))
    await slide(user)
    await waitFor(() => expect(asked).toEqual([{ path: 'lead', body: { to: 'srv2', force: true } }]))
  })

  it('opens a server on its containers, and removes it', async () => {
    const user = show()
    await user.click(await screen.findByRole('button', { name: /srv2/, pressed: false }))
    expect(await screen.findByRole('heading', { name: 'srv2' })).toBeInTheDocument()
    expect(screen.getByRole('cell', { name: 'trader1' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Remove it' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('change Saxo')
    await slide(user)
    await waitFor(() => expect(asked).toEqual([{ path: 'remove', body: { name: 'srv2' } }]))
  })

  it('gives a code, and the command that takes it', async () => {
    const user = show()
    await user.click(await screen.findByRole('button', { name: 'Add a server' }))
    await user.click(await screen.findByRole('button', { name: 'Get a code' }))
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('watacluster join wata-code --name srv2'))
    // The cluster votes in a bucket: a server that only votes would be refused.
    expect(screen.queryByRole('radio', { name: 'Only votes' })).toBeNull()
  })

  it('keeps the code while the agent does not answer one look', async () => {
    const user = show()
    await user.click(await screen.findByRole('button', { name: 'Add a server' }))
    await user.click(await screen.findByRole('button', { name: 'Get a code' }))
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('wata-code'))
    view = clusterView({}, { available: false, error: 'It does not answer.', state: null, judged: null })
    await act(() => client.refetchQueries({ queryKey: ['cluster'] }))
    expect(await screen.findByText('The agent of this server does not answer')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toHaveTextContent('wata-code')
  })

  it('takes in a server that only votes, where the servers do', async () => {
    view = clusterView({ vote: { by: 'servers', milliseconds: 11, voters: 1 } })
    const user = show()
    await user.click(await screen.findByRole('button', { name: 'Add a server' }))
    await user.click(await screen.findByRole('button', { name: 'Get a code' }))
    await user.click(await screen.findByRole('radio', { name: 'Only votes' }))
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('--vote-only'))
  })

  it('lets a server in once its key was compared', async () => {
    view = clusterView({ coming: { name: 'srv3', address: '192.0.2.3:7443', key: KEY, seen_from: '192.0.2.3', at: '2026-12-26T12:00:00Z' } })
    const user = show()
    await user.click(await screen.findByRole('button', { name: 'Let it in' }))
    await slide(user)
    expect(asked).toEqual([])
    await user.click(screen.getByRole('checkbox', { name: 'The new server shows the same key' }))
    await slide(user)
    await waitFor(() => expect(asked).toEqual([{ path: 'let-in', body: { name: 'srv3', key: KEY } }]))
  })

  it('lets in the server whose key was compared, and no other that comes meanwhile', async () => {
    const coming = { name: 'srv3', address: '192.0.2.3:7443', key: KEY, seen_from: '192.0.2.3', at: '2026-12-26T12:00:00Z' }
    view = clusterView({ coming })
    const user = show()
    await user.click(await screen.findByRole('button', { name: 'Let it in' }))
    await user.click(await screen.findByRole('checkbox', { name: 'The new server shows the same key' }))
    view = clusterView({ coming: { ...coming, name: 'srv4', key: 'cd34'.repeat(16) } })
    window.dispatchEvent(new Event('visibilitychange')) // the page looks again
    const dialog = screen.getByRole('dialog', { name: 'Let srv3 in' })
    expect(await within(dialog).findByText(/srv3 does not ask to come in any more/)).toBeInTheDocument()
    await slide(user)
    expect(asked).toEqual([])
    view = clusterView({ coming: null })
    window.dispatchEvent(new Event('visibilitychange'))
    await waitFor(() => expect(screen.queryByText('srv4 asks to come in')).toBeNull())
    expect(screen.getByRole('dialog', { name: 'Let srv3 in' })).toBeInTheDocument()
  })

  it('sets a cluster up from a server that is alone', async () => {
    view = clusterView({ alone: true, members: [] }, { judged: null })
    const user = show()
    await user.click(await screen.findByRole('button', { name: 'Set up the cluster' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getAllByText('Needed.')).toHaveLength(3)
    await user.type(screen.getByLabelText("This server's name"), 'srv1')
    await user.type(screen.getByLabelText('Its address'), '192.0.2.1')
    await user.click(screen.getByRole('radio', { name: 'Three servers' }))
    await user.click(screen.getByRole('button', { name: 'Set up the cluster' }))
    await slide(user)
    await waitFor(() => expect(asked).toHaveLength(1))
    expect(asked[0]).toMatchObject({ path: 'create', body: { name: 'srv1', address: '192.0.2.1', vote_by: 'servers' } })
  })

  it('shows a set-up that was cut short, and goes on with it', async () => {
    view = clusterView({ beginning: { lines: ['The containers are made again.'], done: false, error: 'A position is open.', at: '' } })
    const user = show()
    expect(await screen.findByText('Setting up the cluster was cut short')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Go on' }))
    await waitFor(() => expect(asked).toEqual([{ path: 'start', body: { force: false } }]))
    // Over a position that is open: asked first, as whatever touches what trades.
    await user.click(screen.getByRole('button', { name: 'Go on anyway' }))
    expect(await screen.findByRole('dialog', { name: 'Go on with the set-up anyway' })).toHaveTextContent('nothing watches a position that is open')
    expect(asked).toHaveLength(1)
    await slide(user)
    await waitFor(() => expect(asked[1]).toEqual({ path: 'start', body: { force: true } }))
  })

  it('asks for nothing while the operator may do nothing, and says when no agent answers', async () => {
    view = clusterView({}, { actions_enabled: false })
    show()
    expect(await screen.findByRole('button', { name: 'Have srv2 lead' })).toBeDisabled()
    expect(screen.getByRole('switch', { name: /Automatic takeover/ })).toBeDisabled()
  })

  it('says when no agent answers', async () => {
    view = { available: false, error: 'No socket.', actions_enabled: true, state: null, judged: null, holds: null }
    show()
    expect(await screen.findByText('The agent of this server does not answer')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Add a server' })).toBeNull()
  })
})

describe('a server that waits, while none that leads is reached', () => {
  const waiting = { ...SESSION, standby: true } as Session

  it('shows the cluster alone, and leads by force once the other is said to be off', async () => {
    view = waitingView(silent(60), { ready: '', refusal: "This server's copy may lack confirmed rows." })
    const user = show(waiting, <RequireAuth>the pages</RequireAuth>)
    expect(await screen.findByRole('heading', { name: 'No server that leads can be reached' })).toBeInTheDocument()
    expect(screen.queryByText('the pages')).toBeNull()
    expect(await screen.findByText(/srv2 has not taken over: This server's copy may lack confirmed rows\./)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Have srv2 lead by force' }))
    // With a bucket, the one that led waits and copies again by itself.
    expect(await screen.findByRole('dialog')).toHaveTextContent('What it wrote after its copy stopped is lost.')
    await slide(user)
    expect(asked).toEqual([])
    await user.click(screen.getByRole('checkbox', { name: 'srv1 is off, and stays off' }))
    await slide(user)
    await waitFor(() => expect(asked).toEqual([{ path: 'lead', body: { to: 'srv2', force: true, off: 'srv1' } }]))
  })

  it('has the server that leads by then said to be off, and not the one before', async () => {
    view = waitingView(silent(60), { ready: '' })
    const user = show(waiting, <RequireAuth>the pages</RequireAuth>)
    await user.click(await screen.findByRole('button', { name: 'Have srv2 lead by force' }))
    await user.click(screen.getByRole('checkbox', { name: 'srv1 is off, and stays off' }))
    view = waitingView(silent(60), { ready: '', leader: 'srv3', reached: { srv1: silent(60), srv3: silent(60) } })
    await act(() => client.refetchQueries({ queryKey: ['cluster'] }))
    expect(await screen.findByRole('checkbox', { name: 'srv3 is off, and stays off' })).not.toBeChecked()
    await slide(user)
    expect(asked).toEqual([])
    await user.click(screen.getByRole('checkbox', { name: 'srv3 is off, and stays off' }))
    await slide(user)
    await waitFor(() => expect(asked).toEqual([{ path: 'lead', body: { to: 'srv2', force: true, off: 'srv3' } }]))
  })

  it('says when it is in no cluster, and not that its agent is silent', async () => {
    view = clusterView({ alone: true, members: [] }, { judged: null })
    show(waiting, <RequireAuth>the pages</RequireAuth>)
    expect(await screen.findByText('This server is in no cluster any more')).toBeInTheDocument()
    expect(screen.queryByText('The agent of this server does not answer')).toBeNull()
  })

  it('offers no lead by force over a leader that answers, whose pages alone are away', async () => {
    view = waitingView(answering(true))
    show(waiting, <RequireAuth>the pages</RequireAuth>)
    expect(await screen.findByRole('heading', { name: 'The pages of srv1 do not answer' })).toBeInTheDocument()
    expect(screen.getByText('This is srv2, which waits. srv1 leads, and answers.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /by force/ })).toBeNull()
  })

  it('goes on alone where the servers vote and the others are gone, on the one that led too', async () => {
    const error = 'The servers that vote do not answer.'
    view = clusterView({ leads: false, ready: '', vote: { by: 'servers', milliseconds: 0, error }, reached: { srv2: silent(60) } })
    const user = show(waiting, <RequireAuth>the pages</RequireAuth>)
    expect(await screen.findByRole('heading', { name: 'Nothing trades now' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Have srv1 lead by force' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('If another server still runs, two servers will trade the same account.')
    expect(screen.getByRole('dialog')).toHaveTextContent('They have to join again before they come back.')
    await user.click(screen.getByRole('checkbox', { name: 'The other servers are off, and stay off' }))
    await slide(user)
    await waitFor(() => expect(asked).toEqual([{ path: 'lead', body: { to: 'srv1', force: true, off: '' } }]))
  })
})
