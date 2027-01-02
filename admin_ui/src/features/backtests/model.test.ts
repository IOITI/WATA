import { describe, expect, it } from 'vitest'

import { FIELDS, listedRun, run, SUMMARY } from '@/test/backtests'

import {
  collapseAttempts,
  comparable,
  compareCurves,
  comparisonWarnings,
  curveDays,
  daysSentence,
  differingInputs,
  differingSettings,
  distribution,
  failureLine,
  favouriteAction,
  filterRuns,
  heldFor,
  localDay,
  progressSentence,
  randomSentence,
  randomVerdict,
  remakable,
  researchSentence,
  roomSentences,
  runFilterOf,
  ruleLabel,
  sampleWarning,
  signalFunnel,
  settingChanges,
  showValue,
  sourceLabel,
  tagOf,
  tagsInUse,
  tally,
} from './model'

describe('what a run is', () => {
  it('names its signals, asset and bars', () => {
    expect(sourceLabel(listedRun())).toBe('EMA cross v1 · Capital.com US100 · 1 min')
    expect(sourceLabel(listedRun({ source: { kind: 'journal', script: null, from_rule: null, signals: 40 } }))).toBe('Signals WATA received')
    expect(sourceLabel(listedRun({ source: { kind: 'ta_signals', script: null, from_rule: { id: 'a00000000001', name: 'Kernel VWAP' }, signals: 12 } })))
      .toBe('Signals Kernel VWAP raised · Capital.com US100 · 1 min')
  })

  it('says where it is while it runs', () => {
    expect(progressSentence(null)).toBe('Starting.')
    expect(progressSentence({ phase: 'signals', done: 0, total: 3, day: null })).toBe('Running the script over the days of the period.')
    expect(progressSentence({ phase: 'days', done: 1, total: 3, day: '2026-10-15' })).toBe('Trading the turbos: day 2 of 3 (2026-10-15).')
    // Past the last day, it does not count a day more than there are.
    expect(progressSentence({ phase: 'days', done: 3, total: 3, day: null })).toBe('Trading the turbos: day 3 of 3.')
    expect(progressSentence({ phase: 'report', done: 3, total: 3, day: null })).toBe('Writing what it found.')
  })

  it('names a refusal in words, and one it does not know by its key', () => {
    expect(ruleLabel('day_profit')).toBe('The day made enough')
    expect(ruleLabel('no_turbo_in_range')).toBe('No turbo in the price range')
    expect(ruleLabel('something_new')).toBe('something new')
    expect(ruleLabel(null)).toBe('-')
  })
})

describe('settings', () => {
  it('shows a value with its unit, but not a clock', () => {
    const stop = FIELDS.find((field) => field.name === 'stoploss_percent')
    const close = FIELDS.find((field) => field.name === 'close_position_time')
    expect(showValue(-12, stop)).toBe('-12%')
    expect(showValue('21:30', close)).toBe('21:30')
    expect(showValue(true)).toBe('On')
    expect(showValue(false)).toBe('Off')
    expect(showValue(null)).toBe('-')
  })

  it('lists what a run changed, beside the live value it had then', () => {
    expect(settingChanges({ stoploss_percent: -10, unknown_one: 3 }, { stoploss_percent: -15 }, FIELDS)).toEqual([
      { name: 'stoploss_percent', label: 'Stop-loss', before: '-15%', after: '-10%' },
      { name: 'unknown_one', label: 'unknown one', before: '-', after: '3' },
    ])
  })

  it('takes the field\'s value when the run kept no live value', () => {
    expect(settingChanges({ day_profit_target: 2 }, {}, FIELDS)[0].before).toBe('1.7%')
  })
})

