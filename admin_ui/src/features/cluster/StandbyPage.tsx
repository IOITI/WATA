import { Alert, AlertDescription, AlertTitle, Button, Hint, QueryState } from 'ioiti-ui'
import { useState } from 'react'

import { WataLogo } from '@/components/WataLogo'
import { useAuth, useSession } from '@/features/auth/auth-context'

import { ClusterConfirm } from './ClusterDialogs'
import type { Asked } from './ClusterDialogs'
import { ClusterOverview } from './ClusterPage'
import { CLUSTER_EVERY, useCluster } from './useCluster'

/**
 * What a server that waits shows while no server that leads can be reached: the cluster alone, why nobody took over, and
 * how to have this one lead. Once one leads, this address shows its pages again, and asks to sign in there.
 */
export function StandbyPage() {
  const session = useSession()
  const { logout } = useAuth()
  const query = useCluster()
  const [asked, setAsked] = useState<Asked | null>(null)
  const state = query.data?.state
  const gone = state?.leader ?? 'The server that leads'
  return (
    <main className="mx-auto flex min-h-dvh w-full max-w-6xl flex-col gap-6 p-4 sm:p-8">
      <header className="flex flex-wrap items-center justify-between gap-4">
        <WataLogo className="w-24" />
        <Button variant="ghost" size="sm" onClick={() => void logout()}>
          Sign out
        </Button>
      </header>
      <h1 className="text-2xl font-semibold tracking-tight">No server that leads can be reached</h1>
      <QueryState query={query} every={CLUSTER_EVERY}>
        {(view) =>
          !view.state || view.state.alone ? (
            <Alert tone="danger">
              <AlertTitle>The agent of this server does not answer</AlertTitle>
              <AlertDescription>{view.error} On the server, systemctl status watacluster says why.</AlertDescription>
            </Alert>
          ) : (
            <div className="flex flex-col gap-6">
              <Alert tone="danger">
                <AlertTitle>
                  This is {view.state.server}, which waits. {gone} does not answer from here.
                </AlertTitle>
                <AlertDescription>
                  <p>
                    {view.state.refusal
                      ? `${view.state.server} has not taken over: ${view.state.refusal}`
                      : `${view.state.server} is about to take the lead by itself.`}{' '}
                    {gone} may still trade if only the link between the two servers is cut.
                  </p>
                  <Hint content={session.actions_enabled ? undefined : 'Operator actions are disabled in the configuration'} wrap>
                    <Button className="mt-3" size="sm" variant="danger" disabled={!session.actions_enabled} onClick={() => setAsked({ what: 'force' })}>
                      Have {view.state.server} lead by force
                    </Button>
                  </Hint>
                </AlertDescription>
              </Alert>
              <ClusterOverview view={view} onAsk={setAsked} troubleSaid />
            </div>
          )
        }
      </QueryState>
      {asked && state && <ClusterConfirm asked={asked} state={state} holds={null} onClose={() => setAsked(null)} />}
    </main>
  )
}
