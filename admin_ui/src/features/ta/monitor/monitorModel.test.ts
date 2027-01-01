import { describe, expect, it } from 'vitest'

import type { BacktestPaper, TaEngine, TaMonitorStep } from '@/lib/types'
import { monitorRule, NOW } from '@/test/monitor'
import { readIn2026 } from '@/test/readIn2026'

import {
  addressParams,
  axisClock,
  axisTicks,
  barLength,
  bucketTitle,
  checkHref,
  checksLabel,
  coarserCounts,
  continuedLabel,
  dayIn,
  differedLabel,
  engineRunsOn,
  engineSaid,
  filledBuckets,
  limitInView,
  limitText,
  marksLegend,
  memoryLines,
  monitorHref,
  periodLabel,
  readAddress,
  recordingLine,
  resultRows,
  ruleName,
  stepShares,
  tilesOf,
  toneOf,
  wholeNowLabel,
  zoneOffset,
} from './monitorModel'

readIn2026()

describe('the address of the Engine monitor', () => {
  it('reads a period and a rule, and takes the defaults for what it leaves out or says wrong', () => {
    expect(readAddress(new URLSearchParams('hours=6&rule=0123456789ab'))).toEqual({ hours: 6, rule: '0123456789ab' })
    expect(readAddress(new URLSearchParams('hours=-3&rule=../x'))).toEqual({ hours: 24, rule: null })
    expect(readAddress(new URLSearchParams(''))).toEqual({ hours: 24, rule: null })
  })

  it('leaves the defaults out of the links it makes, so that the menu’s is the plain one', () => {
    expect(monitorHref({})).toBe('/ta/monitor')
    expect(monitorHref({ hours: 24, rule: null })).toBe('/ta/monitor')
    expect(monitorHref({ hours: 6, rule: '0123456789ab' })).toBe('/ta/monitor?hours=6&rule=0123456789ab')
    expect(addressParams({ rule: '0123456789ab' })).toEqual({ rule: '0123456789ab' })
  })

  it('names its periods, and its limits in whole seconds', () => {
    expect([1, 6, 24, 72, 168, 240, 720].map(periodLabel)).toEqual(['1 h', '6 h', '24 h', '3 days', '7 days', '10 days', '30 days'])
    expect([500, 10_000, 30_000, 60_000, 90_000].map(limitText)).toEqual(['500 ms', '10 s', '30 s', '1 min', '1 min 30 s'])
  })
})

describe('the engine in a sentence', () => {
  const engine = (figures: Record<string, unknown>): TaEngine => ({
    enabled: true, status: 'ok', detail: '', rules: {},
    engine: { updated_at: '2026-12-17T16:42:05Z', started_at: '2026-12-17T13:42:00Z', version: '1.0.0', state: 'ok', detail: null, figures },
  })
  const until = Date.parse('2026-12-17T16:15:00Z') / 1000

  it('says the rules it runs, by mode, and how far', () => {
    const said = (live: number, shadow: number) => engineSaid(engine({ live, shadow, covered_until: until }), 'Europe/Paris')
    expect(said(1, 2)).toBe('The TA engine runs 1 live rule and 2 in shadow, on bars up to 17 Dec, 17:15.')
    expect(said(2, 0)).toBe('The TA engine runs 2 live rules, on bars up to 17 Dec, 17:15.')
    expect(said(0, 1)).toBe('The TA engine runs 1 rule in shadow, on bars up to 17 Dec, 17:15.')
    expect(said(0, 0)).toBe('The TA engine runs no rule.')
    expect(engineSaid(engine({ live: 1 }), 'Europe/Paris')).toBe('The TA engine runs 1 live rule.')
  })

  it('says what it runs on, and since when', () => {
    expect(engineRunsOn(engine({ runner: { pinets: '0.13.1', node: 'v24.21.0' } }), 'Europe/Paris'))
      .toBe('PineTS 0.13.1 on Node v24.21.0, started 17 Dec, 14:42.')
    expect(engineRunsOn(engine({}), 'Europe/Paris')).toBe('Started 17 Dec, 14:42.')
    expect(engineRunsOn({ ...engine({}), engine: null }, 'Europe/Paris')).toBeNull()
  })
})

describe('a figure against its limit', () => {
  it('is within the share a check fails past, past it, or past the limit itself', () => {
    expect([toneOf(10, 100, 0.5), toneOf(50, 100, 0.5), toneOf(51, 100, 0.5), toneOf(100, 100, 0.5)]).toEqual([
      'success', 'success', 'warning', 'danger',
    ])
    expect([toneOf(null, 100, 0.5), toneOf(10, null, 0.5)]).toEqual(['neutral', 'neutral'])
  })
})

