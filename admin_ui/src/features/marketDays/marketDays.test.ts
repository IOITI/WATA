import { describe, expect, it } from 'vitest'

import {
  cell,
  early,
  FEATURES,
  marketDay,
  marketDayAlike,
  marketDayToday,
  MATRIX,
  NIGHTLY,
  OTHER,
  PAPER,
  REAL,
  RULE,
  session,
  SESSIONS,
  skill,
  TREND_UP,
  twin,
} from '@/test/marketDays'

import {
  bestMark,
  DIMENSION_NOTES,
  earlyTitle,
  endedSentence,
  endingsSentence,
  lookedPhrase,
  lookLabel,
  lookSoFar,
  noTwinSentence,
  referenceSentence,
  releasePlacesSentence,
  sessionHref,
  skillSentence,
  standingSentence,
  todayLine,
  twinMeanLine,
  twinSentence,
  twinWayNote,
  unknownReleases,
  VIEW_GROUPS,
  VIEW_LABELS,
  VIEW_NOTES,
  cellLine,
  cellSentence,
  clockIn,
  columnLabel,
  dayLabel,
  isMonth,
  keyFigures,
  lettersOf,
  markedDays,
  markKey,
  matrixSentence,
  minuteMoment,
  monthBounds,
  monthGrid,
  monthLabel,
  monthOf,
  otherFigures,
  plainPercent,
  resultHref,
  resultLine,
  rowHref,
  sessionLines,
  sharePercent,
  shiftMonth,
  signedPercent,
  timesOver,
  typeLabel,
  whyOf,
  windowHours,
  windowInSentence,
} from './marketDays'

const CONFIGURATIONS = [NIGHTLY, OTHER]
const LETTERS = lettersOf([NIGHTLY.id, OTHER.id])

describe('a session in words', () => {
  it('says its shape then its size, a reversal with the way it ended', () => {
    expect(typeLabel({ shape: 'trend_up', direction: 'up', size: 'expansion' })).toBe('Trend up · Expansion')
    expect(typeLabel({ shape: 'reversal', direction: 'down', size: 'quiet' })).toBe('Reversal down · Quiet')
    expect(typeLabel({ shape: 'range', direction: null, size: null })).toBe('Range')
    expect(typeLabel({ shape: null, size: null })).toBeNull()
  })

  it('names the columns of each view', () => {
    expect(columnLabel('trend_down')).toBe('Trend down')
    expect(columnLabel('gap_up')).toBe('Gap up')
    expect(columnLabel('after_expansion')).toBe('After an expansion')
    expect(columnLabel('something_else')).toBe('something_else')
  })

  it('names a window inside a sentence, an acronym kept as it is', () => {
    expect(windowInSentence('Trading hours')).toBe('trading hours')
    expect(windowInSentence('Before the US open')).toBe('before the US open')
    expect(windowInSentence('US session')).toBe('US session')
  })

  it('writes a window in the market’s own hours, its end another city’s when it is', () => {
    expect(windowHours({ name: 'day', label: 'Whole session', start: '02:00', end: '16:00', timezone: 'America/New_York', end_timezone: null })).toBe(
      '02:00 to 16:00 New York',
    )
    expect(windowHours({ name: 'before_us', label: 'Before', start: '08:00', end: '09:30', timezone: 'Europe/Paris', end_timezone: 'America/New_York' })).toBe(
      '08:00 Paris to 09:30 New York',
    )
  })
})

