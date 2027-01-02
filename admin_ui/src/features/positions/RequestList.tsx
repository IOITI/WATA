import { Badge, cn, Disclosure, formatClock, formatNumber, formatWait, ShowMore, TextLink } from 'ioiti-ui'
import { useId, useState } from 'react'

import type { OrderRequest } from '@/lib/types'

import { isSignalUuid, signalLink } from './orderLife'
import { REQUEST_RESULTS, requestLabel, requestTookMs, saxoAnswer } from './orderRequests'

// Time and request side by side, the result and Saxo's answer under them on a phone; one line from a tablet up.
const REQUEST_GRID =
  'grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-0.5 sm:grid-cols-[7.5rem_minmax(0,1fr)_10rem_minmax(0,1.6fr)]'

const SERVICES: Record<string, string> = { trader: 'trader', position_monitor: 'position monitor' }

/** A body as it was kept, laid out when it is JSON. */
function body(text: string): string {
  try {
    return JSON.stringify(JSON.parse(text), null, 2)
  } catch {
    return text
  }
}

function Sent({ request }: { request: OrderRequest }) {
  return (
    <Disclosure className="col-span-full text-xs" summary={<span className="font-normal">Request and answer</span>}>
      <dl className="grid gap-x-4 gap-y-1 text-muted-foreground sm:grid-cols-[9rem_minmax(0,1fr)]">
        {request.reason && (
          <>
            <dt>Why WATA sent it</dt>
            <dd className="text-foreground/80">{request.reason}</dd>
          </>
        )}
        {request.signal_uuid && (
          <>
            <dt>Signal</dt>
            <dd className="font-mono text-foreground/80">
              {isSignalUuid(request.signal_uuid) ? (
                <TextLink href={signalLink(request.signal_uuid)}>
                  {request.signal_uuid}
                </TextLink>
              ) : (
                request.signal_uuid
              )}
            </dd>
          </>
        )}
        <dt>Sent to Saxo</dt>
        <dd>
          {request.request_body ? (
            <pre className="max-h-48 overflow-auto rounded-md bg-muted/40 p-2 font-mono text-xs text-foreground/80">
              {body(request.request_body)}
            </pre>
          ) : (
            '—'
          )}
        </dd>
        <dt>Saxo’s answer</dt>
        <dd>
          {request.response_body ? (
            <pre className="max-h-48 overflow-auto rounded-md bg-muted/40 p-2 font-mono text-xs text-foreground/80 [overflow-wrap:anywhere] whitespace-pre-wrap">
              {body(request.response_body)}
            </pre>
          ) : (
            'Nothing came back'
          )}
        </dd>
      </dl>
    </Disclosure>
  )
}

interface RequestListProps {
  requests: OrderRequest[]
  timeZone: string
  /** For screen readers: whose requests these are. */
  label: string
  /** How many earlier ones are not given: only the latest are, when there are many. */
  hidden?: number
}

/** How many are listed before the others are asked for: a sale refused again and again sends dozens of them. */
const FIRST_SHOWN = 10

/** Requests sent to Saxo's order endpoint, a line each: when, what, by which service, Saxo's answer. */
export function RequestList({ requests, timeZone, label, hidden = 0 }: RequestListProps) {
  const [all, setAll] = useState(false)
  const id = useId()
  if (requests.length === 0) return null
  const shown = all ? requests : requests.slice(0, FIRST_SHOWN)
  return (
    <div className="max-w-[60rem]">
      <div
        aria-hidden="true"
        className={cn(REQUEST_GRID, 'hidden border-b border-border/40 py-1 font-medium text-muted-foreground sm:grid')}
      >
        <span>Time</span>
        <span>Request</span>
        <span>Result</span>
        <span>Saxo’s answer</span>
      </div>
      <ol id={id} aria-label={label} className="divide-y divide-border/40">
        {shown.map((request) => {
          const result = REQUEST_RESULTS[request.outcome ?? 'error']
          const took = requestTookMs(request)
          return (
            <li key={request.request_id} className={cn(REQUEST_GRID, 'grid py-1.5')}>
              <span className="whitespace-nowrap tabular-nums">{formatClock(request.requested_at, timeZone)}</span>
              <span className="min-w-0">
                {requestLabel(request)}
                {request.recorded_by && (
                  <span className="text-muted-foreground"> · {SERVICES[request.recorded_by] ?? request.recorded_by}</span>
                )}
              </span>
              <span className="flex flex-wrap items-center gap-x-2">
                <Badge tone={result.tone}>{result.label}</Badge>
                {took != null && <span className="text-muted-foreground tabular-nums">{formatWait(took)}</span>}
              </span>
              <span
                className={cn(
                  'text-muted-foreground [overflow-wrap:anywhere]',
                  request.outcome !== 'accepted' && 'text-foreground/90',
                )}
              >
                {saxoAnswer(request)}
              </span>
              <Sent request={request} />
            </li>
          )
        })}
      </ol>
      {requests.length > FIRST_SHOWN && (
        <ShowMore
          className="pt-2"
          shown={shown.length}
          total={requests.length}
          controls={id}
          onShowAll={() => setAll(true)}
          onShowFewer={() => setAll(false)}
        />
      )}
      {hidden > 0 && (
        <p className="mt-1 text-muted-foreground">
          {hidden === 1 ? 'One earlier request is' : `${formatNumber(hidden)} earlier requests are`} not shown.
        </p>
      )}
    </div>
  )
}