describe('the tiles of the last minutes', () => {
  it('say each figure beside the limit a signal is lost past', () => {
    const tiles = tilesOf(NOW)

    expect(tiles.map((tile) => [tile.key, tile.value, tile.tone])).toEqual([
      ['delay', '1.6 s', 'success'],
      ['run', '312 ms', 'success'],
      ['tick', '820 ms', 'success'],
      ['feed', '12.5 s', 'success'],
      ['memory', '522 MB', 'success'],
    ])
    expect(tiles[0].hint).toBe('The slowest of 15 min; a signal is refused past 1 min')
    expect(tiles[1].hint).toBe('EMA cross, on the live runner; its limit 30 s')
    expect(tiles[3].hint).toBe('13.4 s at most in 15 min; nothing is sent past 1 min 30 s')
    expect(tiles[4].hint).toBe("Of the container's 1,024 MB; the runners hold 214 and 150 MB")
    expect(tiles[4].scale).toEqual(['0', '1,024 MB'])
  })

  it('say what cannot be known off the server, or without a live rule', () => {
    const tiles = tilesOf({
      ...NOW,
      last_tick: { ...NOW.last_tick!, memory_used_mb: null, memory_limit_mb: null, live_rss_mb: null, shadow_rss_mb: null },
      window: { ...NOW.window, live_delay_max_ms: null, memory_limit_mb: null },
      slowest_run: null,
    })

    expect(tiles.map((tile) => [tile.key, tile.value, tile.ratio])).toEqual([
      ['delay', '—', null],
      ['run', '—', null],
      ['tick', '820 ms', 0.082],
      ['feed', '12.5 s', 13_400 / 90_000],
      ['memory', '—', null],
    ])
    expect(tiles[4].hint).toBe('Read on the server alone (Linux, cgroup v2)')
  })

  it('lead from each check to the part of the page that says more', () => {
    expect(['sent', 'age', 'runs', 'ticks', 'feed', 'memory', 'other'].map((id) => checkHref({ id }))).toEqual([
      '#delivery', '#charts', '#rules', '#charts', '#charts', '#charts', null,
    ])
  })
})

describe('how the engine keeps its measures', () => {
  it('says since when, its last write, and the days kept from its next start when they changed', () => {
    expect(recordingLine(NOW.recording, 'Europe/Paris')).toEqual({
      text: 'Kept 7 days, since 15 Oct, 10:00, last written 22 Oct, 11:59:57.',
      warning: null,
    })
    expect(recordingLine({ ...NOW.recording, configured_days: 14, since: null, written_at: null }, 'Europe/Paris').text).toBe(
      "Measures are kept 7 days (14 days from the engine's next start): none yet.",
    )
  })

  it('warns of the measures that could not be written', () => {
    expect(recordingLine({ ...NOW.recording, dropped: 3, error: 'ConnectionError: refused' }, 'Europe/Paris').warning).toBe(
      '3 ticks of measures could not be written since the engine started: ConnectionError: refused',
    )
  })
})