describe('the month', () => {
  it('lays a month out in weeks from Monday, each day with its session', () => {
    const view = monthGrid('2026-11', SESSIONS, '2026-11-05')
    expect(view.label).toBe('November 2026')
    // November 2026 starts on a Sunday: six empty places before it.
    expect(view.weeks[0].slice(0, 6)).toEqual([null, null, null, null, null, null])
    expect(view.weeks[0][6]).toMatchObject({ day: '2026-11-01', date: 1, weekend: true, session: null })
    expect(view.weeks[1][0]).toMatchObject({ day: '2026-11-02', weekend: false })
    expect(view.weeks[1][0]?.session?.shape).toBe('trend_up')
    expect(view.weeks[1][3]).toMatchObject({ day: '2026-11-05', today: true })
    expect(view.weeks[1][5]).toMatchObject({ day: '2026-11-07', weekend: true, session: null })
    // Thirty days and six leading places: six weeks, each of seven.
    expect(view.weeks).toHaveLength(6)
    expect(view.weeks.every((week) => week.length === 7)).toBe(true)
    expect(view.weeks[5][0]).toMatchObject({ day: '2026-11-30' })
    expect(view.weeks[5][1]).toBeNull()
  })

  it('moves from month to month across a year', () => {
    expect(shiftMonth('2026-12', 1)).toBe('2027-01')
    expect(shiftMonth('2026-01', -1)).toBe('2025-12')
    expect(monthOf('2026-11-05')).toBe('2026-11')
    expect(monthLabel('2026-02')).toBe('February 2026')
    expect(isMonth('2026-11')).toBe(true)
    expect(isMonth('2026-13')).toBe(false)
    expect(isMonth(null)).toBe(false)
  })

  it('goes from the first session kept to today', () => {
    expect(monthBounds('2026-02-16', '2026-11-06', '2026-12-07')).toEqual({ first: '2026-02', last: '2026-12' })
    expect(monthBounds(null, null, '2026-12-07')).toEqual({ first: '2026-12', last: '2026-12' })
  })

  it('says a day in words', () => {
    expect(dayLabel('2026-11-05')).toBe('Thursday 5 November 2026')
    expect(dayLabel('2026-11-05', false)).toBe('5 November 2026')
  })
})

describe('the figures', () => {
  it('signs a result with a true minus, and nought without a sign', () => {
    expect(signedPercent(1.236)).toBe('+1.24 %')
    expect(signedPercent(-0.8)).toBe('−0.80 %')
    expect(signedPercent(0)).toBe('0.00 %')
    expect(signedPercent(-0.001)).toBe('0.00 %')
    expect(signedPercent(null)).toBe('—')
    expect(plainPercent(2.644)).toBe('2.64 %')
    expect(sharePercent(0.817)).toBe('82 %')
    expect(timesOver(1.62)).toBe('×1.62')
    expect(timesOver(undefined)).toBe('—')
  })

  it('reads a minute of a window as a clock of the market, never of the trading timezone', () => {
    const moment = minuteMoment('2026-11-02T07:00:00Z', 800)
    expect(clockIn(moment, 'America/New_York')).toBe('15:20')
    expect(clockIn(moment, 'Europe/Paris')).toBe('21:20')
    expect(minuteMoment('2026-11-02T07:00:00Z', null)).toBeNull()
    expect(clockIn(null, 'Europe/Paris')).toBeNull()
  })

  it('gives the four figures a session is read by first', () => {
    const detail = marketDay()
    const figures = keyFigures(FEATURES, detail.windows[0].context)
    expect(figures.map((figure) => [figure.label, figure.value])).toEqual([
      ['Range', '2.64 %'],
      ['How straight', '2.46'],
      ['Closed at', '92 %'],
      ['Turns', '2'],
    ])
    expect(figures[0].hint).toBe('×1.62 the median of the sessions before (1.63 %)')
    expect(figures[3].hint).toBe('Moves of 0.40 % or more against the one before')
    // Without sessions before: the range is said for what it is, the turns not counted yet.
    const alone = keyFigures(FEATURES, null)
    expect(alone[0].hint).toBe('High to low, as a share of the open')
    expect(alone[3].value).toBe('—')
  })

  it('says the times of the high and the low in New York, Paris in their hint, and that the average is no VWAP', () => {
    const detail = marketDay()
    const figures = Object.fromEntries(
      otherFigures(FEATURES, detail.windows[0].context, 'America/New_York', 'Europe/Paris', detail.previous).map((figure) => [figure.label, figure]),
    )
    expect(figures['High at']).toEqual({ label: 'High at', value: '15:20 New York', hint: '21:20 in Paris' })
    expect(figures['Low at'].value).toBe('02:05 New York')
    expect(figures['Opening gap'].value).toBe('+0.21 % (flat open)')
    expect(figures['Opening gap'].hint).toBe('Against the close of 16:00 New York of 30 October 2026')
    expect(figures['Gap closed'].value).toBe('At 02:42 New York')
    expect(figures['Average price'].hint).toMatch(/not a true VWAP/)
    expect(figures['Relative activity'].value).toBe('—')
    expect(figures['Relative activity'].hint).toMatch(/Needs twenty sessions/)
    expect(figures['Bars'].value).toBe('836 of 840 min')
    // A gap never met again in the window.
    const open = otherFigures({ ...FEATURES, gap_touched_minute: null }, null, 'America/New_York', 'America/New_York', null)
    expect(open.find((figure) => figure.label === 'Gap closed')?.value).toBe('Not in this window')
    expect(open.find((figure) => figure.label === 'High at')).toEqual({ label: 'High at', value: '15:20 New York', hint: undefined })
  })
})

