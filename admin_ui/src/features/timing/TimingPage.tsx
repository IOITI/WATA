import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  BarList,
  Columns,
  formatNumber,
  KpiGrid,
  KpiTile,
  PageHeader,
  Panel,
  param,
  QueryState,
  Section,
  SegmentedControl,
  ShowMore,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
} from 'ioiti-ui'
import { useAddressParam } from 'ioiti-ui/react-router'
import { useId, useState } from 'react'

import { ActionBadge } from '@/components/status'
import { dayOrdersHref } from '@/features/positions/tradesLinks'
import { api } from '@/lib/api'
import type { TimingEntry } from '@/lib/types'
import { formatWallTime } from '@/lib/wallTime'

import { AFTER_ORDER, BEFORE_ORDER, dayOf, orderIn, orderTimes, STEPS, stepsTook, typicalSteps } from './timing'

const PERIODS = ['7', '30', '90'].map((days) => ({ value: days, label: `${days} days` }))

const milliseconds = (value: number) => `${formatNumber(value)} ms`
const known = (value: number | null) => (value === null ? '—' : milliseconds(value))

// The days the figures are over, in the address (`?days=7`): 30 by default.
const DAYS = param.number(30, { min: 1, max: 365 })

/** How often the times are read again: what QueryState counts the answers by. */
const EVERY_MS = 60_000

/** The newest purchases, before the others are asked for. */
const NEWEST = 20

/** When a purchase was made, leading to the orders of its day. */
function Made({ entry }: { entry: TimingEntry }) {
  const day = dayOf(entry)
  const said = formatWallTime(entry.timestamp)
  return day ? <TextLink variant="hover" data-page-name={undefined} href={dayOrdersHref(day)}>{said}</TextLink> : said
}

function Typical({ entries }: { entries: TimingEntry[] }) {
  const before = typicalSteps(entries, BEFORE_ORDER)
  const after = typicalSteps(entries, AFTER_ORDER)
  // One scale for both, so that their bars compare.
  const longest = Math.max(1, ...[...before, ...after].map(({ ms }) => ms))
  const items = (steps: typeof before) => steps.map(({ step, ms }) => ({ label: step.doing, value: ms }))
  return (
    <Columns density="compact">
      <div className="min-w-0">
        <Section title="Until Saxo has the order" description="What sets your price.">
          <BarList label="Until Saxo has the order" items={items(before)} max={longest} format={milliseconds} />
        </Section>
      </div>
      {after.length > 0 && (
        <div className="min-w-0">
          <Section title="Once Saxo has it" description="It costs nothing: the price is set.">
            <BarList label="Once Saxo has the order" items={items(after)} max={longest} format={milliseconds} />
          </Section>
        </div>
      )}
    </Columns>
  )
}

function Purchases({ entries }: { entries: TimingEntry[] }) {
  const id = useId()
  const [all, setAll] = useState(false)
  const shown = all ? entries : entries.slice(0, NEWEST)
  return (
    <div>
      <Table id={id} density="compact" className="whitespace-nowrap" aria-label="What each step of each purchase took, in milliseconds">
        <TableHead>
          <TableRow>
            <TableHeaderCell>Bought</TableHeaderCell>
            <TableHeaderCell numeric>With Saxo in</TableHeaderCell>
            <TableHeaderCell>Signal</TableHeaderCell>
            {STEPS.map((step) => <TableHeaderCell numeric key={step.id}>{step.label}</TableHeaderCell>)}
          </TableRow>
        </TableHead>
        <TableBody>
          {shown.map((entry, index) => {
            const took = stepsTook(entry)
            return (
              <TableRow key={`${entry.timestamp}-${index}`}>
                <TableCell><Made entry={entry} /></TableCell>
                <TableCell numeric className="font-medium">{known(orderIn(entry))}</TableCell>
                <TableCell><ActionBadge action={entry.action} /></TableCell>
                {STEPS.map((step) => (
                  <TableCell numeric key={step.id} className="text-muted-foreground">
                    {took[step.id] == null ? '—' : formatNumber(took[step.id]!)}
                  </TableCell>
                ))}
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
      {entries.length > NEWEST && (
        <ShowMore className="mt-3" shown={shown.length} total={entries.length} onShowAll={() => setAll(true)} onShowFewer={() => setAll(false)} controls={id} />
      )}
    </div>
  )
}

export function TimingPage() {
  const [days, setDays] = useAddressParam('days', DAYS)
  const timingQuery = useQuery({
    queryKey: ['execution-timing', days],
    queryFn: () => api.executionTimings(days),
    refetchInterval: EVERY_MS,
    placeholderData: keepPreviousData,
  })

  return (
    <>
      <PageHeader
        title="Execution timing"
        description="How long WATA takes to buy, from its decision to Saxo having the order."
        actions={<SegmentedControl label="Period" size="sm" options={PERIODS} value={String(days)} onChange={(period) => setDays(Number(period))} />}
      />

      {/* Another period keeps the figures there, dimmed, until its own arrive. */}
      <QueryState query={timingQuery} every={EVERY_MS}>
        {({ entries }) => {
          if (entries.length === 0) {
            return (
              <Panel>
                <p className="py-10 text-center text-sm text-muted-foreground">No purchase was timed in this period.</p>
              </Panel>
            )
          }
          const times = orderTimes(entries)
          return (
            <>
              <KpiGrid>
                <KpiTile label="Typical purchase" value={known(times.median)} hint="Until Saxo has the order: half were faster" />
                <KpiTile label="Slow purchase" value={known(times.p90)} hint="Nine in ten were faster" />
                <KpiTile
                  label="Slowest"
                  value={known(times.slowest && orderIn(times.slowest))}
                  hint={times.slowest ? <Made entry={times.slowest} /> : undefined}
                />
                <KpiTile label="Purchases timed" value={formatNumber(entries.length)} hint={`Last ${days} days`} />
              </KpiGrid>

              <Panel bar title="The typical purchase" description="What each step takes: half of the purchases took less.">
                <Typical entries={entries} />
              </Panel>

              <Panel expandable title="Purchases" description="What each step took, in milliseconds. A time leads to the orders of its day." bodyClassName="pt-2">
                <Purchases entries={entries} />
              </Panel>
            </>
          )
        }}
      </QueryState>
    </>
  )
}
