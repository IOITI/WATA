// The TA engine, which runs the signal rules: one line while it is well, and why once it is not. Over the rules (the
// Signal rules page) and over its own figures (the Engine monitor, which also says what it runs on).

import { Alert, AlertDescription, AlertTitle, Code, StatusBadge, TextLink } from 'ioiti-ui'
import type { ReactNode } from 'react'

import { anchorOf } from '@/features/config/catalog'
import { asPagesWrite } from '@/lib/sentence'
import type { TaEngine } from '@/lib/types'

import { ENGINE_TROUBLE, engineSaid } from './monitorModel'

const SWITCH = `/config/ta#${anchorOf('trade.config.ta_engine.enabled')}`

export function EngineLine({ engine, timeZone, children }: {
  engine: TaEngine
  timeZone: string
  /** What follows its sentence, in the same line: the way to its monitor, what it runs on. */
  children?: ReactNode
}) {
  const said = engineSaid(engine, timeZone)
  if (engine.status === 'ok') {
    return (
      <p className="text-sm leading-6">
        <span className="mr-2 inline-flex align-middle"><StatusBadge status="ok" /></span>
        {said} {children}
      </p>
    )
  }
  const trouble = ENGINE_TROUBLE[engine.status]
  return (
    <Alert tone={trouble.tone}>
      <AlertTitle>{trouble.title}</AlertTitle>
      <AlertDescription className="space-y-1">
        {engine.enabled ? (
          <p>{asPagesWrite(engine.detail)}</p>
        ) : (
          <p>
            They run once <TextLink href={SWITCH}>Run the signal rules</TextLink> is on and <Code>ta</Code> is in{' '}
            <Code>COMPOSE_PROFILES</Code>. Rules can be made before: they wait for it.
          </p>
        )}
        {engine.engine && <p>{said} {children}</p>}
      </AlertDescription>
    </Alert>
  )
}
