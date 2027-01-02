import { ButtonLink } from 'ioiti-ui'
import { useState } from 'react'

import type { ServiceHealth } from '@/lib/types'

import { RestartButton, RestartDialog } from './RestartViews'
import { restartUnavailable } from './restarts'
import { containerOf, logHref } from './serviceTrouble'
import { useServices } from './useServices'

/**
 * What to do of a service in trouble, where it is said: read its log, start it again (its confirmation says what that
 * costs now), or sign in to Saxo, which no restart does.
 */
export function ServiceActions({ service }: { service: ServiceHealth }) {
  const state = useServices().data
  const [asked, setAsked] = useState<string[] | null>(null)
  const log = logHref(service.id)
  const container = containerOf(service.id, state)
  return (
    <>
      {service.id === 'saxo' && (
        <ButtonLink href="/system#saxo" size="sm" variant="outline">
          Authorise
        </ButtonLink>
      )}
      {log && (
        <ButtonLink href={log} size="sm" variant="outline" aria-label={`Log of ${service.name}`}>
          Log
        </ButtonLink>
      )}
      {state && container && (
        <>
          <RestartButton label="Restart" service={service.name} unavailable={restartUnavailable(state, container)} onClick={() => setAsked([container.id])} />
          <RestartDialog state={state} ids={asked} onClose={() => setAsked(null)} />
        </>
      )}
    </>
  )
}