describe('the curves', () => {
  it('gives the performance charts their days in percent or in money', () => {
    const percent = curveDays(SUMMARY.curve ?? [], 'percent', 10250)
    expect(percent.map((day) => [day.day_date, day.profit_loss, day.cumulative_profit_loss])).toEqual([
      ['2026-10-14', 1.72, 1.72],
      ['2026-10-15', 1.7, 3.45],
      ['2026-10-16', 1.7, 5.21],
    ])
    const money = curveDays(SUMMARY.curve ?? [], 'money', 10250)
    expect(money.map((day) => [day.profit_loss, Number(day.cumulative_profit_loss.toFixed(2))])).toEqual([
      [175.86, 175.86],
      [177.12, 352.98],
      [179.95, 532.93],
    ])
  })

  it('takes each day\'s number of trades from the run\'s days, and gives none that is not known', () => {
    const curve = SUMMARY.curve ?? []
    const tested = [{ day: '2026-10-14', trades: 3 }, { day: '2026-10-16', trades: 0 }]
    expect(curveDays(curve, 'money', 10250, tested).map((day) => day.trade_count)).toEqual([3, undefined, 0])
    expect(curveDays(curve, 'percent', 10250).map((day) => day.trade_count)).toEqual([undefined, undefined, undefined])
  })

  it('counts a tally, the most frequent first, with each one\'s share', () => {
    expect(tally({ market_hours: 51, day_profit: 59 })).toEqual([
      { name: 'day_profit', count: 59, share: 59 / 110 },
      { name: 'market_hours', count: 51, share: 51 / 110 },
    ])
    expect(tally(undefined)).toEqual([])
  })
})

describe('how far a run can be trusted', () => {
  it('warns of a small sample, and says nothing of a fair one', () => {
    expect(sampleWarning('too_few', 3, 3)).toBe('3 trades over 3 days: too few to conclude. Under 30 trades or 20 days, these figures describe those days and nothing else.')
    expect(sampleWarning('few', 1, 1)).toMatch(/^1 trade over 1 day: enough to see a direction/)
    expect(sampleWarning('fair', 300, 80)).toBeNull()
  })

  it('places a run among the random entries', () => {
    expect(randomVerdict(97)).toBe('above')
    expect(randomVerdict(95)).toBe('above')
    expect(randomVerdict(50)).toBe('inside')
    expect(randomVerdict(5)).toBe('below')
  })

  it('bins the random totals and marks the run\'s own, even beyond them all', () => {
    const bins = distribution([1, 2, 3, 4], 10, 3)
    // From 1 to 10 in three: 1 to 4, 4 to 7, 7 to 10.
    expect(bins.map((bin) => bin.count)).toEqual([3, 1, 0])
    expect(bins.map((bin) => bin.marked)).toEqual([false, false, true])
    expect(distribution([], 1)).toEqual([])
    expect(distribution([2, 2], 2)).toEqual([{ from: 1.5, to: 2.5, count: 2, marked: true }])
  })

  it('says what the random entries were', () => {
    expect(randomSentence(SUMMARY.against_random!)).toBe(
      'The same days traded 20 times with its 113 signals of entry put at random moments of the hours they came at, long or short by a coin, ' +
        'on the same turbos and under the same rules: half of them ended above +5.19%, 90 in 100 between −26.15% and +5.25%.',
    )
  })

  it('says where a stop and a target would have cut', () => {
    expect(roomSentences(SUMMARY.figures!)).toEqual([
      'Half of the winning trades never fell below −3.66%, nine in ten never below −5.79%: a stop tighter than that would have sold winners.',
    ])
    expect(roomSentences({ winners_lowest: null, losers_highest: { median: 2.1, tenth: 4 } })).toEqual([
      'Half of the losing trades had been above +2.10% before they lost, one in ten above +4.00%.',
    ])
  })

  it('says which days were traded and why the others were not', () => {
    expect(daysSentence(SUMMARY.days)).toBe('3 of the 3 days asked were traded.')
    expect(daysSentence({ asked: 5, tested: 2, by_status: { tested: 2, no_recorded_turbos: 2, closed: 1 } })).toBe(
      '2 of the 5 days asked were traded; 2 had no turbo recorded; 1 the market was closed.',
    )
  })
})

