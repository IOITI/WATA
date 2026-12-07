import { describe, expect, it } from 'vitest'

import { cell, FEATURES, marketDay, MATRIX, NIGHTLY, OTHER, PAPER, REAL, RULE, session, SESSIONS, TREND_UP } from '@/test/marketDays'

import {
  bestMark,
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
    expect(sessionLines(SESSIONS[2], LETTERS, CONFIGURATIONS)).toContain('US release: FOMC')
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
