import { describe, expect, it } from 'vitest'

import { CROSS, FADE, partnerRow, partners, portfolioRead, standing } from '@/test/portfolios'

import {
  againstSentences,
  cashSaid,
  copiesSentence,
  correlationSaid,
  evenShares,
  halfSentence,
  headlineSaid,
  heldLater,
  isPortfolio,
  limitSentence,
  memberNames,
  offeredConfigurations,
  overlapSentence,
  pairDraft,
  partnersPath,
  portfolioCurves,
  rankedOnSentence,
  screenedSentence,
  sessionsSentence,
  smootherSentence,
  standingLines,
  triedIn,
  triedProblem,
  tryPath,
  whenLostSentence,
} from './portfolios'

const THIRD = 'cccccccccccc'
const tried = (query: string) => triedIn(new URLSearchParams(query))

describe('what an address tries', () => {
  it('reads back what it wrote', () => {
    const asked = { members: [{ configuration: CROSS, share: 60 }, { configuration: FADE, share: 25 }], capital: 2500, loss_percent: 3, target_percent: 5, experiment: 'e1', screened: 7 }
    expect(tried(tryPath(asked).split('?')[1])).toEqual(asked)
    expect(tryPath({ members: [], capital: 1000 })).toBe('/backtests/portfolios/try')
  })

  it('shares evenly where a share is not said, and leaves out what is no configuration, or is there twice', () => {
    expect(tried(`members=${CROSS},${FADE}:70`).members).toEqual([{ configuration: CROSS, share: 50 }, { configuration: FADE, share: 50 }])
    expect(tried(`members=${CROSS}:40,nothing:60,${CROSS}:20`).members).toEqual([{ configuration: CROSS, share: 40 }])
    expect(tried('capital=-5&loss=x')).toMatchObject({ members: [], capital: 1000, loss_percent: null })
  })

  it('makes even shares that come to the whole account, never over it', () => {
    expect(evenShares([CROSS, FADE, THIRD]).map((one) => one.share)).toEqual([33.33, 33.33, 33.34])
    expect(triedProblem(evenShares([CROSS, FADE, THIRD]))).toBeNull()
    expect(cashSaid(evenShares([CROSS, FADE, THIRD]))).toBeNull()
  })

  it('says why it cannot be read, and what stays in cash', () => {
    expect(triedProblem([{ configuration: CROSS, share: 100 }])).toBe('Choose 2 configurations at least')
    expect(triedProblem([{ configuration: CROSS, share: 70 }, { configuration: FADE, share: 40 }])).toMatch(/come to 110%/)
    expect(triedProblem([{ configuration: CROSS, share: 0 }, { configuration: FADE, share: 40 }])).toMatch(/over 0 %/)
    expect(cashSaid([{ configuration: CROSS, share: 60 }, { configuration: FADE, share: 25 }])).toMatch(/^15% of the account stays in cash/)
  })

  it('offers the configurations with a finished run, and keeps one the address names', () => {
    const latest = (state: string, more = {}) => ({ status: { state }, from: '2026-10-19', to: '2026-11-27', ...more })
    const items = [
      { id: CROSS, name: 'Cross', kind: 'run', latest: latest('done') }, { id: FADE, name: 'Fade', kind: 'sweep', latest: latest('done') },
      { id: 'dddddddddddd', name: 'Under way', kind: 'run', latest: latest('running') }, { id: 'eeeeeeeeeeee', name: 'No caps', kind: 'run', latest: latest('done', { decomposes: 'x' }) },
    ] as unknown as Parameters<typeof offeredConfigurations>[0]
    expect(offeredConfigurations(items, [{ configuration: THIRD, share: 50 }]).map((one) => one.label)).toEqual(['Cross', THIRD])
  })

  it('tells a portfolio from a run', () => {
    expect([isPortfolio('p0123abcd'), isPortfolio('20261201-090000-aaaaaa'), isPortfolio(null)]).toEqual([true, false, false])
  })

  it('looks for partners of a configuration, or on a cause of a strategy', () => {
    expect(partnersPath({ base: CROSS })).toBe(`/backtests/portfolios/partners?base=${CROSS}`)
    expect(partnersPath({ about: 'rule:0123456789ab', cause: 'whipsaw', made_up: true })).toBe('/backtests/portfolios/partners?about=rule%3A0123456789ab&cause=whipsaw&made_up=true')
  })
})

