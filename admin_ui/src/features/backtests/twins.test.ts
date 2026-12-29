import { describe, expect, it } from 'vitest'

import { run } from '@/test/backtests'
import { IN_PARTS, LIMITED, twinFigures, twinRow, twinRun } from '@/test/twins'

import { changedMost, daysSentences, leftOutSentence, limitSentences, partsSentences, sideNames, switchable, twinSaid, twinTitle } from './twins'

const horizon = (minutes: number, kept: [number, number], left: [number, number]) => ({
  minutes, kept: { signals: kept[0], mean_bp: kept[1], hit_rate: 50 }, left_out: { signals: left[0], mean_bp: left[1], hit_rate: 50 },
})

describe('a run and its twin', () => {
  it('are named by the rule, whichever way it was switched', () => {
    expect(twinTitle(IN_PARTS)).toBe('Sold in two parts')
    expect(twinTitle({ rule: 'limit', as: 'off' })).toBe('Bought at the market')
    expect(sideNames({ rule: 'limit', as: 'harsher' })).toEqual({ with: 'Paid at the limit', without: 'At the live price' })
    expect(twinSaid(twinRun(IN_PARTS))).toMatch(/^50% of the turbos sold at \+4\.00%, the rest’s stop then goes to the price paid\. It made /)
  })

  it('are of a finished run made by itself', () => {
    expect(switchable(run())).toBe(true)
    expect(switchable(run({ kind: 'sweep' }))).toBe(false)
    expect(switchable(run({ decomposes: 'x' }))).toBe(false)
    expect(switchable(run({ status: { ...run().status, state: 'running' } }))).toBe(false)
  })
})

describe('what the comparison says', () => {
  it('says where two parts helped and where they cost', () => {
    expect(partsSentences(twinFigures().trades)).toEqual([
      expect.stringMatching(/^9 trades of both runs were sold in two parts: .*12\.50.* more in all than sold whole\.$/),
      'It helped on 6, where the price came back: 3.20 points more each.',
      'It cost on 3, where the price went on: 3.10 points less each.',
    ])
    const none = { ...twinFigures().trades, in_two_parts: { trades: 0, points: null, euros: 0 } }
    expect(partsSentences(none)).toEqual(['No trade of both runs was sold in two parts.'])
  })

  it('says what a limit left out, and what it paid less', () => {
    const trades = { ...twinFigures().trades, left_out: { trades: 5, percent: -1.2, euros: -14, won: 1, lost: 4 }, price: { trades: 24, less_percent: 0.35 } }
    const [left, both] = limitSentences(trades, 'on')
    expect(left).toMatch(/^It left out 5 trades that the other run made: −1\.20% each, 1 won and 4 lost, .*14\.00.* in all\.$/)
    expect(both).toMatch(/^24 trades were made both ways, bought 0\.35% cheaper on average: 0\.40 points more each, .*12\.50 more in all\.$/)
    expect(limitSentences({ ...trades, price: { trades: 24, less_percent: -0.2 } }, 'harsher')[0]).toMatch(/bought 0\.20% dearer/)
    expect(limitSentences({ ...trades, price: { trades: 24, less_percent: 0.001 } }, 'harsher')[0]).toMatch(/made both ways, at the same price on average:/)
  })

  it('judges the entries left out over every horizon, none of them picked', () => {
    expect(leftOutSentence({ horizons: [horizon(1, [20, 1], [8, 3]), horizon(5, [20, 1], [8, 2])], least: 5 })).toMatch(/^At all 2 horizons below, .* misses the better ones\.$/)
    const edge = (...horizons: ReturnType<typeof horizon>[]) => ({ horizons, least: 5 })
    expect(leftOutSentence(edge(horizon(1, [20, 1], [8, 3]), horizon(5, [20, 1], [8, 2]), horizon(15, [20, 4], [8, 2])))).toMatch(/^At 2 of the 3 horizons .* misses the better ones\.$/)
    expect(leftOutSentence(edge(horizon(1, [20, 5], [8, 3]), horizon(5, [20, 5], [8, 2])))).toMatch(/^At none of the 2 horizons .* leaves out the weaker ones\.$/)
    expect(leftOutSentence(edge(horizon(1, [20, 1], [8, 3]), horizon(5, [20, 5], [8, 2])))).toMatch(/does not choose between them\.$/)
    expect(leftOutSentence(edge(horizon(1, [20, 1], [4, 9])))).toBe('4 entries left out with a known move: too few to say what they were worth, which takes 5 on each side.')
    expect(leftOutSentence(edge(horizon(1, [20, 1], [0, 0])))).toBe('It left out no entry whose move is known.')
  })

  it('says how sure the days are, and how many parted', () => {
    const { days } = twinFigures()
    expect(daysSentences(days, IN_PARTS)).toEqual([
      'Of 18 sessions, 9 did better in two parts and 4 worse: +0.17% a session on average.',
      'Its days drawn again, the difference is between −0.08% and +0.41% nine times out of ten: chance alone could make it.',
      expect.stringMatching(/^2 sessions parted ways/),
    ])
    expect(daysSentences({ ...days, verdict: 'too_few', interval: null, parted: 0 }, LIMITED)[1]).toBe('Too few sessions to say more.')
  })

  it('puts the trades it changed most first, those of after a day parted left out', () => {
    const [small, large, none] = [twinRow('2026-10-01T14:00:00Z', 1), twinRow('2026-10-01T15:00:00Z', -4), twinRow('2026-10-01T16:00:00Z', 0)]
    const left = twinRow('2026-10-02T14:00:00Z', null, { group: 'left_out', with: null, without: { ...small.with!, percent: -2 } })
    const after = twinRow('2026-10-02T15:00:00Z', null, { group: 'after' })
    expect(changedMost([small, large, none, left, after])).toEqual([large, left, small])
  })
})
