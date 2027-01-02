import { describe, expect, it } from 'vitest'

import type {
  CapitalSettings,
  DataProvider,
  DataProviders,
  JsonObject,
  PriceCoverageDay,
  PriceKeepStatus,
  RecorderSettings,
} from '@/lib/types'

import {
  capitalDraft,
  capitalInstrumentProblems,
  capitalSectionToSave,
  capitalWarnings,
  catalogItems,
  fetchProgress,
  instrumentProblems,
  keepSentence,
  listedProviders,
  quoteFilesSaid,
  recorderDraft,
  recorderWarnings,
  sectionToSave,
} from './providers'

const DEFAULTS: RecorderSettings = {
  enabled: false, record_volume: false, max_instruments: 150, refresh_interval_seconds: 300, refresh_rate_ms: 1000,
  retention_months: 0, alert_after_seconds: 300, instruments: [],
}

function provider(changes: Partial<DataProvider>): DataProvider {
  return {
    id: 'saxo', name: 'Saxo Bank', kind: 'live', available: true, description: '', status: 'ok', detail: '',
    enabled: true, active: true, assets: 7, first_t: null, last_t: null, first_day: null, last_day: null, configurable: true, ...changes,
  }
}

const CATALOG = [
  { id: 'saxo', name: 'Saxo Bank', kind: 'live' as const, available: true, description: '' },
  { id: 'dukascopy', name: 'Dukascopy', kind: 'download' as const, available: true, description: '' },
  { id: 'capital', name: 'Capital.com', kind: 'live' as const, available: false, description: '' },
]

describe('the providers listed, and those offered', () => {
  const answer: DataProviders = {
    items: [provider({}), provider({ id: 'dukascopy', name: 'Dukascopy', kind: 'download', active: false, assets: 0 })],
    catalog: CATALOG,
    timezone: 'Europe/Paris',
  }

  it('lists those switched on or holding data', () => {
    expect(listedProviders(answer).map((item) => item.id)).toEqual(['saxo'])
    expect(listedProviders(undefined)).toEqual([])
  })

  it('offers the others, and says which is to come', () => {
    expect(catalogItems(answer).map((item) => [item.entry.id, item.state])).toEqual([
      ['saxo', 'active'], ['dukascopy', 'available'], ['capital', 'coming'],
    ])
  })
})

describe('the price recorder’s settings', () => {
  it('are shown as on disk, each one left out at its default', () => {
    expect(recorderDraft({ enabled: true, max_instruments: 80 }, DEFAULTS)).toEqual({ ...DEFAULTS, enabled: true, max_instruments: 80 })
  })

  it('are written back as on disk, with what was changed and nothing else', () => {
    const onDisk: JsonObject = { enabled: true, comment: 'kept as it is' }
    const draft = { ...recorderDraft(onDisk, DEFAULTS), record_volume: true }

    expect(sectionToSave(onDisk, draft, DEFAULTS)).toEqual({ enabled: true, comment: 'kept as it is', record_volume: true })
  })

  it('keep a setting that was on disk even at its default', () => {
    const onDisk: JsonObject = { enabled: true, max_instruments: 80 }
    const draft = { ...recorderDraft(onDisk, DEFAULTS), max_instruments: 150 }

    expect(sectionToSave(onDisk, draft, DEFAULTS)).toEqual({ enabled: true, max_instruments: 150 })
  })

  it('are written in full for a section that was not there', () => {
    const draft = { ...recorderDraft({}, DEFAULTS), enabled: true }

    expect(sectionToSave({}, draft, DEFAULTS)).toEqual({ enabled: true })
  })
})

describe('the instruments recorded besides the turbos', () => {
  it('are refused when one lacks what identifies it', () => {
    expect(instrumentProblems([{ label: '', uic: null, asset_type: 'CfdOnIndex' }])).toEqual([
      'Instrument 1 needs a label',
      'Instrument 1 needs a UIC, a whole number',
    ])
    expect(instrumentProblems([{ label: 'dax', uic: 4.5, asset_type: '' }])).toEqual([
      'Instrument 1 needs a UIC, a whole number',
      'Instrument 1 needs an asset type',
    ])
  })

  it('are refused under one label twice, or one instrument twice', () => {
    expect(
      instrumentProblems([
        { label: 'dax', uic: 1, asset_type: 'CfdOnIndex' },
        { label: 'dax', uic: 2, asset_type: 'CfdOnIndex' },
        { label: 'dax2', uic: 1, asset_type: 'CfdOnIndex' },
      ]),
    ).toEqual(['Two instruments are labelled "dax"', 'UIC 1 as CfdOnIndex is listed twice'])
  })

  it('are accepted when each is itself', () => {
    expect(instrumentProblems([{ label: 'us100', uic: 4913, asset_type: 'CfdOnIndex' }])).toEqual([])
    expect(instrumentProblems(undefined)).toEqual([])
  })
})

