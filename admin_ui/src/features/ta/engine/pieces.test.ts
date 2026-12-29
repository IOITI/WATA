// @vitest-environment node
import { createHash } from 'node:crypto'

import { Indicator, PineTS } from 'pinets'
import { describe, expect, it } from 'vitest'

import { leftBy, PINE_SCRIPTS, pineCandles, pineProvider } from '@/test/pineRuns'

import { cutText, inPieces, PIECE_NODES } from './pieces'
import { SeriesProvider } from './provider'
import type { SeriesAsk } from './provider'
import { Runner } from './runnerCore'
import type { BarRow } from './runnerCore'

const CANDLES = pineCandles(300)
const longer = pineProvider(CANDLES)
const ask: SeriesAsk = (symbol, timeframe, { from, to, limit }) => longer.getMarketData(symbol, timeframe, limit, from, to)

/** What each piece of a cut script holds, its statements on a line each. */
const piecesOf = (text: string | null) => [...(text ?? '').matchAll(/^const __wataPiece\d+ = \(\) => \{\n(.*?)\n\};$/gms)].map((piece) => piece[1])

/** A run of an indicator as the runner makes one. */
function runOf(indicator: Indicator) {
  const pine = new PineTS(new SeriesProvider({ symbol: 'US100', timeframe: '15', bars: CANDLES }, ask), 'US100', '15', CANDLES.length)
  pine.setAlertMode('all')
  return pine.run(indicator)
}

/** A script cut into pieces of ``most`` nodes, or as PineTS compiled it. */
async function ran(source: string, most: number | null): Promise<{ left: Record<string, string>; pieces: number }> {
  const indicator = new Indicator(source)
  const ready = indicator.prepare()
  if (most !== null) ready.fn = inPieces(ready.fn, most)
  return { left: leftBy(await runOf(indicator)), pieces: piecesOf(ready.fn.toString()).length }
}

