import { describe, expect, it } from 'vitest'

import type { EdgeOwner, EdgeTrack, EdgeWatchList, RuleCheckSummary, TaRule, TaRuleState } from '@/lib/types'
import { readIn2026 } from '@/test/readIn2026'

import { edgeOf, entryOf, holdingBack, liveReadiness, needsSaid, readingOf, scriptAsRule, shadowDays, stillNeeds, weekdaysBetween } from './readiness'

const ZONE = 'Europe/Paris'

function rule(changes: Partial<TaRule> = {}): TaRule {
  return {
    id: 'aaaaaaaaaaaa', name: 'Cross on US100', asset: { provider: 'capital', key: 'US100' }, side: 'bid',
    bars: { type: 'range', ticks: 60 }, script: { id: 'cccccccccccc', version: 5, sha256: 'x' }, libraries: [], inputs: [],
    alerts: [{ title: 'Up', action: 'long' }], alert_calls: 'ignore', confidence_plot: null, indice: 'us100', mode: 'shadow',
    created_at: '2026-10-21T20:30:20Z', updated_at: '2026-10-21T20:30:20Z', mode_changed_at: '2026-10-21T20:30:20Z',
    script_name: 'Cross', latest: { script: 5, libraries: {} },
    ...changes,
  }
}

function state(changes: Partial<TaRuleState> = {}): TaRuleState {
  return {
    updated_at: '2026-10-22T05:03:11Z', state: 'running', detail: null, mode: 'shadow', script_version: 5, bars: 1200,
    last_bar_time: '2026-10-22T05:02:40Z', last_alert_at: null, figures: {},
    ...changes,
  }
}

const states = (checks: ReturnType<typeof liveReadiness>) => Object.fromEntries(checks.map((check) => [check.id, check.state]))
const READY: RuleCheckSummary = {
  verdict: 'ready', checked_at: '2026-10-28T20:00:00Z', counts: {}, worst: null, tested_at: null, tested_bars: null, candidates: 0, as_rule: false,
}
const detail = (checks: ReturnType<typeof liveReadiness>, id: string) => checks.find((check) => check.id === id)?.detail

/** A rule's Edge Watch: its paper trades as its reference led to expect, unless said otherwise. */
function edge(track: Partial<EdgeTrack> = {}): EdgeOwner {
  return {
    owner: 'aaaaaaaaaaaa', name: 'Cross on US100', mode: 'shadow', reference: null, since: '2026-10-10', model: null,
    verdict: track.verdict ?? 'as_expected', main: 'paper',
    tracks: {
      paper: {
        verdict: 'as_expected', reasons: ["its trades are what its reference led to expect"], n: 24, cumulative: 1.2, rank: 40,
        drawdown: -3, drawdown_rank: 60, streak: 2, streak_rank: 70, cusum: 0.4, h: 3, alarm_at: null, trades_to_tell: 90,
        progress: 0.27, settings_differ: [], ...track,
      },
    },
  }
}

readIn2026()