describe('why a session has its type', () => {
  it('gives the rule that named it, with each figure against what it wanted', () => {
    const reasons = whyOf(TREND_UP)
    expect(reasons).toHaveLength(1)
    expect(reasons[0]).toMatchObject({ title: 'Trend up', held: true })
    expect(reasons[0].checks[0]).toMatchObject({ state: 'pass', detail: '2.46, at least 2 wanted.' })
  })

  it('gives every rule for a mixed session, with what kept each from holding', () => {
    const mixed = {
      ...TREND_UP,
      shape: 'mixed' as const,
      rules: [
        TREND_UP.rules[0],
        { ...TREND_UP.rules[1], checks: [{ name: 'efficiency_walk', value: 1.1, bound: 'at_least' as const, limit: 2, met: false }] },
        { shape: 'range' as const, direction: null, checks: [{ name: 'reversals', value: null, bound: 'at_least' as const, limit: 3, met: false }] },
      ],
    }
    const reasons = whyOf(mixed)
    expect(reasons.map((reason) => [reason.title, reason.held])).toEqual([['Reversal up', false], ['Trend up', false], ['Range', false]])
    expect(reasons[0].checks.map((check) => check.state)).toEqual(['fail', 'pass'])
    expect(reasons[1].checks[0].detail).toBe('1.10, at least 2 wanted.')
    // A figure not known is neither passed nor failed.
    expect(reasons[2].checks[0]).toMatchObject({ state: 'open', detail: 'Not known; at least 3 wanted.' })
  })
})

describe('the matrix', () => {
  it('always says how many sessions a cell holds', () => {
    expect(cellLine(cell('trend_up', { n: 7, up: 5, few: false }))).toBe('5/7 up · n 7')
    expect(cellLine(cell('range', { n: 3, up: 2 }))).toBe('n 3 · too few')
    expect(cellLine(cell('mixed'))).toBe('n 0')
  })

  it('says what the sample can and cannot tell', () => {
    expect(matrixSentence(MATRIX)).toBe(
      '2 cells tested together against 2,000 shuffles of the sessions: 1 stands apart, false finds held to 10 %. A lead to check on later sessions, not a rule.',
    )
    expect(matrixSentence({ ...MATRIX, marked: 0 })).toBe(
      '2 cells tested together against 2,000 shuffles of the sessions: none stands apart from what chance gives.',
    )
    expect(matrixSentence({ ...MATRIX, tested: 0, marked: 0 })).toBe(
      'No cell holds 5 sessions or more with other sessions to be set against: nothing can be told from chance yet.',
    )
    expect(matrixSentence({ ...MATRIX, rows: [] })).toBe('No configuration is picked.')
  })

  it('says a cell in a sentence, and that too few sessions tell nothing', () => {
    expect(cellSentence(MATRIX.rows[0].cells[0], 'Kernel VWAP v6', 5)).toBe(
      'Kernel VWAP v6, Trend up: +1.20 % a session on average over 7 sessions, 5 up and 2 down, median +1.10 %. Apart from its other sessions once every tested cell is taken together.',
    )
    expect(cellSentence(MATRIX.rows[0].cells[1], 'Kernel VWAP v6', 5)).toMatch(/over 1 session, 0 up and 1 down.*Fewer than 5 sessions: too few to tell anything\.$/)
    expect(cellSentence(MATRIX.rows[0].cells[3], 'Kernel VWAP v6', 5)).toMatch(/Shuffled sessions are this far apart 40 % of the time\.$/)
    expect(cellSentence(cell('mixed'), 'Kernel VWAP v6', 5)).toBe('Kernel VWAP v6, Mixed: no session.')
  })

  it('finds the sessions of the cell the address marks', () => {
    const marked = markedDays(MATRIX, markKey(NIGHTLY.id, 'range'))
    expect(marked?.column).toBe('range')
    expect([...(marked?.days ?? [])]).toEqual(['2026-11-03'])
    expect(markedDays(MATRIX, 'nobody:range')).toBeNull()
    expect(markedDays(MATRIX, null)).toBeNull()
  })
})

