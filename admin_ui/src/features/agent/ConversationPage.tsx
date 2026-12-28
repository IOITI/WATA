// One conversation of the AI agent, on its own page: every request, what the agent did and proposed, and
// the next request. It goes on when the page is closed; the bell says when it is done. While it works, the page
// follows its newest step (useConversationFollow). A research task's panel says who works on it, the agent or Claude from
// outside WATA, and what Claude did.

import { Alert, AlertDescription, Badge, ButtonLink, Hint, InlineEdit, PageHeader, QueryState, useDescribeError, useMainScroll } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { ExternalLink } from 'lucide-react'
import { useParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { api, isNotFound } from '@/lib/api'

import { AgentComposer } from './AgentComposer'
import { heldBy } from './attachments'
import { ConversationView } from './ConversationView'
import { LatestButton } from './LatestButton'
import { TaskPanel } from './TaskPanel'
import { conversationSaid, costText, subjectLink, subjectSaid, withAgent } from './model'
import { conversationKey, useConversation } from './useConversation'
import { useConversationFollow } from './useConversationFollow'

export function ConversationPage() {
  const { conversationId = '' } = useParams()
  const describe = useDescribeError()
  const conversation = useConversation(conversationId)
  const rename = useAction({
    mutationFn: (title: string) => api.renameAgentConversation(conversationId, title),
    invalidates: [conversationKey(conversationId), ['agent-conversations']],
    failure: 'inline',
  })
  const data = conversation.data
  const follow = useConversationFollow(data, useMainScroll())

  if (isNotFound(conversation.error)) {
    return (
      <NotFoundState
        title="No such conversation"
        description="The AI agent has no conversation at this address: it may have been removed, or the address is mistyped."
        suggestions={[{ label: 'AI agent', href: '/agent', description: 'Every conversation, and a new one' }]}
      />
    )
  }
  const said = data && conversationSaid(data.status, data.requests[data.requests.length - 1]?.status, data.task)

  return (
    <>
      <PageHeader
        // Left out while it loads: the title of the row that led here stands there meanwhile. Its word where it cannot be read.
        title={data?.title ?? (conversation.isError ? 'Conversation' : undefined)}
        description={
          data && said && (
            <span className="inline-flex flex-wrap items-center gap-2">
              <Badge variant="soft" tone={said.tone}>{said.label}</Badge>
              {data.subject && (
                <span>
                  About {subjectSaid(data.subject)}
                  {heldBy(data).length > 1 && ` and ${heldBy(data).length - 1} more`}
                </span>
              )}
              <span>{costText(data.cost_usd)} so far</span>
            </span>
          )
        }
        actions={
          data?.subject && (
            <Hint content="Its page, with this conversation beside it">
              <ButtonLink href={`${subjectLink(data.subject)}${withAgent(new URLSearchParams(), data.id)}`}
                size="sm" variant="outline" leftIcon={<ExternalLink className="size-3.5" />}>
                Beside the {data.subject.kind}
              </ButtonLink>
            </Hint>
          )
        }
      />
      <QueryState query={conversation}>
        {(data) => (
          // The page's width whatever it holds: sized by its content, a long title made it wider than a phone. Another
          // conversation is drawn anew, read already or not: nothing of the one before goes on in it.
          <div key={data.id} className="mx-auto w-full max-w-4xl space-y-6">
            <InlineEdit label="Title" value={data.title} onSave={(title) => rename.mutateAsync(title).then(() => undefined)} />
            {data.task && <TaskPanel conversation={data} task={data.task} />}
            <div ref={follow.ref}>
              <ConversationView conversation={data} />
            </div>
            {/* The field floats over what scrolls under it, with no band of its own: a band of the page's colour
                was a box on the glass material's washes. Above the activity's step marks (z-10), and above the bar of a phone,
                which the window scrolls the page under. */}
            <div className="sticky bottom-[calc(var(--phone-bar-room,0px)+0.75rem)] z-20">
              <LatestButton away={follow.away} onClick={follow.toEnd} />
              <AgentComposer conversation={data} floating onSent={follow.toEnd} />
            </div>
            {rename.error && (
              <Alert tone="danger" role="alert"><AlertDescription>{describe(rename.error)}</AlertDescription></Alert>
            )}
          </div>
        )}
      </QueryState>
    </>
  )
}
