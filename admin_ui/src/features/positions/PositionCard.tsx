import { formatMoney, formatNumber, SignedValue } from 'ioiti-ui'

import { ActionBadge } from '@/components/status'
import { localDay } from '@/features/backtests/model'
import type { Position } from '@/lib/types'

import { ClosePositionButton } from './ClosePositionButton'
import { heldLine } from './exits'
import { PositionChart } from './PositionChart'
import { PositionExits } from './PositionExits'
import { PositionLiveValue } from './PositionLiveValue'
import { SellRefused } from './SellRefused'

interface PositionCardProps {
  position: Position
  timeZone: string
  now: number
  actionsEnabled: boolean
}

/**
 * An open position at a glance: what it makes, where it is sold, its turbo since the purchase, the way out. The last
 * is beside its name on a computer, and under the thumb on a phone. Its figures are beside its chart where the card
 * itself is wide enough for the two, whatever else is on the page.
 */
export function PositionCard({ position, timeZone, now, actionsEnabled }: PositionCardProps) {
  const currency = position.instrument_currency
  return (
    <div className="@container grid grid-cols-1 gap-x-4 gap-y-3 sm:grid-cols-[minmax(0,1fr)_auto]">
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          <p className="min-w-0 text-sm font-medium">{position.instrument_name ?? `Position ${position.position_id}`}</p>
          <ActionBadge action={position.action} />
        </div>
        <p className="mt-0.5 text-xs text-muted-foreground">
          {formatNumber(position.position_amount)} at {formatMoney(position.position_open_price, currency)}
          {position.execution_time_open && `, ${heldLine(position.execution_time_open, timeZone, now)}`}. Best so far{' '}
          <SignedValue value={position.position_max_performance_percent} kind="percent" />
        </p>
        {position.sell_refusals && (
          <SellRefused positionId={position.position_id} refusals={position.sell_refusals} timeZone={timeZone} />
        )}
      </div>
      {actionsEnabled && (
        <div className="max-sm:order-last max-sm:[&_button]:w-full">
          <ClosePositionButton position={position} />
        </div>
      )}
      <div className="grid grid-cols-1 gap-x-8 gap-y-3 sm:col-span-2 @4xl:grid-cols-[minmax(0,20rem)_minmax(0,1fr)]">
        <div className="space-y-3">
          <PositionLiveValue position={position} timeZone={timeZone} lead />
          <PositionExits position={position} timeZone={timeZone} now={now} />
        </div>
        <div className="min-w-0">
          <PositionChart position={position} today={localDay(new Date(now).toISOString(), timeZone)} />
        </div>
      </div>
    </div>
  )
}