describe('times', () => {
  it('says how long a trade was held', () => {
    expect(heldFor(45)).toBe('45 s')
    expect(heldFor(966)).toBe('16 min')
    expect(heldFor(3 * 3600)).toBe('3.0 h')
  })

  it('gives the local day of a moment', () => {
    // Midnight past in Paris, the day before in UTC.
    expect(localDay('2026-10-13T22:30:00Z', 'Europe/Paris')).toBe('2026-10-14')
  })
})

describe('runs side by side', () => {
  const first = run({ id: '20261019-100000-aaaaaa', name: 'Stop 15' })
  const second = run({
    id: '20261019-110000-bbbbbb',
    name: 'Stop 10',
    settings: { settings: { ...first.settings.settings, stoploss_percent: -10, trailing_enabled: false }, changed: {}, live_before: {} },
  })

  it('keeps the finished runs among those ticked, four at most, oldest first', () => {
    const runs = [
      listedRun({ id: '20261019-120000-cccccc' }),
      listedRun({ id: '20261019-100000-aaaaaa' }),
      listedRun({ id: '20261019-110000-bbbbbb', status: { state: 'running' } }),
      listedRun({ id: '20261019-130000-dddddd', kind: 'sweep' }),
    ]
    const selected = new Set(runs.map((entry) => entry.id))
    expect(comparable(runs, selected).map((entry) => entry.id)).toEqual(['20261019-100000-aaaaaa', '20261019-120000-cccccc'])
  })

  it('lists the settings they did not share, with each one\'s value', () => {
    expect(differingSettings([first, second], FIELDS)).toEqual([
      { name: 'stoploss_percent', label: 'Stop-loss', values: ['-15%', '-10%'] },
      { name: 'trailing_enabled', label: 'Trailing stop', values: ['On', 'Off'] },
    ])
    expect(differingSettings([first, first], FIELDS)).toEqual([])
  })

  it('lists the inputs of their scripts they did not share; a replay of the journal has none', () => {
    const journal = run({ request: { ...first.request, source: { kind: 'journal', signals: 40, entries: 30 } } })
    expect(differingInputs([first, journal])).toEqual([{ name: 'in_0', label: 'Input: Fast length', values: ['12', '-'] }])
    expect(differingInputs([first, first])).toEqual([])
  })

  it('draws each run\'s days one applied on the other', () => {
    expect(compareCurves([first])).toEqual([
      {
        id: first.id,
        name: 'Stop 15',
        points: [
          { day: '2026-10-14', value: 1.72 },
          { day: '2026-10-15', value: 3.45 },
          { day: '2026-10-16', value: 5.21 },
        ],
      },
    ])
  })

  it('warns when they did not trade the same days or the same turbos', () => {
    expect(comparisonWarnings([first, second])).toEqual([])
    expect(comparisonWarnings([first, { ...second, to: '2026-10-20', indice: 'de40', stale: true }])).toEqual([
      'These runs did not cover the same days: part of what differs between them is the days.',
      'These runs traded the turbos of different indices.',
      'One of them was made by other code than this admin’s: it could come out otherwise today.',
    ])
  })
})

describe('the research files', () => {
  const status = {
    enabled: true, keep_days: 30, state: 'up_to_date' as const, exporting: null, days: 3, first: '2026-10-15', last: '2026-10-17',
    bytes: 42_000_000, error: null, location: 'research/days', limits: { keep_days: 365 },
  }

  it('says what is written and what is kept', () => {
    expect(researchSentence(status)).toBe(
      'Research files on: 3 days written (15 Oct 2026 to 17 Oct 2026), 42.0 MB; the last 30 are kept. Every finished day is written.',
    )
    expect(researchSentence({ ...status, state: 'waiting_for_close' })).toMatch(/wait for the market to close\.$/)
    expect(researchSentence({ ...status, state: 'exporting', exporting: '2026-10-18' })).toMatch(/Writing 18 Oct 2026\.$/)
    expect(researchSentence({ ...status, days: 0, first: null, last: null })).toMatch(/^Research files on: No day written yet;/)
  })

  it('says what switching them on does', () => {
    expect(researchSentence({ ...status, enabled: false, state: 'off' })).toMatch(/^Each finished day can be written as files/)
  })
})