describe('what a save says before it is confirmed', () => {
  const before = recorderDraft({ enabled: true, retention_months: 0 }, DEFAULTS)

  it('says that prices are lost while the recorder is off', () => {
    expect(recorderWarnings(before, { ...before, enabled: false }, [])).toEqual([
      'The recorder stops at its next start: the prices of the time it is off can never be fetched afterwards.',
    ])
  })

  it('says that a retention deletes the months before it, and only when it shortens', () => {
    expect(recorderWarnings(before, { ...before, retention_months: 6 }, [])[0]).toMatch(/^Only 6 months kept: .* for good\.$/)
    expect(recorderWarnings({ ...before, retention_months: 6 }, { ...before, retention_months: 12 }, [])).toEqual([])
  })

  it('says that an instrument labelled like an index WATA trades replaces it', () => {
    const after = { ...before, instruments: [{ label: 'us100', uic: 4913, asset_type: 'CfdOnIndex' }] }

    expect(recorderWarnings(before, after, ['us100'])).toEqual([
      '"us100" is the name of an index WATA trades: this instrument is recorded as that index, in place of the one the recorder finds itself.',
    ])
    // Already so before: nothing new is said.
    expect(recorderWarnings(after, after, ['us100'])).toEqual([])
  })

  it('says nothing of a change that can be taken back', () => {
    expect(recorderWarnings(before, { ...before, record_volume: true, max_instruments: 80 }, ['us100'])).toEqual([])
  })
})

describe('the Capital.com feed’s settings', () => {
  const CAPITAL: CapitalSettings = {
    enabled: false, environment: 'demo', instruments: [{ epic: 'US100', label: 'us100' }], minute_volume: true,
    day_files: true, retention_months: 0, day_files_retention_days: 0, quote_files: true, quote_files_retention_days: 0,
    alert_after_seconds: 300,
  }

  it('show what the file leaves out at its default, and save only what was chosen', () => {
    const draft = capitalDraft({ enabled: true, extra: 1 }, CAPITAL)
    expect(draft).toEqual({ ...CAPITAL, enabled: true })

    const saved = capitalSectionToSave({ enabled: true, extra: 1 }, { ...draft, environment: 'live' }, CAPITAL)
    expect(saved).toEqual({ enabled: true, extra: 1, environment: 'live' })
  })

  it('refuse what the feed would refuse: an epic of capitals, a label of WATA, each once', () => {
    expect(capitalInstrumentProblems([{ epic: 'US100', label: 'us100' }])).toEqual([])
    expect(capitalInstrumentProblems([])).toEqual(['At least one instrument: the Nasdaq is US100, labelled us100'])
    expect(capitalInstrumentProblems([{ epic: 'us100', label: 'US 100' }])).toEqual([
      "Instrument 1 needs an epic, Capital.com's name of it in capitals (US100)",
      'Instrument 1 needs a label: lower-case letters, digits, - or _ (us100)',
    ])
    expect(capitalInstrumentProblems([{ epic: 'US100', label: 'a' }, { epic: 'US100', label: 'a' }])).toEqual([
      'US100 is listed twice', 'Two instruments are labelled "a"',
    ])
    expect(capitalInstrumentProblems(Array.from({ length: 41 }, (_, index) => ({ epic: `E${index}`, label: `e${index}` })))).toEqual([
      "40 instruments at most: Capital.com's limit",
    ])
  })

  it('warn of what cannot be taken back, or does more than it says', () => {
    const before: JsonObject = { enabled: true, environment: 'demo', retention_months: 0, instruments: [{ epic: 'US100', label: 'us100' }, { epic: 'US500', label: 'us500' }] }

    expect(capitalWarnings(before, before)).toEqual([])
    expect(capitalWarnings(before, { ...before, enabled: false })[0]).toMatch(/can never be fetched afterwards/)
    expect(capitalWarnings(before, { ...before, environment: 'live' })[0]).toMatch(/live account/)
    expect(capitalWarnings(before, { ...before, retention_months: 3 })[0]).toMatch(/Only 3 months kept in the database/)
    expect(capitalWarnings(before, { ...before, instruments: [{ epic: 'US100', label: 'nas100' }] })).toEqual([
      'The day files and quote files of US100 go under "nas100" from the feed\'s next start; those written stay under "us100".',
      "US500 is no longer recorded from the feed's next start: what was recorded of it stays.",
    ])
  })

  it('warn when quotes stop being kept, or fewer days of them are', () => {
    const before: JsonObject = { enabled: true, quote_files: true, quote_files_retention_days: 0, instruments: [] }

    expect(capitalWarnings(before, { ...before, quote_files: false })).toEqual([
      'Quotes are no longer kept from the feed’s next start: those of the time it is off can never be had afterwards.',
    ])
    expect(capitalWarnings(before, { ...before, quote_files_retention_days: 30 })).toEqual([
      "Only 30 days of quote files kept: the older files are removed at the feed's next start, for good.",
    ])
    // Kept longer, or switched on: nothing to warn of.
    expect(capitalWarnings({ ...before, quote_files_retention_days: 30 }, { ...before, quote_files_retention_days: 60 })).toEqual([])
    expect(capitalWarnings({ ...before, quote_files: false }, before)).toEqual([])
  })

  it('say in one line what the quote files did', () => {
    expect(quoteFilesSaid({ enabled: false })).toBe('Not kept')
    expect(quoteFilesSaid({ enabled: true, locked_out: true })).toBe('Not written: another feed holds the quote files')
    expect(quoteFilesSaid({ enabled: true, written_today: 1234, dropped: 0, failed: 0, late: 0, last_finished: null })).toBe(
      '1,234 written today',
    )
    expect(
      quoteFilesSaid({
        enabled: true, written_today: 10, error: 'OSError: No space left on device', dropped: 2, failed: 1, late: 3, last_finished: '2026-11-18',
      }),
    ).toBe(
      '10 written today, the last write failed (OSError: No space left on device): its quotes wait for the next, 3 lost, 3 too late for their day, last day finished 2026-11-18',
    )
  })
})