describe('a cell of the calendar', () => {
  it('names the day’s best by its letter, and no best when two stand within a hair', () => {
    expect(LETTERS).toEqual({ [NIGHTLY.id]: 'A', [OTHER.id]: 'B' })
    expect(bestMark(SESSIONS[0], LETTERS, CONFIGURATIONS)).toEqual({ text: 'A', label: 'Best of the day: Kernel VWAP v6' })
    expect(bestMark(SESSIONS[1], LETTERS, CONFIGURATIONS)?.text).toBe('=')
    expect(bestMark(SESSIONS[2], LETTERS, CONFIGURATIONS)).toBeNull()
  })

  it('says a result in a line', () => {
    expect(resultLine({ percent: 1.24, trades: 2, wins: 1 })).toBe('+1.24 % in 2 trades, 1 won')
    expect(resultLine({ percent: -2, trades: 1, wins: 0 })).toBe('−2.00 % in 1 trade, 0 won')
    expect(resultLine({ percent: 0, trades: 0, wins: 0 })).toBe('No trade')
  })

  it('says in its hint what the session was and how each configuration did', () => {
    expect(sessionLines(SESSIONS[0], LETTERS, CONFIGURATIONS)).toEqual([
      'Trend up · Expansion',
      'Range 2.60 % (×1.62 the usual)',
      'A Kernel VWAP v6: +1.24 % in 2 trades, 1 won',
      'B Kernel VWAP v5: −0.50 % in 1 trade, 0 won',
    ])
    // A release says where it fell against the window.
    expect(sessionLines(SESSIONS[2], LETTERS, CONFIGURATIONS)).toContain('US release: FOMC (inside the window)')
    expect(sessionLines(session('2026-11-12', { releases: ['CPI', 'PPI'], release_places: { CPI: 'before', PPI: null } }), LETTERS, CONFIGURATIONS)).toContain(
      'US releases: CPI (before the window opened), PPI',
    )
    // A session under way says what it looks like so far; one that is over never does.
    const look = { minutes: 60, shape: 'range', size: 'quiet', direction: 'up' } as const
    expect(sessionLines(session('2026-11-09', { status: 'in_progress', shape: null, size: null, range_percent: null, look }), LETTERS, CONFIGURATIONS)).toEqual([
      'In progress',
      'After 60 min: Range · Quiet',
    ])
    expect(sessionLines(session('2026-11-09', { status: 'thin', shape: null, size: null, range_percent: null, look }), LETTERS, CONFIGURATIONS)).toEqual(['Too few bars'])
    expect(sessionLines(SESSIONS[3], LETTERS, CONFIGURATIONS).at(-1)).toBe('A Kernel VWAP v6: −2.00 % in 1 trade, 0 won (recorded in part)')
    expect(sessionLines(SESSIONS[4], LETTERS, CONFIGURATIONS)).toEqual(['Too few bars'])
    expect(sessionLines(session('2026-11-26', { status: 'closed', us: 'closed', us_name: 'Thanksgiving Day', shape: null, size: null, range_percent: null }), LETTERS, CONFIGURATIONS)).toEqual([
      'US market closed: Thanksgiving Day',
    ])
    expect(sessionLines(session('2026-11-27', { us: 'early_close', us_name: 'The day after Thanksgiving', lockbox: true }), LETTERS, CONFIGURATIONS)).toEqual([
      'Mixed · Normal',
      'Early close: The day after Thanksgiving',
      'Range 1.40 % (×1.00 the usual)',
      'In the lock box: results are not shown',
    ])
  })
})