describe('the list of runs', () => {
  const failed = (id: string, name: string) =>
    listedRun({ id, name, status: { state: 'failed', error: `Traceback\n  raise RunnerDown(...)\nThe backtest failed: stopped by the kernel (${id})` } })

  it('collapses the failed attempts of a request under the run that came after them', () => {
    // The server's list of 22 Oct, newest first: E7 E3 done after nine failed attempts, E7 E2 failed three times.
    const runs = [
      listedRun({ id: 'e3-done', name: 'E7 E3' }),
      ...Array.from({ length: 9 }, (_, index) => failed(`e3-${index}`, 'E7 E3')),
      failed('e2-c', 'E7 E2'),
      failed('e2-b', 'E7 E2'),
      failed('e2-a', 'E7 E2'),
      listedRun({ id: 'other', name: 'E6 C' }),
    ]
    const { shown, earlier } = collapseAttempts(runs)

    expect(shown.map((run) => run.id)).toEqual(['e3-done', 'e2-c', 'other'])
    expect(earlier.get('e3-done')).toHaveLength(9)
    expect(earlier.get('e2-c')?.map((run) => run.id)).toEqual(['e2-b', 'e2-a'])
    // Another period is another request.
    expect(collapseAttempts([listedRun({ id: 'a' }), failed('b', 'Smoke EMA cross')]).shown).toHaveLength(1)
    expect(collapseAttempts([listedRun({ id: 'a' }), { ...failed('b', 'Smoke EMA cross'), to: '2026-10-17' }]).shown).toHaveLength(2)
    expect(failureLine(failed('x', 'E7 E2'))).toBe('The backtest failed: stopped by the kernel (x)')
  })

  it('narrows the list as its address says, and ignores what it does not know', () => {
    const runs = [
      listedRun({ id: 'mine' }),
      listedRun({ id: 'claudes', made_by: 'claude', experiment: 'f59bc8', turbos: 'modelled', stale: true }),
      failed('broken', 'E7 E2'),
    ]
    const ids = (query: string) => filterRuns(runs, runFilterOf(new URLSearchParams(query))).map((run) => run.id)

    expect(ids('')).toEqual(['mine', 'claudes', 'broken'])
    expect(ids('by=claude')).toEqual(['claudes'])
    expect(ids('by=me&state=done')).toEqual(['mine'])
    expect(ids('state=failed')).toEqual(['broken'])
    expect(ids('experiment=f59bc8&turbos=modelled&code=older')).toEqual(['claudes'])
    expect(ids('state=nonsense&by=someone')).toEqual(['mine', 'claudes', 'broken'])
  })

  it('narrows the list to a tag, and to what the runs’ checks say together', () => {
    const runs = [
      listedRun({ id: 'kept', tags: ['ema', 'october'] }),
      listedRun({ id: 'other', tags: ['vwap'] }),
      listedRun({ id: 'untagged' }),
    ]
    const verdicts = new Map([['kept', 'pass' as const], ['other', 'fail' as const]])
    const ids = (query: string) => filterRuns(runs, runFilterOf(new URLSearchParams(query)), verdicts).map((run) => run.id)

    expect(ids('tag=october')).toEqual(['kept'])
    expect(ids('verdict=fail')).toEqual(['other'])
    expect(ids('verdict=pass&tag=vwap')).toEqual([])
    // A verdict it does not know narrows nothing; a run not judged has none.
    expect(ids('verdict=maybe')).toEqual(['kept', 'other', 'untagged'])
    expect(ids('verdict=open')).toEqual([])
    expect(tagsInUse(runs)).toEqual(['ema', 'october', 'vwap'])
  })

  it('narrows the list to the favourites, and says what the selection’s action does to them', () => {
    const runs = [listedRun({ id: 'kept', favourite: true }), listedRun({ id: 'other' }), listedRun({ id: 'off', favourite: false })]
    const ids = (query: string) => filterRuns(runs, runFilterOf(new URLSearchParams(query))).map((run) => run.id)

    expect(ids('favourite=yes')).toEqual(['kept'])
    expect(ids('favourite=no')).toEqual(['kept', 'other', 'off'])
    // In once one of them is not; out once all are.
    expect(favouriteAction(runs)).toEqual({ favourite: true, label: 'Add 3 to favourites' })
    expect(favouriteAction(runs.slice(0, 1))).toEqual({ favourite: false, label: 'Remove 1 from favourites' })
    expect(favouriteAction([]).favourite).toBe(true)
  })

  it('makes one tag of what is typed, without commas, within its length', () => {
    expect(tagOf('  late,  entries ', 24)).toBe('late entries')
    expect(tagOf(' , ', 24)).toBeUndefined()
    expect(tagOf('a very long tag indeed for a run', 10)).toBe('a very lon')
  })

  it('makes again only a finished run of older code, not yet made again, never a day on paper', () => {
    expect(remakable(listedRun({ stale: true }))).toBe(true)
    expect(remakable(listedRun({ stale: false }))).toBe(false)
    expect(remakable(listedRun({ stale: true, status: { state: 'failed' } }))).toBe(false)
    expect(remakable(listedRun({ stale: true, remade_by: '20261031-120000-aaaaaa' }))).toBe(false)
    expect(remakable(listedRun({ stale: true, paper: { rule: 'a00000000001', day: '2026-10-20' } }))).toBe(false)
  })

  it('folds a run made again under the run that did, and a remake that failed under the run it was to make again', () => {
    const runs = [
      listedRun({ id: 'new', remade_from: 'old' }),
      listedRun({ id: 'failed-remake', remade_from: 'kept', status: { state: 'failed', error: 'No bar recorded' } }),
      listedRun({ id: 'old', remade_by: 'new', stale: true }),
      listedRun({ id: 'kept', name: 'Another', stale: true }),
      // Made again by a run removed since: in the list again.
      listedRun({ id: 'orphan', name: 'Orphan', remade_by: '20261031-000000-gone00', stale: true }),
    ]
    const { shown, earlier, before } = collapseAttempts(runs)

    expect(shown.map((run) => run.id)).toEqual(['new', 'kept', 'orphan'])
    expect(before.get('new')?.map((run) => run.id)).toEqual(['old'])
    expect(earlier.get('kept')?.map((run) => run.id)).toEqual(['failed-remake'])
  })
})

