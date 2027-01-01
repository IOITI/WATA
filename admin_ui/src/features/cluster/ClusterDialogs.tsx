import { Alert, AlertDescription, AlertTitle, Button, Checkbox, CodeBlock, Dialog, ErrorText, SegmentedControl } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'
import type { ChangeEvent } from 'react'

import { ConfirmLiveAction } from '@/components/ConfirmLiveAction'
import { api } from '@/lib/api'
import type { ClusterState } from '@/lib/types'

import { joinCommand, keyInGroups, sentence, toBeOff } from './clusterModel'

/** What the operator is asked before something is done to the cluster. */
export type Asked =
  | { what: 'lead'; to: string }
  | { what: 'force' }
  | { what: 'takeover'; on: boolean }
  | { what: 'remove'; name: string }
  | { what: 'let-in'; coming: NonNullable<ClusterState['coming']> }

const CHANGED = [['cluster'], ['health']] as const

/** The code a new server comes in with, and what to do with it there. One that only votes has a part where the servers vote alone. */
export function InviteDialog({ state, onClose }: { state: ClusterState; onClose: () => void }) {
  const [votes, setVotes] = useState<'whole' | 'votes'>('whole')
  const mayVote = state.vote.by === 'servers'
  const invite = useAction({ mutationFn: api.inviteServer, invalidates: [...CHANGED], failure: 'inline' })
  const code = invite.data?.code
  return (
    <Dialog
      open
      size="lg"
      onClose={onClose}
      title="Add a server"
      description="A code lets one server ask to come in. It is good once, for 15 minutes, and you let the server in yourself."
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose}>
            {code ? 'Close' : 'Cancel'}
          </Button>
          {!code && (
            <Button size="sm" pending={invite.isPending} onClick={() => invite.mutate()}>
              Get a code
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-4 text-sm">
        {mayVote && (
          <SegmentedControl
            label="What the new server is"
            value={votes}
            onChange={setVotes}
            options={[
              { value: 'whole', label: 'Holds a copy' },
              { value: 'votes', label: 'Only votes' },
            ]}
          />
        )}
        <p className="text-muted-foreground">
          {votes === 'whole'
            ? 'It gets a copy of everything, the credentials included, and can take over.'
            : 'It holds nothing of WATA: a third vote, on a small machine.'}
        </p>
        <ol className="list-decimal space-y-2 pl-5">
          <li>Open TCP port 7443 between the servers in their providers&apos; firewalls.</li>
          <li>
            Install this release on the new server from your computer
            {votes === 'whole' ? ', with -e joins=true.' : ', in the wata_vote group of the inventory.'}
          </li>
          <li>On the new server, run the command below. Change the name if you like.</li>
          <li>Come back here: the server appears, with its key. Compare it with the one it shows, then let it in.</li>
        </ol>
        {code && <CodeBlock language="shell" code={joinCommand(code, votes === 'votes')} />}
        <ErrorText error={invite.error} />
      </div>
    </Dialog>
  )
}

/** What the operator ticks before it is done, in the words that they agree to: null for nothing. */
function toTick(asked: Asked, state: ClusterState, holds: string | null): string | null {
  switch (asked.what) {
    case 'lead':
      return holds
    case 'force': {
      const off = toBeOff(state)
      return off ? `${off} is off, and stays off` : 'The other servers are off, and stay off'
    }
    case 'let-in':
      return 'The new server shows the same key'
    default:
      return null
  }
}

/** The confirmations. Each says what will happen, and what is at stake. */
export function ClusterConfirm({ asked, state, holds, onClose }: { asked: Asked; state: ClusterState; holds: string | null; onClose: () => void }) {
  // The page is read again meanwhile. Ticked of one server, or for one reason, it is not of the next: another may lead by then.
  const words = toTick(asked, state, holds)
  const [ticked, setTicked] = useState<string | null>(null)
  const sure = words !== null && ticked === words
  const tick = { checked: sure, onChange: (event: ChangeEvent<HTMLInputElement>) => setTicked(event.target.checked ? words : null) }
  const act = useAction({
    mutationFn: () => {
      switch (asked.what) {
        case 'lead':
          return api.moveLead(asked.to, sure)
        case 'force':
          return api.forceLead(state.server, toBeOff(state))
        case 'takeover':
          return api.switchTakeover(asked.on)
        case 'remove':
          return api.removeServer(asked.name)
        case 'let-in':
          return api.letServerIn(asked.coming.name, asked.coming.key)
      }
    },
    invalidates: [...CHANGED],
    failure: 'inline',
    onSuccess: onClose,
  })
  const common = { open: true, pending: act.isPending, error: act.error, onConfirm: () => act.mutate(), onClose }
  switch (asked.what) {
    case 'lead':
      return (
        <ConfirmLiveAction
          {...common}
          title={`Have ${asked.to} lead`}
          confirmLabel="Slide to move the lead"
          doneLabel="Asked"
          blocked={Boolean(holds) && !sure}
          warning="Nothing trades for about half a minute, and nothing watches a position meanwhile."
          description={
            <div className="space-y-3">
              {holds && (
                <>
                  <Alert tone="danger">
                    <AlertTitle>Better not now</AlertTitle>
                    <AlertDescription>{sentence(holds)}</AlertDescription>
                  </Alert>
                  <Checkbox label="Move the lead anyway" {...tick} />
                </>
              )}
              <p>
                {state.leader} stops, {asked.to} takes in what is left to copy, then trades. No confirmed write is lost. You sign in
                again, at {asked.to}&apos;s address or at this one.
              </p>
            </div>
          }
        />
      )
    case 'force': {
      const off = toBeOff(state)
      const joins = state.vote.by === 'servers' // with a bucket it waits, and copies again by itself
      return (
        <ConfirmLiveAction
          {...common}
          title={`Have ${state.server} lead without the others`}
          confirmLabel="Slide to lead by force"
          doneLabel="Asked"
          blocked={!sure}
          warning={`If ${off ?? 'another server'} still runs, two servers will trade the same account.`}
          description={
            <div className="space-y-3">
              <p>
                {off
                  ? `Switch ${off} off first, in its provider's panel. What it wrote after its copy stopped is lost${joins ? ', and it has to join again before it comes back' : ''}.`
                  : `Switch the other servers off first, in their providers' panels.${joins ? ' They have to join again before they come back.' : ''} If one of them led since ${state.server} was last on, what it wrote is lost.`}
              </p>
              <Checkbox label={words} {...tick} />
            </div>
          }
        />
      )
    }
    case 'takeover':
      return (
        <ConfirmLiveAction
          {...common}
          title={asked.on ? 'Switch automatic takeover on' : 'Switch automatic takeover off'}
          gesture="button"
          confirmLabel={asked.on ? 'Switch it on' : 'Switch it off'}
          warning={asked.on ? 'Another server will trade by itself if this one stops answering.' : 'If this server stops, nothing trades until you have another one lead.'}
          description={asked.on ? `${state.ready ?? 'The ready server'} takes the lead after about 20 s of silence.` : 'The copies go on. You can still move the lead by hand.'}
        />
      )
    case 'remove':
      return (
        <ConfirmLiveAction
          {...common}
          title={`Remove ${asked.name}`}
          confirmLabel="Slide to remove"
          doneLabel="Removed"
          warning={`${asked.name} loses its access at once, and nothing is copied to it any more.`}
          description={`Its files stay on it: it had a copy of WATA's credentials. If ${asked.name} is not yours any more, change Saxo's app secret, the Telegram bot, the tokens, Capital.com's and Anthropic's keys (Configuration, Credentials), and the passwords of .env.${
            state.vote.by === 'bucket' ? " With the bucket's key it could still write who leads: set the cluster up again with another one." : ''
          }`}
        />
      )
    case 'let-in': {
      // The key that was compared is the one of the server that asked as this opened, whoever asks now.
      const { coming } = asked
      const gone = !act.isPending && !act.isSuccess && state.coming?.key !== coming.key
      return (
        <ConfirmLiveAction
          {...common}
          title={`Let ${coming.name} in`}
          confirmLabel="Slide to let it in"
          doneLabel="It is in"
          blocked={!sure || gone}
          warning={coming.vote_only ? 'It will vote on which server leads.' : 'It gets a copy of everything, the credentials included.'}
          description={
            <div className="space-y-3">
              {gone && (
                <Alert tone="danger">
                  <AlertDescription>{coming.name} does not ask to come in any more. Close this, and look at who does.</AlertDescription>
                </Alert>
              )}
              <p>It asked from {coming.seen_from}, and shows this key:</p>
              <p className="rounded-lg border border-border/60 px-3 py-2 font-mono text-xs break-words">{keyInGroups(coming.key)}</p>
              <Checkbox label={words} {...tick} />
            </div>
          }
        />
      )
    }
  }
}