describe("a live rule's own rows", () => {
  it('letters them R and P, numbered from the second rule on', () => {
    const second = { ...REAL, id: 'real-0123456789ab', rule: '0123456789ab' }
    expect(lettersOf([NIGHTLY.id], [REAL, PAPER, second, { ...second, id: 'paper-0123456789ab', kind: 'paper' as const }])).toEqual({
      [NIGHTLY.id]: 'A',
      [REAL.id]: 'R',
      [PAPER.id]: 'P',
      'real-0123456789ab': 'R2',
      'paper-0123456789ab': 'P2',
    })
  })

  it('leads to the rule, and a result to its real trades beside its paper day and its backtest', () => {
    expect(rowHref(REAL)).toBe(`/ta/signals/${RULE}`)
    expect(rowHref(NIGHTLY)).toBe(`/backtests/configurations/${NIGHTLY.id}`)
    expect(resultHref({ run: null, run_day: '2026-11-02', kind: 'real', rule: RULE })).toBe(`/ta/signals/${RULE}/live/2026-11-02`)
    expect(resultHref({ run: 'paper-run', run_day: '2026-11-02', kind: 'paper', rule: RULE })).toBe(`/ta/signals/${RULE}/live/2026-11-02`)
    expect(resultHref({ run: NIGHTLY.run, run_day: '2026-11-02' })).toBe(`/backtests/${NIGHTLY.run}/days/2026-11-02`)
    expect(resultHref({ run: NIGHTLY.run, run_day: null })).toBeNull()
    expect(resultHref({ run: null, run_day: '2026-11-02' })).toBeNull()
  })

  it('says their results in a session\'s hint, by their letters', () => {
    const lines = sessionLines(
      session('2026-11-02', { results: { [REAL.id]: { percent: 0.8, trades: 1, wins: 1, partial: false } } }),
      lettersOf([NIGHTLY.id], [REAL, PAPER]),
      [REAL, PAPER, NIGHTLY],
    )
    expect(lines).toContain('R Kernel VWAP R60, real trades: +0.80 % in 1 trade, 1 won')
  })
})

describe('what a session looked like after its first minutes', () => {
  it('names a look by its shape and its size, never a reversal’s way so early', () => {
    expect(lookLabel({ shape: 'range', size: 'quiet' })).toBe('Range · Quiet')
    expect(lookLabel({ shape: 'reversal', size: null })).toBe('Reversal')
    expect(earlyTitle(early(30))).toBe('After 30 minutes: range · quiet')
  })

  it('says how the sessions that looked the same ended, as counts, the most common first', () => {
    const seen = early()
    expect(endingsSentence('size', seen.endings.size, 60)).toBe('Of 9 other sessions that looked quiet, 7 ended quiet and 2 normal.')
    expect(endingsSentence('shape', seen.endings.shape, 60)).toBe(
      'Of 12 other sessions that looked like a range, 5 ended a range, 4 mixed, 2 a trend up and 1 a trend down.',
    )
    // A direction is counted on what the session did from those minutes on, and says so.
    expect(endingsSentence('direction', seen.endings.direction, 60)).toBe(
      'Of 80 other sessions that were up, 43 went up and 37 down from there.',
    )
    expect(DIMENSION_NOTES.direction).toContain('from the end of those minutes to its close')
    expect(endingsSentence('size', { looked: 'expansion', sessions: 1, ended: { quiet: 0, normal: 0, expansion: 1 }, most: 'expansion', most_count: 1 }, 30)).toBe(
      'Of the one other session that looked like an expansion, 1 ended an expansion.',
    )
    expect(endingsSentence('direction', { looked: 'down', sessions: 0, ended: { up: 0, down: 0 }, most: null, most_count: 0 }, 30)).toBe(
      'No other session was down after 30 minutes.',
    )
    // A flat first half hour names no way.
    expect(endingsSentence('direction', undefined, 30)).toBe('Flat after 30 minutes: no way to count on.')
    expect(lookedPhrase('shape', 'mixed')).toBe('looked mixed')
  })

  it('says what a look has been worth in its own words: better, no better, worse, or too few to say', () => {
    expect(skillSentence(skill())).toBe(
      'Guessing the ending from the look was right 70 of 120 times; always naming the usual ending, 62. No better than the usual.',
    )
    expect(skillSentence(skill({ right: 81, better: 24, worse: 5, p: 0.0005, verdict: 'better' }))).toBe(
      'Guessing the ending from the look was right 81 of 120 times; always naming the usual ending, 62. Better than the usual: where the two differed, the look was right 24 times and the usual 5 (p 0.001).',
    )
    expect(skillSentence(skill({ right: 40, better: 3, worse: 25, p: 0.03, verdict: 'worse' }))).toMatch(/Worse than the usual: .* \(p 0\.03\)\.$/)
    expect(skillSentence(skill({ guesses: 12, verdict: 'too_few' }))).toBe('Too few to say what such a look is worth: 12 guesses so far, 30 needed.')
  })

  it('says what a look came to once the session has its type, and the history counted on', () => {
    expect(endedSentence({ shape: 'range', size: 'quiet', direction: 'down' })).toBe('It ended range · quiet, down.')
    expect(endedSentence({ shape: 'trend_up', size: 'expansion', direction: 'up' })).toBe('It ended trend up · expansion.')
    expect(endedSentence(null)).toBeNull()
    expect(referenceSentence({ sessions: 190, borrowed: 160, first: '2026-02-16' })).toBe(
      "Counted on 190 sessions with a type since 16 February 2026, 160 of them read on another provider's prices of the index, from before this feed's first session.",
    )
    expect(referenceSentence({ sessions: 1, borrowed: 0, first: null })).toBe('Counted on 1 session with a type.')
    expect(referenceSentence({ sessions: 0, borrowed: 0, first: null })).toBe('No typed session is kept to count on.')
  })

  it('shows a look in the calendar only for a session under way', () => {
    const look = { minutes: 30, shape: 'mixed', size: 'normal', direction: null } as const
    expect(lookSoFar({ status: 'in_progress', look })).toEqual(look)
    expect(lookSoFar({ status: 'thin', look })).toBeNull()
    expect(lookSoFar({ status: 'in_progress', look: null })).toBeNull()
  })
})

