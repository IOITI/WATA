import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { RefObject } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { AgentConversation, AgentRequest, AgentStatus } from '@/lib/types'

import { LatestButton } from './LatestButton'
import { followedAs, newestQuestion, useConversationFollow } from './useConversationFollow'

// jsdom lays nothing out: a view of 500 px over what is written, as tall as the test says, whose growth is told by hand.
let height = 0
let told: (() => void)[] = []
const scrollIntoView = vi.fn()

beforeEach(() => {
  height = 2000
  told = []
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: () => void) {
      told.push(callback)
    }
    observe() {}
    unobserve() {}
    disconnect() {}
  })
  vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockImplementation(() => height)
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(500)
  Element.prototype.scrollIntoView = scrollIntoView
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  scrollIntoView.mockReset()
  Reflect.deleteProperty(Element.prototype, 'scrollIntoView')
})

const conversation = (status: AgentStatus, by: string[], id = 'c1') => ({
  id, status, requests: by.map((who, index) => ({ index, by: who }) as AgentRequest),
}) as AgentConversation

function Followed({ shown, page }: { shown?: AgentConversation; page?: RefObject<HTMLElement | null> }) {
  const { ref, away, toEnd } = useConversationFollow(shown, page)
  return (
    <div data-testid="view" style={{ overflowY: 'auto' }}>
      {shown && (
        <div ref={ref}>
          {shown.requests.map((request) => <article key={request.index} aria-label={`Request ${request.index + 1}`} />)}
        </div>
      )}
      <LatestButton away={away} onClick={toEnd} />
      <button type="button" onClick={toEnd}>Sent</button>
    </div>
  )
}

const view = () => screen.getByTestId('view')
const grow = (to: number) => {
  height = to
  act(() => told.forEach((callback) => callback()))
}
const scrollTo = (top: number) => {
  view().scrollTop = top
  fireEvent.scroll(view())
}
// The frame a conversation opens in.
const opened = () => act(async () => { await new Promise((done) => requestAnimationFrame(done)) })

describe('following a conversation', () => {
  it("names the newest request's question of a conversation of several, none of one alone", () => {
    const content = document.createElement('div')
    content.innerHTML = '<article aria-label="Request 1"></article>'
    expect(newestQuestion(content)).toBeNull()
    content.innerHTML += '<article aria-label="Request 2"></article>'
    expect(newestQuestion(content)).toBe(content.lastElementChild)
    expect(newestQuestion(null)).toBeNull()
  })

  it("is another one with each request asked of it, not with those a research task asks itself", () => {
    const first = followedAs(conversation('running', ['10.8.0.2']))
    expect(followedAs(conversation('running', ['10.8.0.2', 'task']))).toBe(first)
    expect(followedAs(conversation('running', ['10.8.0.2', 'task', '10.8.0.2']))).not.toBe(first)
    expect(followedAs(conversation('running', ['10.8.0.2'], 'c2'))).not.toBe(first)
  })

  it('opens one under way at its foot, keeps it there as it grows, and once more as it ends', () => {
    const { rerender } = render(<Followed shown={conversation('running', ['10.8.0.2'])} />)
    grow(2000)
    expect(view().scrollTop).toBe(1500)
    grow(2600)
    expect(view().scrollTop).toBe(2100)

    // What it ends with (its proposals, how it ended) is drawn as it stops being followed.
    height = 2900
    rerender(<Followed shown={conversation('idle', ['10.8.0.2'])} />)
    expect(view().scrollTop).toBe(2400)
    height = 3200
    rerender(<Followed shown={conversation('idle', ['10.8.0.2'])} />)
    expect(view().scrollTop).toBe(2400)
  })

  it('leaves the view where the operator scrolled it, a next request of the task included, and "Latest" leads back', async () => {
    const user = userEvent.setup()
    const { rerender } = render(<Followed shown={conversation('running', ['10.8.0.2'])} />)
    grow(2000)
    scrollTo(200)
    grow(2600)
    rerender(<Followed shown={conversation('running', ['10.8.0.2', 'task'])} />)
    grow(2900)
    expect(view().scrollTop).toBe(200)

    await user.click(screen.getByRole('button', { name: 'Latest' }))
    await waitFor(() => expect(view().scrollTop).toBe(2400))
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Latest' })).not.toBeInTheDocument())
    grow(3200)
    expect(view().scrollTop).toBe(2700)
  })

  it('goes to the foot for a request just sent, wherever the operator was, and follows it from there', async () => {
    const user = userEvent.setup()
    const { rerender } = render(<Followed shown={conversation('idle', ['10.8.0.2'])} />)
    await opened()
    expect(view().scrollTop).toBe(0)
    await user.click(screen.getByRole('button', { name: 'Sent' }))
    await waitFor(() => expect(view().scrollTop).toBe(1500))

    scrollTo(300)
    rerender(<Followed shown={conversation('queued', ['10.8.0.2', '10.8.0.2'])} />)
    grow(2200)
    expect(view().scrollTop).toBe(1700)
  })

  it("opens one that is over on its newest request's question, following nothing", async () => {
    render(<Followed shown={conversation('idle', ['10.8.0.2', '10.8.0.2'])} />)
    await opened()
    expect(scrollIntoView.mock.contexts).toEqual([screen.getByRole('article', { name: 'Request 2' })])
    expect(scrollIntoView).toHaveBeenCalledWith({ block: 'start' })
    grow(2600)
    expect(view().scrollTop).toBe(0)
    expect(screen.queryByRole('button', { name: 'Latest' })).not.toBeInTheDocument()
  })

  it('leaves a page Back gave as it was left where it is', async () => {
    const page = document.createElement('main')
    page.scrollTop = 740
    render(<Followed shown={conversation('idle', ['10.8.0.2', '10.8.0.2'])} page={{ current: page }} />)
    await opened()
    expect(scrollIntoView).not.toHaveBeenCalled()
  })

  it('does nothing before a conversation is drawn, then opens it', async () => {
    const { rerender } = render(<Followed />)
    await opened()
    fireEvent.click(screen.getByRole('button', { name: 'Sent' }))
    expect(view().scrollTop).toBe(0)

    rerender(<Followed shown={conversation('idle', ['10.8.0.2', '10.8.0.2'])} />)
    await opened()
    expect(scrollIntoView).toHaveBeenCalledTimes(1)
  })
})
