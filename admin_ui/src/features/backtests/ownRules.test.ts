import { describe, expect, it } from 'vitest'

import type { BacktestField } from '@/lib/types'
import { FIELDS, OPTIONS } from '@/test/backtests'
import { limit, LIMIT_FIELDS, LIMITED, PARTED, PARTS_FIELDS } from '@/test/twins'

import { backtestProblems, changesOf, newBacktestDraft } from './form'
import type { AxisDraft } from './form'
import { showValue } from './model'
import { choiceLabel, limitSaid, ownRulesOf, restStop, ruleHints, settingShown, valuesSaid } from './ownRules'

const fields: BacktestField[] = [...FIELDS, ...LIMIT_FIELDS, ...PARTS_FIELDS]
const options = { ...OPTIONS, fields }

function draft(changes: Record<string, string>, axes: AxisDraft[] = []) {
  const period = { from: '2026-10-13', to: '2026-10-19' }
  return { ...newBacktestDraft(options, undefined, 'capital/US100', period), sourceKind: 'journal' as const, changes, axes, sweep: axes.length > 0 }
}

const value = (values: Record<string, string>) => (name: string) => values[name] ?? ''

describe('the settings of a rule', () => {
  it('show once it is on, and the result of the rest only when its stop goes there', () => {
    expect(settingShown('stoploss_percent', value({}))).toBe(true)
    expect(settingShown('limit_reference', value({ limit_reference: 'off' }))).toBe(true)
    expect(settingShown('limit_wait_seconds', value({ limit_reference: 'off' }))).toBe(false)
    expect(settingShown('limit_wait_seconds', value({ limit_reference: 'ask' }))).toBe(true)
    expect(settingShown('rest_stop', value({ first_target_percent: '0' }))).toBe(false)
    expect(settingShown('rest_stop', value({ first_target_percent: '4' }))).toBe(true)
    expect(settingShown('rest_stop_percent', value({ first_target_percent: '4', rest_stop: 'price_paid' }))).toBe(false)
    expect(settingShown('rest_stop_percent', value({ first_target_percent: '4', rest_stop: 'result' }))).toBe(true)
  })

  it('are sent only while it is on, the limit itself even at the ask', () => {
    expect(changesOf(draft({ limit_reference: 'ask', limit_percent: '0', limit_wait_seconds: '20' }), fields)).toEqual({ limit_reference: 'ask', limit_percent: 0, limit_wait_seconds: 20 })
    expect(changesOf(draft({ limit_percent: '1', limit_wait_seconds: '20' }), fields)).toEqual({})
    expect(changesOf(draft({ first_target_percent: '4', first_share_percent: '50', rest_stop: 'result', rest_stop_percent: '1' }), fields)).toEqual({
      first_target_percent: 4, rest_stop: 'result', rest_stop_percent: 1,
    })
  })

  it('stop a request that says no limit, or that tries values of a rule that is off', () => {
    const said = (changes: Record<string, string>, axes: AxisDraft[] = []) => backtestProblems(draft(changes, axes), options, null).filter((one) => /limit:|rule on/.test(one))
    const axis = (name: string, values: string): AxisDraft => ({ kind: 'setting', name, values })
    expect(said({ limit_reference: 'ask' })).toEqual(['Say the limit: how far over the ask, in percent (0 for the ask itself).'])
    expect(said({ limit_reference: 'ask', limit_percent: '0' })).toEqual([])
    expect(said({ limit_reference: 'ask' }, [axis('limit_percent', '0, 0.5')])).toEqual([])
    expect(said({}, [axis('limit_wait_seconds', '0, 20')])).toEqual(['Entries with a limit: put the rule on before trying several of its values.'])
    expect(said({}, [axis('first_target_percent', '3, 6'), axis('first_share_percent', '30, 50')])).toEqual([])
  })
})

describe('what a rule says', () => {
  it('names its choices in words, and leaves the others', () => {
    expect(choiceLabel('rest_stop', 'price_paid')).toBe('To the price paid')
    expect(choiceLabel('stop_fill', 'worst')).toBe('worst')
    expect(showValue('ask', LIMIT_FIELDS[0])).toBe('From the ask when it is sent')
    expect(ownRulesOf(['capital', 'limit_percent', 'limit_wait_seconds'])).toEqual(['limit'])
  })

  it('warns where the day or the take-profit sells first', () => {
    const typed = value({ first_target_percent: '4', day_profit_target: '1.7', max_profit_percent: '60' })
    const warned = ruleHints('two_parts', typed).filter((hint) => hint.tone === 'warning')
    expect(warned.map((hint) => hint.text)).toEqual([expect.stringMatching(/^The day’s profit target \(1\.7 %\) is not above the first target \(4 %\)/)])
    expect(ruleHints('two_parts', value({ first_target_percent: '0' }))).toEqual([])
  })

  it('says that a limit is a model, and that one filled at once or not exists here only', () => {
    const texts = (wait: string) => ruleHints('limit', value({ limit_reference: 'ask', limit_wait_seconds: wait })).map((hint) => hint.text).join(' ')
    expect(texts('0')).toMatch(/is a model.*exists here only.*about every 30 s.*without a position/)
    expect(texts('20')).not.toMatch(/exists here only/)
  })

  it('says its values in one line', () => {
    expect(valuesSaid('limit', LIMITED.values)).toBe('A limit 0.50% over the ask, waited for 20 s, nothing bought then.')
    expect(valuesSaid('limit', { limit_reference: 'index', limit_percent: 0, limit_unfilled: 'market', limit_paid: 'limit' })).toBe(
      'A limit at the ask the index says, filled at once or not at all, bought at the market then, every fill paid at the limit.',
    )
    expect(valuesSaid('two_parts', { first_target_percent: 4, first_share_percent: 30, rest_stop: 'result', rest_stop_percent: 1 })).toBe(
      '30% of the turbos sold at +4.00%, the rest’s stop then goes to +1.00%.',
    )
    expect(valuesSaid('two_parts', { first_target_percent: 4, rest_stop: 'unchanged' })).toBe('50% of the turbos sold at +4.00%, the rest keeps its stop.')
  })
})

describe('what a trade says of it', () => {
  it('says how a limit was filled, or why it was not', () => {
    expect(limitSaid(limit())).toBe('Limit 10.45, counted from the ask 10.4: filled while it waited')
    expect(limitSaid(limit({ filled: null, ended: 'signal' }))).toBe('Limit 10.45, counted from the ask 10.4: not reached when another signal came, the least offered 10.44')
    expect(limitSaid(limit({ filled: null, ended: 'wait', least: null, then: 'market' }))).toMatch(/not reached when its wait was over, nothing offered; bought at the market then$/)
  })

  it('moves the stop of the rest, never lower than the position’s own', () => {
    const settings = { stoploss_percent: -15, rest_stop: 'price_paid', rest_stop_percent: 0 }
    expect(restStop(PARTED, settings)).toEqual({ from: PARTED.parts![0].filled_at, price: 10.48, percent: 0 })
    expect(restStop(PARTED, { ...settings, rest_stop: 'result', rest_stop_percent: -5 })?.price).toBeCloseTo(9.956, 6)
    expect(restStop(PARTED, { ...settings, rest_stop: 'result', rest_stop_percent: -20 })).toBeNull()
    expect(restStop(PARTED, { ...settings, rest_stop: 'unchanged' })).toBeNull()
    expect(restStop({ ...PARTED, parts: undefined }, settings)).toBeNull()
  })
})