describe('the sessions that look like one', () => {
  it('says what a twin shares and where it differs, and how close it stands', () => {
    expect(twinSentence(twin('2026-10-20'))).toBe('Shares its size and its direction; differs by its opening gap.')
    expect(twinSentence({ shares: [], differs: ['timing', 'before'] })).toBe('Differs by when its extremes came and the session before.')
    expect(twinSentence({ shares: [], differs: [] })).toBe('Near on every count, close on none.')
    expect(standingSentence(0.03)).toBe('Closer than 97 % of all pairs of sessions.')
    expect(standingSentence(null)).toBe('Too few pairs of sessions to say how close this is.')
  })

  it('says why a way lists no twin, and never calls the nearest one close for being nearest', () => {
    const alike = marketDayAlike()
    expect(noTwinSentence(alike.twins.whole)).toBeNull()
    expect(noTwinSentence(alike.twins.start)).toBe(
      'No close twin: the nearest of 150 sessions, 11 August 2026, is no closer to it than most pairs of sessions are to each other.',
    )
    expect(noTwinSentence({ ...alike.twins.whole, twins: [], known: false })).toBe('This session has no type: it is compared as a whole once it is over and typed.')
    expect(noTwinSentence({ ...alike.twins.start, known: false })).toBe('No look at its first minutes: it is compared by how it started from 30 minutes in.')
    expect(noTwinSentence({ ...alike.twins.start, enough: false })).toMatch(/^Fewer than ten typed sessions/)
    expect(noTwinSentence({ ...alike.twins.start, nearest: null })).toBe('No session shares enough figures with this one to be compared.')
  })

  it('gives a mean only for a row that tested every twin', () => {
    expect(twinMeanLine({ n: 5, mean: 0.42 }, 5)).toBe('+0.42 % on average over the 5')
    expect(twinMeanLine({ n: 3, mean: null }, 5)).toBe('Tested 3 of the 5: no mean')
    expect(twinMeanLine({ n: 0, mean: null }, 5)).toBe('Tested none of them')
    expect(twinMeanLine(undefined, 5)).toBe('Tested none of them')
  })

  it('says what each way compares, and that a start counts only what was bought after it', () => {
    expect(twinWayNote('whole', null)).toMatch(/^Compared on the finished window/)
    expect(twinWayNote('start', 30)).toBe(
      'Compared on what was known 30 minutes in: its opening gap, the size of the session before, and its first 30 minutes. A result counts only the trades bought after them.',
    )
  })
})