describe('whether a rule is ready to go live', () => {
  it('counts the weekdays after a day', () => {
    // Wednesday 21 to Monday 26 October: Thursday, Friday and Monday.
    expect(weekdaysBetween('2026-10-21', '2026-10-26')).toBe(3)
    expect(weekdaysBetween('2026-10-21', '2026-10-21')).toBe(0)
  })

  it('says of a rule a day in shadow, with no signal yet, what is still missing', () => {
    // The server's rule on 22 October: in shadow since the evening before, no signal, no reference run.
    const checks = liveReadiness(rule(), state(), null, Date.parse('2026-10-22T07:03:21+02:00'), ZONE)

    expect(states(checks)).toEqual({ shadow: 'open', signals: 'fail', edge_watch: 'fail', engine: 'pass', rule_check: 'open', script: 'pass' })
    expect(detail(checks, 'shadow')).toBe('In shadow since 21 Oct 2026: 1 weekday of 5.')
    expect(detail(checks, 'signals')).toBe('None yet: what it would send is not known.')
    expect(detail(checks, 'edge_watch')).toBe('No reference run to judge its paper trades against (set one from a run of the rule).')
    expect(detail(checks, 'engine')).toBe('Running, its last bar 22 Oct, 07:02.')
  })

  it('counts its week in shadow again from a change of what it runs', () => {
    const now = Date.parse('2026-10-29T09:00:00Z')
    const changed = liveReadiness(rule({ run_changed_at: '2026-10-27T10:00:00Z' }), state(), undefined, now, ZONE)
    expect(states(changed).shadow).toBe('open')
    expect(detail(changed, 'shadow')).toBe('What it runs changed on 27 Oct 2026: 2 weekdays in shadow since, of 5.')
    const before = liveReadiness(rule({ run_changed_at: '2026-10-20T10:00:00Z' }), state(), undefined, now, ZONE)
    expect(detail(before, 'shadow')).toBe('In shadow since 21 Oct 2026: 6 weekdays of 5.')
  })

  it('counts the weekdays a rule loses by leaving shadow, or by a change of what it runs: none while it is not in shadow', () => {
    const now = Date.parse('2026-10-29T09:00:00Z')
    expect(shadowDays(rule(), now, ZONE)).toBe(6)
    expect(shadowDays(rule({ run_changed_at: '2026-10-27T10:00:00Z' }), now, ZONE)).toBe(2)
    expect(shadowDays(rule({ mode: 'off' }), now, ZONE)).toBe(0)
    expect(shadowDays(rule({ mode: 'live' }), now, ZONE)).toBe(0)
  })

  it('passes a rule a week in shadow whose paper trades are what its reference led to expect', () => {
    const checks = liveReadiness(rule(), state({ last_alert_at: '2026-10-28T14:00:00Z' }), edge(), Date.parse('2026-10-29T09:00:00Z'), ZONE, READY)
    expect(states(checks)).toEqual({ shadow: 'pass', signals: 'pass', edge_watch: 'pass', engine: 'pass', rule_check: 'pass', script: 'pass' })
    expect(detail(checks, 'edge_watch')).toBe('As expected after 24 trades, +1.20%: consistent with its reference, which is no proof of an edge.')
  })

  it('reads a live rule’s paper trades for its readiness, not its real trades, whose verdict is its own', () => {
    const live: EdgeOwner = {
      ...edge(),
      mode: 'live',
      main: 'real',
      verdict: 'broken',
      tracks: { ...edge().tracks, real: { ...edge().tracks.paper!, verdict: 'broken', n: 22, cumulative: -14.2 } },
    }
    const checks = liveReadiness(rule({ mode: 'live' }), state({ last_alert_at: '2026-10-28T14:00:00Z' }), live, Date.parse('2026-10-29T09:00:00Z'), ZONE, READY)
    expect(detail(checks, 'edge_watch')).toBe('As expected after 24 trades, +1.20%: consistent with its reference, which is no proof of an edge.')
  })

  it('fails a rule the engine cannot run, whose paper trades look random, and says a newer version is saved', () => {
    const checks = liveReadiness(
      rule({ mode: 'off', latest: { script: 6, libraries: {} } }),
      state({ state: 'error', detail: 'Undeclared identifier (script, line 4)' }),
      edge({ verdict: 'broken', n: 31, rank: 2, cumulative: -18.4 }),
      Date.parse('2026-10-29T09:00:00Z'),
      ZONE,
      { ...READY, verdict: 'repaints', worst: { id: 'repaints-at-the-bar', level: 'repaints', message: '…' } },
    )
    expect(states(checks)).toEqual({ shadow: 'fail', signals: 'fail', edge_watch: 'fail', engine: 'fail', rule_check: 'fail', script: 'open' })
    expect(detail(checks, 'engine')).toBe('Failing: Undeclared identifier (script, line 4).')
    expect(detail(checks, 'edge_watch')).toBe("Its paper trades look like random entries', not like its reference's.")
    expect(detail(checks, 'script')).toBe('Version 6 of its script is saved: it runs version 5.')
    // All but the script's version hold it back, as the server's unmet_readiness does.
    expect(holdingBack(checks).map((check) => check.id)).toEqual(['shadow', 'signals', 'edge_watch', 'engine', 'rule_check'])
  })

  it('holds back what the server holds back: a week in shadow and its paper trades until they pass, the others once they failed', () => {
    const fresh = liveReadiness(rule(), state(), edge({ verdict: 'too_early', n: 7 }), Date.parse('2026-10-22T07:03:21+02:00'), ZONE)
    expect(states(fresh).edge_watch).toBe('open')
    expect(detail(fresh, 'edge_watch')).toBe('7 paper trades since its reference of 20.')
    expect(holdingBack(fresh).map((check) => check.id)).toEqual(['shadow', 'signals', 'edge_watch'])

    // A week in shadow, a signal journaled, its paper trades as expected, a newer script saved: nothing held.
    const ready = liveReadiness(
      rule({ latest: { script: 6, libraries: {} } }),
      state({ last_alert_at: '2026-10-28T14:00:00Z' }),
      edge(),
      Date.parse('2026-10-29T09:00:00Z'),
      ZONE,
      READY,
    )
    expect(holdingBack(ready)).toEqual([])
    // Edge Watch not read (the backtests off): held back, as the server holds it.
    const unread = liveReadiness(rule(), state({ last_alert_at: '2026-10-28T14:00:00Z' }), undefined, Date.parse('2026-10-29T09:00:00Z'), ZONE, READY)
    expect(holdingBack(unread).map((check) => check.id)).toEqual(['edge_watch'])
  })

  it('finds a rule’s Edge Watch in the list: null without a reference, undefined while not read', () => {
    const list: EdgeWatchList = { live: null, rules: { aaaaaaaaaaaa: edge() }, judged_at: '2026-10-29T09:00:00Z', guard: { on: false, least_trades: 20 } }
    expect(edgeOf(list, 'aaaaaaaaaaaa', true)).toBe(list.rules.aaaaaaaaaaaa)
    expect(edgeOf(list, 'bbbbbbbbbbbb', true)).toBeNull()
    expect(edgeOf(undefined, 'aaaaaaaaaaaa', true)).toBeUndefined()
    expect(edgeOf(list, 'aaaaaaaaaaaa', false)).toBeUndefined()
  })

  it('says that it does not know what the engine makes of it while that is not read, rather than that there is nothing', () => {
    const now = Date.parse('2026-10-29T09:00:00Z')
    const unread = liveReadiness(rule(), undefined, edge(), now, ZONE, READY)
    expect(states(unread)).toMatchObject({ signals: 'open', engine: 'open' })
    expect(detail(unread, 'signals')).toBe('Not known: what the engine says of it is not read.')
    expect(detail(unread, 'engine')).toBe('Not known: what the engine says of it is not read.')
    // Read, and nothing of the rule in it: it raised no signal, and is not seen running.
    const none = liveReadiness(rule(), null, edge(), now, ZONE, READY)
    expect(states(none)).toMatchObject({ signals: 'fail', engine: 'open' })
    expect(detail(none, 'engine')).toBe('Not seen running yet.')
  })

  it('finds a rule in a list by rule: null where there is none of it, undefined while the list is not read', () => {
    expect(entryOf({ aaaaaaaaaaaa: READY }, 'aaaaaaaaaaaa')).toBe(READY)
    expect(entryOf({ aaaaaaaaaaaa: null }, 'aaaaaaaaaaaa')).toBeNull()
    expect(entryOf({}, 'aaaaaaaaaaaa')).toBeNull()
    expect(entryOf(undefined, 'aaaaaaaaaaaa')).toBeUndefined()
  })

  it('is read once all it reads is there, and could not be as soon as one of them fails', () => {
    const there = { data: {}, isError: false }
    const coming = { data: undefined, isError: false }
    const failed = { data: undefined, isError: true }
    expect(readingOf([there, there])).toBe('read')
    expect(readingOf([there, coming])).toBe('reading')
    expect(readingOf([there, coming, failed])).toBe('failed')
    // What was read before a request failed still stands.
    expect(readingOf([there, { data: {}, isError: true }])).toBe('read')
  })

  it('says its script as a rule as the server holds it: what cannot be one, repaints, or was never tested as it runs', () => {
    const said = (changes: Partial<RuleCheckSummary>) => scriptAsRule({ ...READY, ...changes })

    expect(said({ verdict: 'needs_alerts', worst: { id: 'no-alerts', level: 'blocks', message: '…' } })).toMatchObject({
      state: 'fail', detail: 'Its script cannot be a rule as it is: no alert.',
    })
    expect(said({ verdict: 'blocked', worst: { id: 'live-ticker', level: 'blocks', message: '…' } }).detail).toBe(
      'Its script cannot be a rule as it is: a series WATA reads only in backtests.',
    )
    expect(said({ verdict: 'may_repaint' })).toMatchObject({
      state: 'fail', detail: 'Its script may repaint, and was never tested on recorded bars as this rule runs it.',
    })
    expect(said({ verdict: 'may_repaint', as_rule: true }).detail).toBe(
      'Its script may repaint: its run test as this rule runs it had no alert to compare.',
    )
    expect(said({ verdict: 'to_change', as_rule: true })).toMatchObject({
      state: 'pass', detail: 'Its script can be a signal rule, tested on recorded bars as this rule runs it.',
    })
    // Being read, or made by the server first: nothing to hold back on yet, the server checks it again.
    expect(scriptAsRule(undefined).state).toBe('open')
    expect(scriptAsRule(null).detail).toBe('Its rule check is being made: the server makes it before the switch.')
  })
})