describe('the charts', () => {
  it('give every bar of time of the period, those without figures as gaps', () => {
    const points = [{ t: 600, value: 1 }, { t: 1800, value: 3 }]
    const filled = filledBuckets(points, new Date(0).toISOString(), new Date(2400_000).toISOString(), 600, (t) => ({ t, value: null as number | null }))

    expect(filled).toEqual([{ t: 0, value: null }, { t: 600, value: 1 }, { t: 1200, value: null }, { t: 1800, value: 3 }, { t: 2400, value: null }])
  })

  it('draw a limit once the figures come near it, never one that would flatten them', () => {
    expect(limitInView([1600, 2100, null], 60_000)).toBeNull()
    expect(limitInView([1600, 16_000], 60_000)).toBe(60_000)
  })

  it('draw the memory that was read: none off Linux, no shadow runner without shadow rules', () => {
    expect(memoryLines([{ memory_used_mb: 500, live_rss_mb: 200, shadow_rss_mb: null, engine_rss_mb: 90 }]).map((line) => line.label)).toEqual([
      'Container', 'Live runner', 'Engine',
    ])
    expect(memoryLines([{ memory_used_mb: null }])).toEqual([])
  })

  it('mark the time axis at round moments of the trading time zone', () => {
    const at = (iso: string) => Date.parse(iso) / 1000

    expect(zoneOffset(at('2026-10-22T12:00:00Z'), 'Europe/Paris')).toBe(7200)
    expect(zoneOffset(at('2026-11-02T12:00:00Z'), 'Europe/Paris')).toBe(3600)
    // A day: every three hours of Paris, from the first after the period's start.
    expect(axisTicks('2026-10-21T10:00:00Z', '2026-10-22T10:00:00Z', 24, 'Europe/Paris').slice(0, 3)).toEqual([
      at('2026-10-21T10:00:00Z'), at('2026-10-21T13:00:00Z'), at('2026-10-21T16:00:00Z'),
    ])
    // A week: each midnight of Paris, 22:00 UTC in its summer time.
    expect(axisTicks('2026-10-15T10:00:00Z', '2026-10-22T10:00:00Z', 168, 'Europe/Paris')).toEqual([
      at('2026-10-15T22:00:00Z'), at('2026-10-16T22:00:00Z'), at('2026-10-17T22:00:00Z'), at('2026-10-18T22:00:00Z'),
      at('2026-10-19T22:00:00Z'), at('2026-10-20T22:00:00Z'), at('2026-10-21T22:00:00Z'),
    ])
  })

  it('count in bars long enough to be seen, 50 at most, from round moments', () => {
    const start = Date.parse('2026-10-21T10:00:00Z') / 1000
    // A day and the bar before it, as a period of 24 hours gives them.
    const points = Array.from({ length: 145 }, (_, index) => ({ t: start + index * 600, sent: index === 4 ? 1 : 0, shadow: 1 }))

    const counts = coarserCounts(points, ['sent', 'shadow'] as const, 600, 'Europe/Paris')

    // A day in bars of ten minutes becomes 49 of half an hour, each the sum of its three.
    expect([counts.bucket, counts.points.length]).toEqual([1800, 49])
    expect([60, 600, 1800, 3600, 21_600, 86_400, 172_800].map(barLength)).toEqual(['1 min', '10 min', '30 min', '1 h', '6 h', '1 day', '2 days'])
    expect(counts.points[0]).toEqual({ t: start, sent: 0, shadow: 3 })
    expect(counts.points[1]).toEqual({ t: start + 1800, sent: 1, shadow: 3 })
    expect(coarserCounts([], ['sent'] as const, 600, 'Europe/Paris')).toEqual({ bucket: 600, points: [] })
  })

  it('say a bar of time in the trading time zone', () => {
    const t = Date.parse('2026-10-22T12:00:00Z') / 1000

    expect(axisClock(24, 'Europe/Paris')(t)).toBe('14:00')
    expect(axisClock(168, 'Europe/Paris')(t)).toBe('Thu 14:00')
    expect(bucketTitle(600, 'Europe/Paris')(t)).toBe('Thu 22 Oct, 14:00 to 14:10')
    expect(dayIn('2026-10-21T22:30:00Z', 'Europe/Paris')).toBe('2026-10-22')
  })
})

describe('the delivery and the results', () => {
  it('draw each step beside the longest, the totals apart', () => {
    const step = (key: string, p50: number | null, total = false): TaMonitorStep => ({
      step: key, label: key, total, signals: 3, p50, p95: p50, max: p50,
    })

    const shares = stepShares([step('close_to_tick', 1500), step('run', 375), step('order_to_saxo', null), step('close_to_sent', 2000, true)])

    expect(Object.fromEntries(shares)).toEqual({ close_to_tick: 1, run: 0.25 })
  })

  it('set the positions of a live rule beside the days on paper of a shadow one, from the period’s first day', () => {
    const paper: BacktestPaper = {
      rules: {
        bbbbbbbbbbbb: {
          days: [
            { day: '2026-10-21', run_id: '20261022-010000-aaaaaa', state: 'done', day_percent: 0.4, trades: 2 },
            { day: '2026-10-20', run_id: '20261021-010000-bbbbbb', state: 'done', day_percent: -0.1, trades: 1 },
            { day: '2026-10-14', run_id: '20261015-010000-cccccc', state: 'done', day_percent: 3, trades: 4 },
          ],
          reference: null,
        },
      },
    }
    const rules = [monitorRule(), monitorRule({ rule_id: 'bbbbbbbbbbbb', name: 'Claude · cross', mode: 'shadow', made_by: 'claude' }), monitorRule({ rule_id: 'cccccccccccc' })]
    const results = [{ rule_id: 'aaaaaaaaaaaa', positions: 3, open: 1, won: 1, lost: 1, profit_loss: 12.46, average_percent: 0.812 }]

    const rows = resultRows(rules, results, paper, '2026-10-19T22:00:00Z', 'Europe/Paris')

    expect(rows.map((row) => [row.rule_id, row.live?.positions ?? null, row.paper])).toEqual([
      ['aaaaaaaaaaaa', 3, null],
      ['bbbbbbbbbbbb', null, { days: 2, total: 0.30000000000000004, last: { day: '2026-10-21', percent: 0.4, run_id: '20261022-010000-aaaaaa' } }],
    ])
    expect(ruleName({ name: null, rule_id: 'cccccccccccc' })).toBe('A rule no longer there (cccccccccccc)')
  })
})