describe('a script in pieces', () => {
  // Every kind of thing a script is made of, each statement in a piece of its own, then a few, then as the runner cuts it.
  it.each(Object.entries(PINE_SCRIPTS))('leaves at every bar what it left whole: %s', { timeout: 30_000 }, async (_, source) => {
    const whole = await ran(source, null)
    expect(whole.pieces).toBe(0)
    expect(Object.keys(whole.left).length).toBeGreaterThan(15)

    for (const most of [1, 40, 400]) {
      const cut = await ran(source, most)
      expect(cut.pieces).toBeGreaterThan(1)
      expect(cut.left).toEqual(whole.left)
    }
    expect((await ran(source, PIECE_NODES)).left).toEqual(whole.left)
  })

  it.each(['LANGUAGE', 'AVERAGES', 'DRAWINGS'] as const)('goes on from bar to bar to what it left whole: %s', { timeout: 30_000 }, async (name) => {
    const source = PINE_SCRIPTS[name]
    const sha256 = (text: string) => createHash('sha256').update(text, 'utf8').digest('hex')
    const runner = new Runner(ask, sha256, { pinets: '', node: '' })
    const bars = CANDLES.map((bar): BarRow => [bar.openTime, bar.open, bar.high, bar.low, bar.close, bar.volume, bar.closeTime])
    const script = { source, sha256: sha256(source) }
    const loaded = await runner.handle({
      id: 1, op: 'load', rule: 'r1', script, libraries: [], inputs: {}, ticker: 'US100', timeframe: '15', bars: bars.slice(0, 240), continued: true,
    })
    expect(loaded).toMatchObject({ ok: true, continued: true })
    for (const bar of bars.slice(240)) expect(await runner.handle({ id: 2, op: 'append', rule: 'r1', bars: [bar] })).toMatchObject({ ok: true, continued: true })

    // What the runner holds, as only a test reaches it: the script its runs call, and the context they left.
    const rules = (runner as unknown as { rules: Map<string, { indicator: Indicator; held: { context: unknown } }> }).rules
    const { indicator, held } = rules.get('r1') as { indicator: Indicator; held: { context: unknown } }
    expect(piecesOf(indicator.prepare().fn.toString()).length).toBeGreaterThan(1)
    expect(leftBy(held.context)).toEqual((await ran(source, null)).left)
  })

  // Where it stopped is in what it says, never in the lines of the function that ran.
  it.each([
    ['stops itself', 'if bar_index == 57\n    runtime.error("stopped at " + str.tostring(bar_index))', 'stopped at 57'],
    ['reads past an array, in a function', 'f(x) =>\n    kept = array.new_float(1, x)\n    kept.get(bar_index == 33 ? 4 : 0)\nplot(f(close))', 'Index 4 is out of bounds'],
    ['never ends a loop', 'var turns = 0\nif bar_index == 21\n    while true\n        turns += 1\nplot(turns)', 'Loop exceeded maximum iterations'],
  ])('says the same when it fails: one that %s', { timeout: 30_000 }, async (_, failing, said) => {
    const before = Array.from({ length: 20 }, (_, i) => `mean${i} = ta.sma(close, ${i + 2})\nplot(mean${i}, "Mean ${i}")`)
    const source = ['//@version=6', 'indicator("Fails")', ...before, failing].join('\n')
    const saidBy = (most: number | null) => ran(source, most).then(() => 'nothing', (error: Error) => error.message)

    const whole = await saidBy(null)
    expect(whole).toContain(said)
    expect(piecesOf(cutText(new Indicator(source).prepare().fn.toString(), 40)).length).toBeGreaterThan(10)
    for (const most of [1, 40]) expect(await saidBy(most)).toBe(whole)
  })

  it('is told from one that leaves something else at one bar', async () => {
    const source = PINE_SCRIPTS.LANGUAGE
    const other = await ran(source.replace('close[walked] > close + 20', 'close[walked] > close + 20.2'), 40)

    expect(other.left).not.toEqual((await ran(source, 40)).left)
  })

  it('asks an input whose arguments are all written once a run, and one that reads a price at each bar', async () => {
    const asked = new Map<string, number>()
    const indicator = new Indicator(PINE_SCRIPTS.INPUTS)
    const ready = indicator.prepare()
    ready.fn = inPieces(ready.fn, 40)
    const script = ready.fn as (context: { pine: { input: Record<string, unknown> } }) => unknown
    ready.fn = Object.assign((context: Parameters<typeof script>[0]) => {
      const input = context.pine.input
      for (const kind of ['int', 'float', 'string', 'session', 'enum', 'source', 'any']) {
        const one = input[kind] as ((...given: unknown[]) => unknown) & { counted?: boolean }
        if (one.counted) continue
        input[kind] = Object.assign((...given: unknown[]) => {
          asked.set(kind, (asked.get(kind) ?? 0) + 1)
          return one.apply(input, given)
        }, { counted: true })
      }
      return script(context)
    }, script)
    await runOf(indicator)

    // An enum's value is read of the script's own enum: not written, so asked as before.
    const bars = CANDLES.length
    expect(Object.fromEntries(asked)).toEqual({ int: 3, float: 1, string: 1, session: 1, enum: bars, source: bars, any: 4 * bars })
  })

  it('keeps what a run gave for its inputs, not what the one before it was given', async () => {
    const values: unknown[] = []
    for (const given of [{ Whole: 7 }, { Whole: 9 }, {}]) {
      const indicator = new Indicator(PINE_SCRIPTS.INPUTS, given)
      const ready = indicator.prepare()
      ready.fn = inPieces(ready.fn, 40)
      const context = (await runOf(indicator)) as unknown as { let: Record<string, { data: unknown[] }> }
      values.push(Object.entries(context.let).find(([name]) => name.endsWith('_whole'))?.[1].data.at(-1))
    }
    expect(values).toEqual([7, 9, 3])
  })

  it('keeps what PineTS noted on it', () => {
    const script = Object.assign(
      new Function('return ($) => {\nconst out = $.out;\nout.push(1);\nout.push(2);\n}')() as (context: unknown) => void,
      { _pineVersion: 6 },
    )
    const cut = inPieces(script, 1)
    expect(cut).not.toBe(script)
    expect((cut as unknown as typeof script)._pineVersion).toBe(6)
    const out: number[] = []
    ;(cut as unknown as typeof script)({ out })
    expect(out).toEqual([1, 2])
  })

  it('of one piece runs as PineTS compiled it', () => {
    const script = new Function('return ($) => {\nconst out = $.out;\nout.push(1);\nout.push(2);\n}')() as () => void
    expect(inPieces(script)).toBe(script)
  })
})

