import { useQuery } from '@tanstack/react-query'
import { formatDay, Panel, QueryState, SignedValue, Table, TableBody, TableCell, TableHead, TableHeaderCell, TableRow } from 'ioiti-ui'
import { useId, useState } from 'react'
import { Link } from 'react-router'

import { paperReportHref, reportLine } from '@/features/backtests/paperModel'
import { MoreDays, NEWEST_DAYS } from '@/features/backtests/PaperParts'
import { OlderCodeBadge } from '@/features/backtests/parts'
import { api } from '@/lib/api'
import type { LivePaperDay } from '@/lib/types'

import { paperState, referenceText } from './livePaper'

function Result({ value, word }: { value: number | null; word?: string | null }) {
  if (word) return <span className="text-muted-foreground">{word}</span>
  if (value === null) return <span className="text-muted-foreground">—</span>
  return <SignedValue value={value} kind="percent" />
}

/**
 * The signals WATA received, traded on paper each finished day under the live settings, beside the real day:
 * while entries are paused, the days the trader would have had. Edge Watch judges them trade by trade, and where its
 * panel stands beside this one, the reference is its to say (`withReference`).
 */
export function LivePaperPanel({ enabled, withReference = true }: { enabled: boolean; withReference?: boolean }) {
  const query = useQuery({ queryKey: ['live-paper'], queryFn: api.livePaper, enabled, staleTime: 60_000 })
  const id = useId()
  const [all, setAll] = useState(false)
  if (!enabled) return null

  return (
    <Panel
      title="Paper days of the signals received"
      description="Each finished weekday, the signals WATA received replayed under the live settings, beside what WATA really made."
      bodyClassName="pt-2"
    >
      <QueryState query={query}>
        {(live) => (
          <div className="space-y-3">
            {withReference && <p className="text-xs text-muted-foreground">{referenceText(live.reference)}</p>}
            {live.report && (
              <p className="text-xs">
                Their report:{' '}
                <Link className="font-medium underline-offset-2 hover:underline" to={paperReportHref('live')}>
                  {reportLine(live.report)}
                </Link>
                , every trade on paper beside WATA’s real one.
              </p>
            )}
            {live.days.some((day) => day.on_account) && (
              <p className="text-xs text-muted-foreground">
                On the days marked “on the account”, orders were sized to the day’s loss: both results are what the account did, not each trade as the whole
                stake.
              </p>
            )}
            {live.days.length === 0 ? (
              <p className="py-6 text-center text-sm text-muted-foreground">No paper day yet: the first come once the market is closed.</p>
            ) : (
              <div>
                <Table id={id} density="compact">
                  <TableHead>
                    <TableRow>
                      <TableHeaderCell>Day</TableHeaderCell>
                      <TableHeaderCell numeric>Real</TableHeaderCell>
                      <TableHeaderCell numeric>On paper</TableHeaderCell>
                      <TableHeaderCell numeric>Trades on paper</TableHeaderCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {(all ? live.days : live.days.slice(0, NEWEST_DAYS)).map((day: LivePaperDay) => (
                      <TableRow key={day.day}>
                        <TableCell className="font-medium">
                          <span className="inline-flex items-center gap-2">
                            {day.paper_run_id ? (
                              <Link className="underline-offset-2 hover:underline" to={`/backtests/${day.paper_run_id}`}>
                                {formatDay(day.day)}
                              </Link>
                            ) : (
                              formatDay(day.day)
                            )}
                            {day.on_account && <span className="text-xs font-normal text-muted-foreground">on the account</span>}
                            {/* The signals received are traded on paper whatever the rules: made again. */}
                            {day.paper_stale && <OlderCodeBadge madeWith={day.paper_made_with} madeAgain />}
                          </span>
                        </TableCell>
                        <TableCell className="text-right">
                          <Result value={day.real_percent} />
                        </TableCell>
                        <TableCell className="text-right">
                          <Result value={day.paper_percent} word={paperState(day)} />
                        </TableCell>
                        <TableCell numeric>{day.paper_trades ?? '—'}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
                <MoreDays id={id} shown={all ? live.days.length : Math.min(NEWEST_DAYS, live.days.length)} total={live.days.length} all={all} onAll={setAll} />
              </div>
            )}
          </div>
        )}
      </QueryState>
    </Panel>
  )
}
