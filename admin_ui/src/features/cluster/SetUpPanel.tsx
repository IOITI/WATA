import { Alert, AlertDescription, AlertTitle, Button, Field, Hint, Input, Panel, Section, SegmentedControl } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'

import { ConfirmLiveAction } from '@/components/ConfirmLiveAction'
import { api } from '@/lib/api'
import type { ClusterState, NewCluster } from '@/lib/types'

import { clusterErrors, EMPTY_CLUSTER, isBeginning } from './clusterModel'

/** WATA on one server: what a second one brings, and what is needed to set a cluster up here. */
export function SetUpPanel({ unavailable }: { unavailable: string | null }) {
  const [typed, setTyped] = useState<NewCluster>(EMPTY_CLUSTER)
  const [tried, setTried] = useState(false)
  const [asking, setAsking] = useState(false)
  const errors = clusterErrors(typed)
  const shown = tried ? errors : {}
  const create = useAction({
    mutationFn: () => api.createCluster(typed),
    invalidates: [['cluster'], ['health']],
    failure: 'inline',
    onSuccess: () => setAsking(false),
  })
  const text = (field: keyof NewCluster, more: Partial<React.ComponentProps<typeof Input>> = {}) => (
    <Input value={typed[field]} onChange={(event) => setTyped({ ...typed, [field]: event.target.value })} autoComplete="off" {...more} />
  )
  const inBucket = typed.vote_by === 'bucket'
  return (
    <Panel
      bar
      title="Set up a cluster"
      description="WATA runs on this server alone. With a second one, which holds a copy of everything, trading goes on by itself when this one fails."
    >
      <form
        className="max-w-3xl space-y-6"
        onSubmit={(event) => {
          event.preventDefault()
          setTried(true)
          if (Object.keys(errors).length === 0) setAsking(true)
        }}
      >
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="This server's name" description="Shown on this page and on Telegram." error={shown.name}>
            {text('name', { placeholder: 'srv1' })}
          </Field>
          <Field label="Its address" description="Where the other servers reach it. Port 7443 unless you add another." error={shown.address}>
            {text('address', { placeholder: '203.0.113.7' })}
          </Field>
        </div>
        <Section title="Who decides that a server has failed" description="Two servers cannot tell a failure from a broken link between them: a third party has to say it.">
          <div className="space-y-4">
            <SegmentedControl
              label="The vote"
              value={typed.vote_by}
              onChange={(vote_by) => setTyped({ ...typed, vote_by })}
              options={[
                { value: 'bucket', label: 'A storage bucket' },
                { value: 'servers', label: 'Three servers' },
              ]}
            />
            <p className="text-sm text-muted-foreground">
              {inBucket
                ? 'For two servers. A small file in cloud storage that one server at a time can change, at a provider that hosts neither server. Cloudflare R2 is free for this use.'
                : 'Two servers out of three decide. The third may be a small machine that only votes. Until it has joined, another server takes over only when you say so.'}
            </p>
            {inBucket && (
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label="Bucket's address (S3 API)" className="sm:col-span-2" error={shown.endpoint}>
                  {text('endpoint', { placeholder: 'https://<account>.r2.cloudflarestorage.com' })}
                </Field>
                <Field label="Bucket" error={shown.bucket}>
                  {text('bucket')}
                </Field>
                <Field label="Region" description="auto for Cloudflare." error={shown.region}>
                  {text('region')}
                </Field>
                <Field label="Key ID" description="Of a key that opens this bucket alone." error={shown.key_id}>
                  {text('key_id')}
                </Field>
                <Field label="Secret key" error={shown.secret_key}>
                  {text('secret_key', { type: 'password', autoComplete: 'new-password' })}
                </Field>
                <Field label="Folder in the bucket" description="Empty for its top.">
                  {text('folder')}
                </Field>
              </div>
            )}
          </div>
        </Section>
        <Hint content={unavailable} wrap>
          <Button type="submit" disabled={unavailable !== null}>
            Set up the cluster
          </Button>
        </Hint>
      </form>
      <ConfirmLiveAction
        open={asking}
        title={`Set up a cluster on ${typed.name}`}
        confirmLabel="Slide to set it up"
        doneLabel="Begun"
        pending={create.isPending}
        error={create.error}
        warning="WATA stops for a minute or two while all its containers are made again."
        description={
          <p>
            {inBucket ? 'The bucket is tried first: that it answers, and that it refuses an outdated write. Then ' : ''}
            {typed.name} leads, and trades as before. Nothing is copied anywhere until you add a server. You sign in again.
          </p>
        }
        onConfirm={() => create.mutate()}
        onClose={() => {
          setAsking(false)
          create.reset()
        }}
      />
    </Panel>
  )
}

/** How far this server is in coming to its place, and what stopped it. */
export function BeginningAlert({ state, unavailable }: { state: ClusterState; unavailable: string | null }) {
  const [asking, setAsking] = useState(false)
  const start = useAction({ mutationFn: api.startCluster, invalidates: [['cluster']] })
  const anyway = useAction({
    mutationFn: () => api.startCluster(true),
    invalidates: [['cluster']],
    failure: 'inline',
    onSuccess: () => setAsking(false),
  })
  const beginning = state.beginning
  if (!beginning || beginning.done) return null
  return (
    <Alert tone={beginning.error ? 'danger' : 'info'} aria-live="polite">
      <AlertTitle>{beginning.error ? 'Setting up the cluster was cut short' : 'The cluster is being set up'}</AlertTitle>
      <AlertDescription>
        {beginning.error && <p>{beginning.error}</p>}
        {beginning.lines.length > 0 && <pre className="mt-2 max-h-40 overflow-auto font-mono text-xs whitespace-pre-wrap">{beginning.lines.join('\n')}</pre>}
        {beginning.error && !isBeginning(state) && (
          <div className="mt-3 flex flex-wrap gap-2">
            <Button size="sm" disabled={unavailable !== null} pending={start.isPending} onClick={() => start.mutate(false)}>
              Go on
            </Button>
            <Hint content="Whatever holds a restart back: a position open, the market open. The audit trail keeps it.">
              <Button size="sm" variant="outline" disabled={unavailable !== null || start.isPending} onClick={() => setAsking(true)}>
                Go on anyway
              </Button>
            </Hint>
          </div>
        )}
        <ConfirmLiveAction
          open={asking}
          title="Go on with the set-up anyway"
          confirmLabel="Slide to go on anyway"
          doneLabel="Begun"
          pending={anyway.isPending}
          error={anyway.error}
          warning="WATA stops for a minute or two while all its containers are made again: nothing trades, and nothing watches a position that is open."
          description={beginning.error && <p>What holds it back: {beginning.error}</p>}
          onConfirm={() => anyway.mutate()}
          onClose={() => {
            setAsking(false)
            anyway.reset()
          }}
        />
      </AlertDescription>
    </Alert>
  )
}