describe('what a rule still needs before it goes live', () => {
  const signalled = state({ last_alert_at: '2026-10-28T14:00:00Z' })
  const now = Date.parse('2026-10-29T09:00:00Z')

  it('says each thing missing in a few words, in the order of the checks', () => {
    const made = Date.parse('2026-10-21T20:40:00Z')
    expect(stillNeeds(rule(), state(), null, made, ZONE, { ...READY, verdict: 'needs_alerts' })).toEqual([
      'a week in shadow', 'a first signal', 'a reference run', 'a script that can be a rule',
    ])
    const later = Date.parse('2026-10-26T09:00:00Z')
    expect(stillNeeds(rule(), signalled, edge({ n: 19 }), later, ZONE, READY)).toEqual(['2 more weekdays in shadow', '1 more paper trade'])
  })

  it('needs nothing once every check passes: what the server would hold it back for, and nothing else', () => {
    expect(stillNeeds(rule(), signalled, edge(), now, ZONE, READY)).toEqual([])
    // A newer version of its script holds nothing back.
    expect(stillNeeds(rule({ latest: { script: 6, libraries: {} } }), signalled, edge(), now, ZONE, READY)).toEqual([])
  })

  it('says what its reference, its trades or its engine lack', () => {
    const needs = (of: EdgeOwner | null | undefined, running = signalled, check = READY) => stillNeeds(rule(), running, of, now, ZONE, check)
    expect(needs(undefined)).toEqual(['Edge Watch’s word on its paper trades'])
    expect(needs(edge({ verdict: 'no_model' }))).toEqual(['a longer reference run'])
    expect(needs(edge({ verdict: 'no_edge_over_random' }))).toEqual(['a reference that beats random entries'])
    expect(needs(edge({ rule_differs: ['script'] }))).toEqual(['a new reference run'])
    expect(needs(edge({ verdict: 'broken' }))).toEqual(['paper trades like its reference’s'])
    // Judged before it has the trades it takes: more of them are not what it lacks.
    expect(needs(edge({ verdict: 'broken', n: 12 }))).toEqual(['paper trades like its reference’s'])
    expect(needs(edge({ verdict: 'watch', rank: 3, n: 12 }))).toEqual(['paper trades like its reference’s'])
    // Too early to tell: the next ones will.
    expect(needs(edge({ verdict: 'too_early', rank: 3, n: 7 }))).toEqual(['13 more paper trades'])
    expect(needs(edge(), { ...signalled, state: 'error', detail: 'Boom' })).toEqual(['a run without fault'])
    expect(needs(edge(), signalled, { ...READY, verdict: 'repaints' })).toEqual(['a script that does not repaint'])
    expect(needs(edge(), signalled, { ...READY, verdict: 'may_repaint' })).toEqual(['a test of its script'])
  })

  it('wants its rule check while it is not made: the server makes it before the switch, and may hold it back', () => {
    expect(stillNeeds(rule(), signalled, edge(), now, ZONE, null)).toEqual(['its rule check'])
    expect(stillNeeds(rule(), signalled, edge({ n: 19 }), now, ZONE, null)).toEqual(['1 more paper trade', 'its rule check'])
  })

  it('says them as one sentence, the first of them where there is room for no more', () => {
    expect(needsSaid(['a first signal'])).toBe('To go live: a first signal')
    expect(needsSaid(['a week in shadow', 'a first signal'])).toBe('To go live: a week in shadow and a first signal')
    expect(needsSaid(['a week in shadow', 'a first signal', 'a reference run'])).toBe('To go live: a week in shadow, a first signal and a reference run')
    expect(needsSaid(['a week in shadow', 'a first signal', 'a reference run', 'a test of its script'], 2))
      .toBe('To go live: a week in shadow, a first signal and 2 more')
  })
})
