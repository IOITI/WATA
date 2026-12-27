import { Alert, AlertDescription, AlertTitle, Button, Hint, QueryState } from 'ioiti-ui'
import { useState } from 'react'

import { WataLogo } from '@/components/WataLogo'
import { useAuth, useSession } from '@/features/auth/auth-context'

import { ClusterConfirm } from './ClusterDialogs'
import type { Asked } from './ClusterDialogs'
import { standing } from './clusterModel'
import { ClusterOverview } from './ClusterPage'
import { CLUSTER_EVERY, useCluster, useKnownView } from './useCluster'

/**
 * What a server that does not lead shows while it cannot show the pages of the one that does: the cluster alone, what is
 * wrong, and how to have this one lead where that is the way out. Once the pages of one that leads are reached, this address
 * shows them again, and asks to sign in there.
 */
export function StandbyPage() {
  const session = useSession()
  const { logout } = useAuth()
  const query = useCluster()
  const [asked, setAsked] = useState<Asked | null>(null)
  const known = useKnownView(query.data)
  const state = query.data?.state
  const how = query.data && state && !state.alone ? standing(query.data) : null
  return (
    <main className="mx-auto flex min-h-dvh w-full max-w-6xl flex-col gap-6 p-4 sm:p-8">
      <header className="flex flex-wrap items-center justify-between gap-4">
        <WataLogo className="w-24" />
        <Button variant="ghost" size="sm" onClick={() => void logout()}>
          Sign out
        </Button>
      </header>
      <h1 className="text-2xl font-semibold tracking-tight">{how?.heading ?? 'This server does not lead'}</h1>
      <QueryState query={query} every={CLUSTER_EVERY}>
        {(view) =>
          view.state?.alone ? (
            <Alert tone="danger">
              <AlertTitle>This server is in no cluster any more</AlertTitle>
              <AlertDescription>Nothing trades here: its programs wait for a lead that nobody gives. On the server, watacluster join brings it into a cluster again.</AlertDescription>
            </Alert>
          ) : !view.state || !how ? (
            <Alert tone="danger">
              <AlertTitle>The agent of this server does not answer</AlertTitle>
              <AlertDescription>{view.error} On the server, systemctl status watacluster says why.</AlertDescription>
            </Alert>
          ) : (
            <div className="flex flex-col gap-6">
              <Alert tone={how.tone}>
                <AlertTitle>{how.title}</AlertTitle>
                <AlertDescription>
                  <p>{how.why}</p>
                  {how.force && (
                    <Hint content={session.actions_enabled ? undefined : 'Operator actions are disabled in the configuration'} wrap>
                      <Button className="mt-3" size="sm" variant="danger" disabled={!session.actions_enabled} onClick={() => setAsked({ what: 'force' })}>
                        Have {view.state.server} lead by force
                      </Button>
                    </Hint>
                  )}
                </AlertDescription>
              </Alert>
              <ClusterOverview view={view} onAsk={setAsked} troubleSaid />
            </div>
          )
        }
      </QueryState>
      {asked && known && <ClusterConfirm asked={asked} state={known.state!} holds={null} onClose={() => setAsked(null)} />}
    </main>
  )
}
