import { DescriptionList, Disclosure, formatMoney, SignedValue, TextLink } from 'ioiti-ui'

import type { ExitLevel, Position } from '@/lib/types'

import { byClockLine, EXIT_NAMES, exitRows, knockOutLine, sellingLevels, soldAtWords } from './exits'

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
 * index is from its turbo's knock-out, and every exit on demand. They are the exits the position monitor started with:
 * it is said when others were saved since, and when what it started with is not known, those saved being given then.
 */
export function PositionExits({ position, timeZone, now }: { position: Position; timeZone: string; now: number }) {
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
          {soldAtWords(exits)} <Level level={levels[0]} currency={currency} />
          {levels[1] && (
            <>
              {' '}
              or <Level level={levels[1]} currency={currency} />
            </>
          )}
        </p>
      )}
      {lines.map((line) => (
        <p key={line} className="text-sm text-muted-foreground">
          {line}
        </p>
      ))}
      {exits.saved_since !== false && (
        <p className="text-sm text-warning">
          {exits.saved_since
            ? 'Other exits were saved since the position monitor started. It sells by these until it is restarted, on'
            : 'Whether the position monitor already sells by them is not known: it takes what is saved as it starts. See'}{' '}
          <TextLink href="/system">System</TextLink>.
        </p>
      )}
      <Disclosure summary={<span className="text-xs">Every exit</span>}>
        <DescriptionList className="max-w-md pt-1" compressed divided numeric items={exitRows(exits, currency, timeZone)} />
      </Disclosure>
    </div>
  )
}