describe('the views of the table', () => {
  it('groups every view by when what it reads is known, each with its name, its note and its columns', () => {
    const grouped = VIEW_GROUPS.flatMap((group) => group.views)
    expect([...grouped].sort()).toEqual(Object.keys(VIEW_LABELS).sort())
    expect(new Set(grouped).size).toBe(grouped.length)
    for (const view of grouped) expect(VIEW_NOTES[view].length).toBeGreaterThan(20)
    expect(VIEW_NOTES.early_size).toMatch(/only the trades bought after that hour/)
    expect(columnLabel('looked_expansion')).toBe('Looked like an expansion')
    expect(columnLabel('without_release')).toBe('Without a release')
    // A kind of release is its own name.
    expect(columnLabel('FOMC')).toBe('FOMC')
  })

  it('says where the releases of a cell’s sessions fell against the window', () => {
    const sessions = [
      session('2026-11-04', { release_places: { FOMC: 'inside' } }),
      session('2026-11-12', { release_places: { CPI: 'before', PPI: 'before' } }),
      session('2026-11-13', { release_places: { NFP: 'before', JOLTS: 'after' } }),
    ]
    const days = sessions.map((each) => each.day)
    // Only the kinds that count are counted.
    expect(releasePlacesSentence(days, sessions, ['FOMC', 'CPI', 'NFP', 'PCE'])).toBe('Its releases: 2 before the window opened and 1 inside the window.')
    expect(releasePlacesSentence(days, sessions, ['JOLTS'])).toBe('Its release: 1 after the window closed.')
    expect(releasePlacesSentence(['2026-11-05'], sessions, ['FOMC'])).toBeNull()
  })

  it('counts the typed sessions not known to be with or without a release', () => {
    expect(unknownReleases([session('2026-10-16', { release: null }), session('2026-11-04', { release: 'with' }), session('2026-11-06', { status: 'thin', release: null })])).toBe(1)
  })
})

describe('the session of now, for the dashboard', () => {
  it('says what the window under way looks like so far, with how such sessions ended', () => {
    expect(todayLine(marketDayToday())).toEqual({
      text: 'Before the US open, after 60 min: range · quiet. Sessions that looked quiet ended quiet 7 of 9',
      hint: skillSentence(early().skill.size),
      href: '/market-days?day=2026-11-06&month=2026-11&window=before_us',
    })
  })

  it('says that it is too early for a look, and the type of a window that is over', () => {
    const today = marketDayToday()
    const soon = { ...today, windows: today.windows.map((window) => ({ ...window, minutes_in: 12, early: null })) }
    expect(todayLine(soon)?.text).toBe('Before the US open, 12 min in: too early for a look (30 min)')
    // Nothing recorded, or too few sessions before it: no look comes however long one waits.
    const without = { ...today, windows: today.windows.map((window) => ({ ...window, minutes_in: 30, early: null })) }
    expect(todayLine(without)?.text).toBe(
      'Before the US open, 30 min in, no look: it needs the bars of its first 30 minutes, and five complete sessions before it',
    )

    const over = {
      ...today, session: 'over' as const, current: 'day',
      windows: today.windows.map((window) => ({ ...window, state: 'over' as const, status: 'typed' as const, type: { shape: 'reversal' as const, direction: 'up' as const, size: 'normal' as const } })),
    }
    expect(todayLine(over)).toEqual({ text: 'Whole session, over: reversal up · normal', hint: null, href: sessionHref('2026-11-06', 'day') })
    const thin = { ...over, windows: over.windows.map((window) => ({ ...window, status: 'thin' as const, type: null })) }
    expect(todayLine(thin)?.text).toBe('Whole session, over: too few bars')
  })

  it('says nothing on a day without a session, before it starts, or with no window to name', () => {
    expect(todayLine(marketDayToday({ session: 'none', current: null, windows: [] }))).toBeNull()
    expect(todayLine(marketDayToday({ session: 'closed', current: null, windows: [] }))).toBeNull()
    expect(todayLine(marketDayToday({ session: 'not_started', current: null }))).toBeNull()
    expect(todayLine(marketDayToday({ current: 'gone' }))).toBeNull()
  })
})