describe('the cut', () => {
  it('leaves in sight of every piece what is read of the context first, and the script\'s own functions', () => {
    const cut = cutText('async ($) => {\nconst {close} = $.data;\nconst most = $.most || 5;\nout(1);\nfunction out(n) { $.out.push(n + most); }\nout(close);\n}', 1)
    expect(cut).toBe([
      'async ($) => {',
      'const {close} = $.data;',
      'const most = $.most || 5;',
      'const __wataInputs = $.__wataInputs || ($.__wataInputs = {});',
      'function out(n) { $.out.push(n + most); }',
      'const __wataPiece0 = () => {\nout(1);\n};',
      'const __wataPiece1 = () => {\nout(close);\n};',
      '__wataPiece0();',
      '__wataPiece1();',
      '}',
    ].join('\n'))
  })

  it('never falls between a declaration and what reads it, however it is declared', () => {
    const cut = cutText('($) => {\nf(0);\nconst a = f(1);\nlet [b, {c: [d], ...e}, g = 2] = f(a);\nf(3);\nf(d);\nf(4);\nf(e);\nf(5);\n}', 1)
    expect(piecesOf(cut)).toEqual(['f(0);', 'const a = f(1);\nlet [b, {c: [d], ...e}, g = 2] = f(a);\nf(3);\nf(d);\nf(4);\nf(e);', 'f(5);'])
  })

  it('puts no more than it is asked in a piece, but what must stay together', () => {
    const script = `($) => {\n${Array.from({ length: 30 }, (_, index) => `f(${index});`).join('\n')}\n}`
    // A call is a statement, a call, a name and a number: 4 nodes.
    expect([1, 4, 8, 40, 60].map((most) => piecesOf(cutText(script, most)).length)).toEqual([30, 30, 15, 3, 2])
    expect(cutText(script, 120)).toBeNull()
  })

  it('leaves in the script\'s own function what awaits, or returns from the script', async () => {
    const script = 'async ($) => {\nconst out = $.out;\nout.push(1);\nconst later = await $.later();\nout.push(later);\nif (out.length > 1) {\nreturn out.length;\n}\nout.push(3);\n}'
    const cut = cutText(script, 1)
    expect(piecesOf(cut)).toEqual(['out.push(1);', 'out.push(3);'])
    const out: number[] = []
    const run = new Function(`return ${cut}`)() as (context: unknown) => Promise<number>
    expect(await run({ out, later: async () => 2 })).toBe(2)
    expect(out).toEqual([1, 2])
  })

  it('takes a function that returns or awaits for what it is: a value of the piece', () => {
    const script = 'async ($) => {\nconst {out} = $.data;\nout.push(1);\nout.push([1, 2].map((n) => { return n * 2; }));\nout.push(typeof (async () => { await 1; }));\n}'
    expect(piecesOf(cutText(script, 1))).toHaveLength(3)
  })

  it('asks an input whose arguments are written alone once for a context', () => {
    const script = [
      '($) => {',
      'const {input, out} = $.pine;',
      'const p0 = input.param(5, undefined, "p0");',
      'const p1 = input.param({title: "Length", options: [3, -5]}, undefined, "p1");',
      'const temp_1 = input.int(p0, p1);',
      'out.push(temp_1);',
      'const p2 = input.param(out.length, undefined, "p2");',
      'const temp_2 = input.int(p2);',
      'out.push(temp_2);',
      'const temp_3 = input.any(4);',
      'out.push(temp_3);',
      '}',
    ].join('\n')
    const asked: unknown[] = []
    const input = {
      param: (value: unknown) => value,
      int: (value: unknown) => (asked.push(value), value),
      any: (value: unknown) => (asked.push(value), value),
    }
    const bar = new Function(`return ${cutText(script, 1)}`)() as (context: unknown) => void
    const context = { pine: { input, out: [] as unknown[] } }
    bar(context)
    bar(context)
    expect(context.pine.out).toEqual([5, 1, 4, 5, 4, 4])
    // The first once; the one made of what the script holds, and the one that may read a price, each time.
    expect(asked).toEqual([5, 1, 4, 4, 4])

    // Another run asks for itself.
    bar({ pine: { input, out: [] } })
    expect(asked.slice(5)).toEqual([5, 1, 4])
  })

  it('asks at each bar an input of which an argument is read elsewhere', () => {
    const script = '($) => {\nconst {input, out} = $.pine;\nconst p0 = input.param(5);\nconst temp_1 = input.int(p0);\nout.push(temp_1);\nout.push(p0);\n}'
    expect(cutText(script, 1)).toBeNull()
    expect(cutText(script.replace('out.push(p0)', 'out.push(6)'), 1)).toContain('if (temp_1 === undefined) {')
  })

  it.each([
    ['a var, seen from the whole script', '($) => {\nf(1);\nif (a) { var b = 1; }\nf(b);\n}'],
    ['a class', '($) => {\nf(1);\nclass A {}\nf(A);\n}'],
    ['a function in a block, which may be seen after it', '($) => {\nf(1);\nif (a) { function g() {} }\nf(g);\n}'],
    ['a function that reads what a statement declares', '($) => {\nconst a = f(1);\nf(2);\nfunction g() { return a; }\nf(g());\n}'],
    ['a name of its own', '($) => {\nf(1);\nf($.__wataInputs);\n}'],
    ['no text of a function', 'f(1)'],
    ['an expression alone', '($) => f(1)'],
    ['two parameters', '($, b) => {\nf(1);\nf(b);\n}'],
    ['a parameter in parts', '({a}) => {\nf(1);\nf(a);\n}'],
    ['a text that is no JavaScript', '($) => {\nf(1;\n}'],
    ['an expression too deep to be read', `($) => {\nf(1);\nf(${'('.repeat(50_000)}1${')'.repeat(50_000)});\n}`],
  ])('is not made of a script that holds %s', (_, script) => {
    expect(cutText(script, 1)).toBeNull()
  })
})