describe('where a run’s entry signals went', () => {
  it('follows them from the signal to the win, each drop named', () => {
    const summary = {
      ...SUMMARY,
      signals: { ...SUMMARY.signals!, by_fate: { refused: 110, unpriced: 4, failed: 1, executed: 3, closed: 2, ignored: 3 } },
    }

    expect(signalFunnel(summary)).toEqual([
      { label: 'Entry signals', value: 118, dropLabel: 'refused by a rule' },
      { label: 'Passed the rules', value: 8, dropLabel: 'no recorded turbo' },
      { label: 'Had a recorded turbo', value: 4, dropLabel: 'failed to buy' },
      { label: 'Bought', value: 3, dropLabel: 'did not win' },
      { label: 'Won', value: 3 },
    ])
  })

  it('counts the won from the share, exactly', () => {
    const summary = { ...SUMMARY, figures: { ...SUMMARY.figures!, trades: 7, win_rate: 42.9 } }

    expect(signalFunnel(summary)?.at(-1)).toEqual({ label: 'Won', value: 3 })
  })

  it('stops at the bought without trades, and is nothing without entries or tallies', () => {
    expect(signalFunnel({ ...SUMMARY, figures: { ...SUMMARY.figures!, trades: 0, win_rate: null } })?.at(-1)).toEqual({ label: 'Bought', value: 3 })
    expect(signalFunnel({ ...SUMMARY, signals: { ...SUMMARY.signals!, by_fate: { closed: 2, ignored: 1 } } })).toBeNull()
    expect(signalFunnel({ ...SUMMARY, signals: undefined })).toBeNull()
  })
})
