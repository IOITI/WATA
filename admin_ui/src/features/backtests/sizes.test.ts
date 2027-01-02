import { describe, expect, it } from 'vitest'

import { runSizes, sizeRow, sizesOffer } from '@/test/sizes'

import { askingProblem, askingSaid, barsSaid, choiceSentences, coloured, costsSaid, drawnFirst, durationSaid, namesOf, offeredSaid, sameSaid, sizeAsked, sizeCurves, sizeName, toggled, waitUnknown } from './sizes'

const compared = runSizes().compared!
const name = namesOf(runSizes().sizes)

describe('the sizes of a run, in words', () => {
  it('reads a size as it is named, and as it is typed', () => {
    expect([sizeName({ type: 'range', ticks: 45 }), sizeName({ type: 'time', timeframe: '45S' }), sizeName({ type: 'time', timeframe: '1' })]).toEqual(['R45', '45 s', '1 min'])
    expect(['r45', ' R 45 ', '45s', '5m', '1h', '2'].map(sizeAsked)).toEqual(['R45', 'R45', '45S', '5', '60', '2'])
    expect(['', 'r0', 'thirty', '3s', '9000000'].map(sizeAsked)).toEqual([null, null, null, null, null])
  })

  it('says what a size costs before it is run, and why it cannot be', () => {
    const offer = sizesOffer()
    const [own, half, , , refused] = offer.sizes
    expect(barsSaid(half, own)).toBe('About 3,600 bars a day, 4.0 times R60')
    expect(offeredSaid(half, own)).toBe('About 3,600 bars a day, 4.0 times R60; its run, about 12 min. From the breakout to its signal: 4.2 s, the median of the quotes kept.')
    const unknown = { ...half, counted: { ...half.counted, wait_seconds: null } }
    expect(offeredSaid(unknown, own)).not.toContain('breakout')
    expect([waitUnknown([own, half]), waitUnknown([own, unknown])]).toEqual([null, expect.stringContaining('10 s at most')])
    expect(offeredSaid(own, own)).toMatch(/^About 900 bars a day\. From/)
    expect(offeredSaid(refused, own)).toBe('This engine day has more than 40,000 bars of R5 on capital/US100.')
    expect(offeredSaid({ ...half, bars: { type: 'time', timeframe: '1' } }, own)).not.toContain('breakout')
    expect([durationSaid(20), durationSaid(240), durationSaid(9000)]).toEqual(['under a minute', 'about 4 min', 'about 2.5 h'])
  })

  it('says what is asked, and holds it to the room left', () => {
    const { sizes } = sizesOffer()
    expect(askingSaid(sizes.slice(1, 3))).toBe('2 runs, one after the other: about 17 min. Each counts as a try.')
    expect(askingProblem({ held: 5, most: 6, refused: null }, 2)).toBe('6 sizes at most, the run’s own included: room for 1 more')
    expect(askingProblem({ held: 5, most: 6, refused: null }, 1)).toBeNull()
    expect(askingProblem({ held: 1, most: 6, refused: 'It holds days of the lock box' }, 1)).toBe('It holds days of the lock box')
  })

  it('tells a knife edge from a plateau, and speaks of neither when the best lost', () => {
    const [ranges, times] = compared.choices
    expect(choiceSentences(ranges, compared, name)).toEqual([
      'Of the 3 range sizes, R60 did best on the first 21 days: +11.00%.',
      'On the 9 days held out, from 22 Oct 2026, it made +3.20%: 1st of the 3.',
      'The sizes beside it made −3.00% at the median: a knife edge, most likely chance.',
    ])
    expect(choiceSentences(times, compared, name)[2]).toBe('The sizes beside it made +0.80% at the median: a plateau, not that one size alone.')
    expect(choiceSentences({ ...ranges, best_earlier: -2 }, compared, name)[2]).toBe('It lost even there: no size of these is worth choosing.')
    expect(choiceSentences({ ...ranges, best_later: null, later_place: null }, { ...compared, held_out_from: null, held_out_days: 0 }, name)).toHaveLength(2)
  })

  it('says whether the trades are the same, and what they cost', () => {
    const same = compared.sizes[0].same_trades!
    expect(sameSaid(same)).toEqual({ label: 'Half the same or more', detail: '40 of 64 entries within 5 min, the same way' })
    expect(sameSaid({ ...same, share_percent: 90 }).label).toBe('Mostly the same')
    expect(sameSaid({ ...same, share_percent: 20 }).label).toBe('Mostly others')
    expect(sameSaid({ ...same, of: 0, share_percent: null }).label).toBe('No trade to compare')
    expect(costsSaid({ spread_percent: 0.42, over_ask_percent: -0.02, commission_percent: 0.1, commission: 3 })).toEqual({
      total: '0.50%', detail: 'Spread 0.42%, paid over the ask −0.02%, commissions 0.10%',
    })
    // A cost has no plus, which would read as a gain.
    expect(costsSaid({ spread_percent: 0.42, over_ask_percent: 0.11, commission_percent: 0, commission: 0 })?.detail).toBe('Spread 0.42%, paid over the ask 0.11%')
  })
})

describe('the curves of the sizes', () => {
  const sizes = ['R20', 'R30', 'R60', 'R90', 'R120', 'R180'].map((label) => sizeRow(label, 1, { run: { ...sizeRow(label, 1).run, id: label } }))
  const curves = sizeCurves(sizes, new Map(sizes.map((size) => [size.run.id, [{ day: '2026-10-01', cumulative: 1 }] as never])))

  it('draws the run and four others, the fifth waiting', () => {
    expect(drawnFirst(curves)).toEqual(['R20', 'R30', 'R60', 'R90', 'R120'])
    expect(curves.find((curve) => curve.base)).toMatchObject({ id: 'R60', color: 'var(--foreground)' })
  })

  it('gives the fifth the place and the colour of the first, and keeps the others theirs', () => {
    const drawn = toggled(curves, drawnFirst(curves), 'R180')
    expect(drawn).toEqual(['R30', 'R60', 'R90', 'R120', 'R180'])
    const colours = new Map(coloured(curves, drawn).map((curve) => [curve.id, curve.color]))
    expect(new Set(drawn.map((id) => colours.get(id))).size).toBe(5)
    expect(colours.get('R180')).toBe(curves[0].color)
    expect(colours.get('R90')).toBe(curves.find((curve) => curve.id === 'R90')!.color)
  })

  it('takes the colour left free when another is hidden first, and never hides the last', () => {
    const without = toggled(curves, drawnFirst(curves), 'R90')
    const drawn = toggled(curves, without, 'R180')
    const colours = coloured(curves, drawn).filter((curve) => drawn.includes(curve.id)).map((curve) => curve.color)
    expect(new Set(colours).size).toBe(5)
    expect(toggled(curves, ['R60'], 'R60')).toEqual(['R60'])
  })
})
