import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, ButtonLink, ErrorText, FilterBar, ItemList, Panel, QueryState, TextLink } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'

import { ExperimentDialog } from '@/features/failures/ExperimentDialog'
import { api } from '@/lib/api'
import type { BacktestRun, BacktestValue, OwnRule, RunTwins } from '@/lib/types'

import { isActive } from './model'
import { StateBadge } from './parts'
import { RunPeekLink } from './RunPeek'
import { TwinDialog } from './TwinDialog'
import { offerLabel, twinExperiment, twinPath, twinSaid, twinTitle } from './twins'

const EVERY_MS = 5_000

function Twins({ found, runId }: { found: RunTwins; runId: string }) {
  if (found.twins.length === 0) return null
  return (
    <ItemList aria-label="Its twins">
      {found.twins.map((twin) => (
        <div key={twin.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2.5">
          <div className="min-w-0 flex-1 basis-64">
            <p className="flex flex-wrap items-center gap-2 text-sm">
              <RunPeekLink id={twin.id} className="font-medium underline-offset-4 hover:underline">
                {twin.switched ? twinTitle(twin.switched) : twin.name}
              </RunPeekLink>
              {twin.status.state !== 'done' && <StateBadge status={twin.status} />}
            </p>
            <p className="text-xs text-muted-foreground">{twinSaid(twin) || 'Nothing else changed.'}</p>
          </div>
          {twin.status.state === 'done' && (
            <ButtonLink href={twinPath(runId, twin.id)} size="sm" variant="outline">Side by side</ButtonLink>
          )}
        </div>
      ))}
    </ItemList>
  )
}

/** What may be asked: not the rule taken off a run that was made by putting it on, since the run it was made from is that one. */
function offered({ rules, of }: RunTwins, switched?: BacktestRun['switched']) {
  return rules.filter((one) => !(of && one.on && switched?.as === 'on' && switched.rule === one.rule))
}

/** A run with and without a rule of its own: its twins, each a run set beside this one, and what may be asked. */
export function TwinsPanel({ run }: { run: BacktestRun }) {
  const client = useQueryClient()
  const [opening, setOpening] = useState<{ rule: OwnRule; experiment: boolean } | null>(null)
  const [opened, setOpened] = useState<string | null>(null)
  const query = useQuery({
    queryKey: ['run-twins', run.id],
    queryFn: () => api.runTwins(run.id),
    refetchInterval: ({ state }) => (state.data?.twins.some((twin) => isActive(twin.status.state)) ? EVERY_MS : false),
  })
  const harsher = useAction({
    mutationFn: () => api.askTwin(run.id, { rule: 'limit', changes: { limit_paid: 'limit' }, experiment: null }),
    invalidates: [['run-twins', run.id], ['backtests']],
    failure: 'inline',
  })
  const offer = query.data?.rules.find((one) => one.rule === opening?.rule)
  const close = () => {
    setOpening(null)
    setOpened(null)
  }
  return (
    <Panel
      title="With and without"
      description="Two rules that a backtest can trade by and WATA does not: a first part of a position sold early, and entries bought at a limit. Its twin is this run made again with one of them, or without the one it has: read side by side, trade by trade."
    >
      <QueryState query={query}>
        {(found) => (
          <div className="flex flex-col gap-3">
            {found.of && run.switched && (
              <p className="text-sm">
                {twinTitle(run.switched)}: the twin of{' '}
                <RunPeekLink id={found.of.id} className="font-medium underline-offset-4 hover:underline">{found.of.name}</RunPeekLink>.{' '}
                <TextLink href={twinPath(found.of.id, run.id)}>Read them side by side</TextLink>
              </p>
            )}
            <Twins found={found} runId={run.id} />
            <FilterBar>
              {offered(found, run.switched).map((one) => (
                <Button key={one.rule} size="sm" variant="outline" onClick={() => setOpening({ rule: one.rule, experiment: false })}>
                  {offerLabel(one)}
                </Button>
              ))}
              {found.rules.some((one) => one.harsher) && (
                <Button size="sm" variant="outline" pending={harsher.isPending} onClick={() => harsher.mutate()}>
                  Pay every fill at the limit
                </Button>
              )}
            </FilterBar>
            {found.rules.some((one) => one.harsher) && (
              <p className="text-xs text-muted-foreground">Paid at the limit is the harsher case of the same rule: it chooses nothing, so it counts as no try.</p>
            )}
            <ErrorText error={harsher.error} />
          </div>
        )}
      </QueryState>
      {opening && !opening.experiment && offer && (
        <TwinDialog
          runId={run.id}
          offer={offer}
          settings={run.settings.settings as Record<string, BacktestValue>}
          held={query.data?.experiment ?? null}
          experiment={opened}
          onAsked={close}
          onClose={close}
          onExperiment={() => setOpening({ rule: offer.rule, experiment: true })}
        />
      )}
      {opening?.experiment && (
        <ExperimentDialog
          title={opening.rule === 'two_parts' ? 'An experiment on exits in two parts' : 'An experiment on entries with a limit'}
          initial={twinExperiment(opening.rule, run.name)}
          onOpened={setOpened}
          onClose={() => {
            void client.invalidateQueries({ queryKey: ['experiments'] })
            setOpening({ rule: opening.rule, experiment: false })
          }}
        />
      )}
    </Panel>
  )
}