describe('what they make together', () => {
  it('stands first, each member alone after it, the best one named', () => {
    const lines = standingLines(portfolioRead())
    expect(lines.map((line) => [line.label, line.best])).toEqual([['Together', false], ['Cross', true], ['Fade', false]])
  })

  it('says what is beyond chance, and what is not', () => {
    const { against_best: against } = portfolioRead()
    expect(againstSentences(against!, 'Cross')).toEqual([
      expect.stringMatching(/^\+12\.40% together, \+14\.90% with Cross alone .* Of 30 sessions, 16 did better together and 13 worse\.$/),
      expect.stringMatching(/chance alone could make it\.$/),
    ])
    expect(againstSentences({ ...against!, days: 4, interval: null, verdict: 'too_few' }, 'Cross').at(-1)).toBe('Too few sessions to say more.')
    expect(againstSentences({ ...against!, verdict: 'ahead' }, 'Cross').at(-1)).toMatch(/better, beyond chance/)
  })

  it('says how much shallower it falls, and which sessions are left out', () => {
    expect(smootherSentence(portfolioRead())).toMatch(/−6\.20%, against .11\.80% for Cross alone, with 11 sessions lost, against 14\./)
    expect(sessionsSentence(portfolioRead())).toMatch(/^30 sessions that all of them tested, .* did not trade counts as 0 for it\. 2 sessions of the lock box are left out\.$/)
    expect(sessionsSentence(portfolioRead({ partial: 1, locked: 0 }))).toMatch(/1 session was recorded for less than its trading hours\.$/)
    expect(sessionsSentence(portfolioRead({ sessions: 0 }))).toBe('No session that all of them tested.')
  })

  it('compounds each session on the one before, one that did not trade standing still', () => {
    const [together, cross, fade] = portfolioCurves(portfolioRead())
    expect(together.points.at(-1)?.value).toBeCloseTo(2.01)
    expect(cross.points.map((point) => Number(point.value?.toFixed(4)))).toEqual([-1, 0.98])
    expect(fade.points.map((point) => Number(point.value?.toFixed(4)))).toEqual([3, 3])
    expect(new Set([together.color, cross.color, fade.color]).size).toBe(3)
  })

  it('says what one made of the sessions the other lost', () => {
    const { pairs: [pair], members } = portfolioRead()
    const name = memberNames(members)
    expect(whenLostSentence(pair.when_lost[0], name)).toBe('Of the 14 sessions Cross lost, Fade won 9, lost 3 and did not trade 2.')
    expect(whenLostSentence({ ...pair.when_lost[0], lost: 0 }, name)).toBe('Cross lost no session of these.')
    expect(copiesSentence(pair.copies)).toBe('4 of 58 entries are the same within a few minutes.')
    expect(copiesSentence({ ...pair.copies, near: true })).toMatch(/near copies/)
    expect(overlapSentence(pair.overlap)).toMatch(/same way for 20% .* opposite ways for 10%\. Opposite ways, the account pays two spreads/)
    expect(overlapSentence({ ...pair.overlap, same_minutes: 0, opposite_minutes: 0 })).toBe('They never held a position at the same time.')
    expect([correlationSaid(null), correlationSaid(0.7), correlationSaid(0), correlationSaid(-0.6)].map((said) => said.label))
      .toEqual(['Not known', 'They go together', 'They go apart', 'They go opposite ways'])
  })

  it('says what one limit for all would have changed', () => {
    const limit = { loss_percent: 2, target_percent: null, portfolio: standing(9.1), trades_left_out: 5, stopped: [{ day: '2026-10-20', made: -2.1, left_out: 5 }], assumed: { id: 'x', name: 'x', said: 'x' } }
    expect(limitSentence(limit, standing(12.4))).toMatch(/a loss of 2% of the account: 1 session cut short, 5 trades left out, \+9\.10% in all instead of \+12\.40%/)
    expect(limitSentence({ ...limit, stopped: [] }, null)).toMatch(/nothing would change/)
  })

  it('says one of the list that cannot be read', () => {
    expect(headlineSaid({ headline: null, why_not: 'No configuration x' })).toBe('It cannot be read: No configuration x.')
    expect(headlineSaid({ headline: { sessions: 0 }, why_not: null })).toBe('No session that all of them tested.')
  })
})

describe('partners', () => {
  it('says what ranks them, and that the later sessions chose nothing', () => {
    expect(rankedOnSentence(partners(), null)).toMatch(/^Ranked on the earlier of the 15 sessions that Cross did not win, 9 of them\. The later ones, shown beside, chose nothing\.$/)
    const few = partners({ on: { cause: true, sessions: 6, earlier: 6, hypothesis_only: true, too_few: false } })
    expect(rankedOnSentence(few, 'Whipsaw')).toMatch(/6 sessions noted “Whipsaw”.*a hypothesis, and proves nothing\.$/)
    expect(rankedOnSentence(partners({ on: { ...few.on, sessions: 0 } }), 'Whipsaw')).toMatch(/^No session it tested was noted “Whipsaw”/)
  })

  it('says how many were looked at, and which are not in the list', () => {
    expect(screenedSentence(partners())).toBe(
      '7 configurations looked at: the best of so many is partly luck. One takes the same trades as Cross, and complements nothing. 2 others have under 15 sessions in common with it. 1 other was only run on made-up turbos, and is left out.',
    )
  })

  it('says whether the rank held on the sessions that did not make it', () => {
    const [held, not] = partners().rows
    expect([heldLater(held).label, heldLater(not).label]).toEqual(['Held later', 'Did not hold'])
    expect(heldLater({ ...held, later: { ...held.later, sessions: 3 } }).label).toBe('Too few later ones')
    expect(heldLater({ ...held, earlier: { ...held.earlier, mean: -0.2 } }).label).toBe('Makes nothing there')
    expect(heldLater({ ...held, too_few: true }).label).toBe('Too few to rank')
    expect(halfSentence(held.later_half, 'Cross')).toMatch(/^On the 12 later sessions, half and half made \+5\.50% with a worst fall of .4\.40%; Cross alone, \+3\.50% and .8\.80%\.$/)
  })

  it('leaves a pair to the research queue with what it rests on', () => {
    const draft = pairDraft(partners(), partnerRow(FADE, 'Fade'), 'Whipsaw')
    expect(draft).toMatchObject({ title: 'Fade beside Cross', family: 'portfolios' })
    expect(draft.hypothesis).toContain(`half in Cross (${CROSS}) and half in Fade (${FADE})`)
    expect(draft.hypothesis).toContain('the sessions noted “Whipsaw”')
    expect(draft.rationale).toMatch(/^Found among 7 configurations: \+0\.84% a session on 9 earlier sessions, \+0\.31% on 6 later ones\.$/)
  })
})
