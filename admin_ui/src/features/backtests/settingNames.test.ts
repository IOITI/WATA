import { readFileSync } from 'node:fs'
import { join } from 'node:path'

import { describe, expect, it } from 'vitest'

import { matches, searchedAs, SHORT, shortName } from './settingNames'

// The server's table of a backtest's settings: what the form is made of.
const TABLE = readFileSync(join(import.meta.dirname, '../../../../internal/backtest/settings/fields.go'), 'utf8')
const SETTINGS = [...TABLE.matchAll(/\{Name: "([a-z0-9_]+)", Group: /g)].map((found) => found[1])

describe('the short names of the settings', () => {
  it('has one for each setting of the server, and for nothing else', () => {
    expect(SETTINGS.length).toBeGreaterThan(50)
    expect(Object.keys(SHORT).toSorted()).toEqual(SETTINGS.toSorted())
  })

  it('has room in a name, and tells each setting from the others', () => {
    const names = Object.values(SHORT)
    expect(new Set(names).size).toBe(names.length)
    expect(names.filter((name) => name.length > 24)).toEqual([])
    // What a name is cut at (runName.ts).
    expect(names.filter((name) => /[,:]/.test(name))).toEqual([])
  })

  it('says a setting it does not know by its label', () => {
    expect(shortName({ name: 'added_later', label: 'Added later' })).toBe('Added later')
  })
})

describe('a setting looked for', () => {
  const stop = searchedAs({ name: 'stoploss_percent', label: 'Stop-loss' }, 'What sells a position')

  it('is found by the beginnings of its words, whatever the order, the case and the hyphens', () => {
    for (const typed of ['stop', 'STOP-LOSS', 'loss stop', 'stoploss', 'sells', '']) expect(matches(stop, typed), typed).toBe(true)
    for (const typed of ['take', 'stop take', 'oss']) expect(matches(stop, typed), typed).toBe(false)
  })
})
