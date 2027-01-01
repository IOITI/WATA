import { DescriptionList, Disclosure, formatMoney, SignedValue } from 'ioiti-ui'
import { Link } from 'react-router'

import { useSession } from '@/features/auth/auth-context'
import type { ExitLevel, Position } from '@/lib/types'

import { byClockLine, EXIT_NAMES, exitRows, knockOutLine, sellingLevels } from './exits'

function Level({ level, currency }: { level: ExitLevel; currency: string | null }) {
  return (
    <span className="whitespace-nowrap">
      <SignedValue value={level.percent} kind="percent" className="font-medium" />{' '}
      <span className="text-muted-foreground">
        ({formatMoney(level.price, currency)}, {EXIT_NAMES[level.why]})
      </span>
    </span>
  )
}

/**
 * Where WATA sells an open position: the two results one of which sells it, the next sale by the clock, how far the
 * index is from its turbo's knock-out, and every exit on demand. By the configuration as it is now, which the position
 * monitor follows from its next start: said while it still runs without a change of it.
 */
export function PositionExits({ position, timeZone, now }: { position: Position; timeZone: string; now: number }) {
  const { restart_services: waiting } = useSession()
  const { exits, instrument_currency: currency } = position
  if (exits === undefined) return null
  if (exits === null) {
    return <p className="text-sm text-warning">Where WATA sells it is not known: its configuration cannot be read.</p>
  }
  const levels = sellingLevels(exits)
  const lines = [byClockLine(exits.by_clock, timeZone, now), knockOutLine(exits.knock_out)].filter((line) => line !== null)
  return (
    <div className="space-y-1.5">
      {levels.length > 0 && (
        <p className="text-sm">
          Sold at <Level level={levels[0]} currency={currency} />
          {levels[1] && (
            <>
              {' '}
              or <Level level={levels[1]} currency={currency} />
            </>
          )}
        </p>
      )}
      {lines.map((line) => (
        <p key={line} className="text-xs text-muted-foreground">
          {line}
        </p>
      ))}
      {waiting?.some((service) => service.id === 'position_monitor') && (
        <p className="text-xs text-warning">
          These are the exits saved since. The position monitor sells by those it started with until it is restarted, on{' '}
          <Link to="/system" className="underline underline-offset-2">
            System
          </Link>
          .
        </p>
      )}
      <Disclosure summary={<span className="text-xs">Every exit</span>}>
        <DescriptionList className="max-w-md pt-1" compressed divided numeric items={exitRows(exits, currency, timeZone)} />
      </Disclosure>
    </div>
  )
}