describe('how far a download is', () => {
  const progress = (states: Record<string, PriceCoverageDay['state']>, asked: { from?: string; to?: string }) =>
    fetchProgress({
      from: '2026-10-05', to: '2026-10-11',
      days: Object.entries(states).map(([day, state]) => ({ day, state, hours: 0, hours_expected: 24 })),
      fetch: { state: 'running', lines: [], ...asked },
    })

  it('counts the days of its period that need nothing more, the closed ones left out', () => {
    const states = {
      '2026-10-05': 'missing', '2026-10-06': 'ready', '2026-10-07': 'partial', '2026-10-08': 'unavailable',
      '2026-10-09': 'incomplete', '2026-10-10': 'closed', '2026-10-11': 'closed',
    } as const
    expect(progress(states, { from: '2026-10-06', to: '2026-10-11' })).toEqual({ fetched: 3, days: 4 })
  })

  it('is not known of a period the days read do not hold, nor of one without a day', () => {
    expect(progress({ '2026-10-05': 'ready' }, { from: '2026-09-01', to: '2026-10-05' })).toBeNull()
    expect(progress({ '2026-10-05': 'ready' }, { from: '2026-10-05', to: '2026-10-12' })).toBeNull()
    expect(progress({ '2026-10-10': 'closed' }, { from: '2026-10-10', to: '2026-10-10' })).toBeNull()
    expect(progress({ '2026-10-05': 'ready' }, {})).toBeNull()
  })
})

describe('prices kept up to date by the service', () => {
  const keep = (changes: Partial<PriceKeepStatus>): PriceKeepStatus => ({
    enabled: true, days: 120, state: 'due', missing: 12, settled: 0, failures: 0, next_at: null, retain_days: 0, limits: { days: 730, retain_days: 3650 },
    ...changes,
  })
  const moment = (iso: string) => iso.slice(11, 16)

  it('says what it is doing, or waiting for', () => {
    expect(keepSentence(keep({ enabled: false, state: 'off' }), moment)).toBe('Prices are fetched only when asked for below.')
    expect(keepSentence(keep({ state: 'fetching' }), moment)).toBe('Fetching: 12 days still to complete.')
    expect(keepSentence(keep({ state: 'up_to_date', missing: 0 }), moment)).toMatch(/^Up to date/)
    expect(keepSentence(keep({ state: 'waiting_for_close', missing: 1 }), moment)).toBe(
      '1 day to fetch, once the market has closed: nothing is downloaded while WATA may be trading.',
    )
    expect(keepSentence(keep({ state: 'pausing', next_at: '2026-10-13T02:05:00Z' }), moment)).toBe(
      '12 days to fetch. Next download at 02:05: a few days at a time.',
    )
    expect(keepSentence(keep({ state: 'due' }), moment)).toBe('12 days to fetch: the next download starts within a minute.')
  })

  it('says how long the source is left alone after it stopped answering', () => {
    expect(keepSentence(keep({ state: 'backing_off', failures: 1, next_at: '2026-10-13T02:00:00Z' }), moment)).toBe(
      '12 days to fetch. The source stopped answering 1 time in a row: left alone until 02:00.',
    )
    expect(keepSentence(keep({ state: 'backing_off', failures: 3, next_at: null }), moment)).toContain('3 times in a row: left alone until later.')
  })
})
