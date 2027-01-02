// What the editor's test found, under the editor across the page: the day drawn
// with the script's plots and alerts, played again if asked, every alert of the
// day (read with its bar, by either of them; a click brings it into view), the
// plots' last values and what PineTS warned of. Its place while it runs, too.

import { ChartGroup, Columns, formatDay, LiveListItem, Panel, Playback, ProgressBar, Section } from 'ioiti-ui'
import { CandlestickChart } from 'ioiti-ui/candles'
import { useMemo, useState } from 'react'

import { dayIn } from '../data/wataBars'
import { tickerText } from '../engine/tickers'
import { alertFocus, testChart } from './testChart'
import type { TestDone } from './TestPanel'

function formatValue(value: number | boolean | string | null): string {
  if (value === null) return 'na'
  if (typeof value === 'number') return Number.isInteger(value) ? String(value) : value.toFixed(4)
  return String(value)
}

const nameOf = (scriptName: string) => `Test of ${scriptName || 'the script'}`

/** The test at work, where what it finds will be. */
export function TestRunning({ scriptName }: { scriptName: string }) {
  return (
    <Panel title={nameOf(scriptName)}>
      <ProgressBar label="Running the script on the bars of the day" />
    </Panel>
  )
}

export function TestResult({ run, scriptName, timeZone }: { run: TestDone; scriptName: string; timeZone: string }) {
  const response = run.response
  const chart = useMemo(
    () =>
      testChart(
        { candles: run.candles, plots: response.plots, alerts: response.alerts, day: run.day, ranged: run.ticker.rangeTicks !== null },
        (ms) => dayIn(ms, timeZone),
      ),
    [run, response, timeZone],
  )
  const [focus, setFocus] = useState<{ from: number; to: number } | null>(null)
  // Where its day is paused: another result is shown whole, wherever the one before it was.
  const [paused, setPaused] = useState<{ run: TestDone; at: number | null }>({ run, at: null })
  const alertsOfDay = response.alerts.filter((alert) => dayIn(alert.time, timeZone) === run.day)
  const timeOf = (ms: number) =>
    new Intl.DateTimeFormat('en-GB', { timeZone, hour: '2-digit', minute: '2-digit', second: '2-digit' }).format(ms)
  const marked = new Map(chart.markers.map((marker) => [marker.id, marker.t]))
  const [first, last] = [chart.candles[0], chart.candles.at(-1)]

  return (
    <Panel
      expandable
      title={nameOf(scriptName)}
      description={`${tickerText(run.ticker)} on ${formatDay(run.day)}: ${response.bars} bars run in ${response.milliseconds} ms, warmed up on the day before.`}
    >
      <ChartGroup className="flex flex-col gap-4 text-xs" data-testid="test-result">
        {chart.candles.length > 0 && (
          <div className="flex flex-col gap-1.5">
            {first && last && last.t > first.t && (
              <Playback
                aria-label="The day, played again"
                from={first.t}
                to={last.t}
                timeZone={timeZone}
                value={paused.run === run ? paused.at : null}
                onChange={(moment) => setPaused({ run, at: moment })}
              />
            )}
            <CandlestickChart
              data={chart.candles}
              timeZone={timeZone}
              decimals={chart.decimals}
              markers={chart.markers}
              lines={chart.lines}
              view={`${tickerText(run.ticker)}|${run.timeframe}|${run.day}|${response.bars}`}
              focus={focus}
              height={416}
              aria-label={`${tickerText(run.ticker)} on ${formatDay(run.day)}, with the script's plots and its alerts`}
            />
            {chart.apart.length > 0 && <p className="text-muted-foreground">Not drawn over the prices: {chart.apart.join(', ')}.</p>}
          </div>
        )}

        <Columns density="compact">
          <div className="min-w-0">
            <Section title={`Alerts on ${formatDay(run.day)} (${alertsOfDay.length})`}>
              {alertsOfDay.length === 0 ? (
                <p className="text-muted-foreground">None.</p>
              ) : (
                <ul className="max-h-72 divide-y divide-border overflow-auto rounded-lg border border-border">
                  {alertsOfDay.map((alert, index) => {
                    const at = marked.get(`alert-${response.alerts.indexOf(alert)}`)
                    return (
                      // Its bar's own moment, which the chart has.
                      <LiveListItem key={`${alert.time}:${index}`} moment={at} className="py-0 [--mark-reach:0px]">
                        <button
                          type="button"
                          className="flex w-full flex-col gap-0.5 px-2 py-1.5 text-left hover:bg-surface-hover disabled:cursor-default"
                          disabled={at === undefined}
                          title={at === undefined ? undefined : 'Show it on the chart'}
                          onClick={() => at !== undefined && setFocus(alertFocus(chart, at))}
                        >
                          <span>
                            <span className="font-mono">{timeOf(alert.time)}</span> {alert.title ?? alert.type}
                          </span>
                          {alert.message && <span className="break-all font-mono text-muted-foreground">{alert.message}</span>}
                        </button>
                      </LiveListItem>
                    )
                  })}
                </ul>
              )}
            </Section>
          </div>
          <div className="min-w-0">
            <Section title="Last values">
              <table className="w-full">
                <tbody>
                  {response.plots
                    .filter((plot) => !plot.title.startsWith('__'))
                    .map((plot) => (
                      <tr key={plot.title} className="border-b border-border/60 last:border-0">
                        <td className="py-1 pr-2">{plot.title}</td>
                        <td className="py-1 text-right font-mono">{formatValue(plot.last)}</td>
                      </tr>
                    ))}
                </tbody>
              </table>
            </Section>
          </div>
        </Columns>

        {response.warnings.length > 0 && (
          <Section title={<span className="text-warning">Warnings</span>}>
            <ul className="list-disc pl-4">
              {response.warnings.slice(0, 10).map((warning, index) => (
                <li key={index}>
                  Bar {warning.bar}: {warning.message}
                </li>
              ))}
            </ul>
          </Section>
        )}
      </ChartGroup>
    </Panel>
  )
}