describe('how a rule\'s new bars were run', () => {
  it('says whether they continued its run, and how its checks against a whole run went', () => {
    expect([continuedLabel(monitorRule()), checksLabel(monitorRule())]).toEqual(['all continued', '144 checks against a whole run, 2.9 s at most'])
    expect([continuedLabel(monitorRule({ continued: 920 })), checksLabel(monitorRule({ checks: 1, check_ms_max: null }))]).toEqual([
      '920 continued', '1 check against a whole run',
    ])
    expect(checksLabel(monitorRule({ checks: 0 }))).toBe('Not checked against a whole run yet')
    expect([continuedLabel(monitorRule({ continued: 0, checks: 0 })), checksLabel(monitorRule({ continued: 0, checks: 0 }))]).toEqual([
      'each a whole run', null,
    ])
    expect(continuedLabel(monitorRule({ runs: 0, continued: 0 }))).toBeNull()
  })

  it('says what a whole run gave otherwise, the last time', () => {
    const difference = 'plot "plot_0" at 2026-10-22T09:12:30Z: 1.5 continued, 1.25 whole'

    expect(differedLabel(monitorRule())).toBeNull()
    expect(differedLabel(monitorRule({ differed: 1, last_difference: difference }))).toEqual({
      summary: 'A whole run gave otherwise once', detail: `The last time: ${difference}. Each new bar runs it whole since.`,
    })
    expect(differedLabel(monitorRule({ differed: 2, last_difference: null }))).toEqual({
      summary: 'A whole run gave otherwise 2 times', detail: 'Each new bar runs it whole since.',
    })
  })

  it('says since when each new bar runs it whole once its run was let go, and the heap that would hold it', () => {
    const why = "the runner's heap would be 72 % full at its next check, past the 60 % it may be at holding runs"
    const heap = monitorRule({
      whole: {
        since: '2026-11-03T16:52:51+00:00', why, cause: 'heap', runner: 'shadow',
        setting: { path: 'trade.config.ta_engine.shadow_runner_memory_mb', mb: 256 },
      },
    })

    expect(wholeNowLabel(heap, 'Europe/Paris')).toEqual({
      summary: "Each new bar runs it whole since 03 Nov, 17:52 (its runner's heap)",
      detail: "The runner's heap would be 72 % full at its next check, past the 60 % it may be at holding runs. Each new bar is a run "
        + 'over all its bars, slower as they grow, until the daily restart. A larger heap for its runner holds its run: '
        + "trade.config.ta_engine.shadow_runner_memory_mb, 256 MB now in the configuration, read at the engine's start.",
    })
    const differed = monitorRule({ whole: { since: '2026-11-03T16:52:51+00:00', why: null, cause: 'differed', runner: 'live', setting: null } })
    expect(wholeNowLabel(differed, 'UTC')).toEqual({
      summary: 'Each new bar runs it whole since 03 Nov, 16:52 (a whole run gave otherwise)',
      detail: 'Each new bar is a run over all its bars, slower as they grow, until the daily restart.',
    })
    expect([
      marksLegend([]), marksLegend([{ kind: 'daily_restart' }]), marksLegend([{ kind: 'run_whole' }]),
      marksLegend([{ kind: 'runner_started' }, { kind: 'run_whole' }]),
    ]).toEqual([undefined, 'Restarts', 'Rules run whole', 'Restarts, rules run whole'])
    // Continued, or an older server's answer.
    expect([wholeNowLabel(monitorRule({ whole: null }), 'UTC'), wholeNowLabel(monitorRule(), 'UTC')]).toEqual([null, null])
  })
})
