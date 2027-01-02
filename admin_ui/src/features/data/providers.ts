import { formatNumber } from 'ioiti-ui'

import type {
  CapitalQuoteFilesFigures,
  CapitalSettings,
  CatalogEntry,
  DataProvider,
  DataProviders,
  JsonObject,
  JsonValue,
  PriceCoverage,
  PriceKeepStatus,
  RecorderSettings,
} from '@/lib/types'

/**
 * What the Providers pages say and check, as plain functions tested without
 * a page: which providers are listed and which are offered to be switched
 * on, and what the price recorder's dialog writes back, refuses and warns of.
 */

export const KIND_LABELS: Record<CatalogEntry['kind'], string> = {
  live: 'Live stream',
  download: 'Downloaded history',
}

export const PROVIDER_NAMES: Record<string, string> = {
  saxo: 'Saxo Bank',
  dukascopy: 'Dukascopy',
  capital: 'Capital.com',
}

/** The providers on the page: switched on, or holding data. The others are offered by "Add provider". */
export function listedProviders(answer: DataProviders | undefined): DataProvider[] {
  return (answer?.items ?? []).filter((provider) => provider.active)
}

export type CatalogState = 'active' | 'available' | 'coming'

export interface CatalogItem {
  entry: CatalogEntry
  state: CatalogState
  provider?: DataProvider
}

/** Every provider WATA has code for, or will: what "Add provider" offers, and in what state each is. */
export function catalogItems(answer: DataProviders | undefined): CatalogItem[] {
  return (answer?.catalog ?? []).map((entry) => {
    const provider = answer?.items.find((item) => item.id === entry.id)
    const state: CatalogState = !entry.available ? 'coming' : provider?.active ? 'active' : 'available'
    return { entry, state, provider }
  })
}

// ── the price recorder's settings ──

export const RECORDER_KEYS = [
  'enabled',
  'record_volume',
  'max_instruments',
  'refresh_interval_seconds',
  'refresh_rate_ms',
  'retention_months',
  'alert_after_seconds',
  'instruments',
] as const

const same = (a: JsonValue | undefined, b: JsonValue | undefined) => JSON.stringify(a) === JSON.stringify(b)

/**
 * What a dialog shows: the section as it is on disk, each setting it leaves
 * out at its default. A number field with nothing in it could not be saved.
 */
function draftOf(section: JsonObject, defaults: object, keys: readonly string[]): JsonObject {
  const known = defaults as Record<string, unknown>
  const draft: JsonObject = {}
  for (const key of keys) {
    draft[key] = (key in section ? section[key] : known[key]) as JsonValue
  }
  return draft
}

/**
 * The section written back: the one on disk, with the settings the dialog
 * changed. A setting the file leaves out stays out while it keeps its default:
 * the file says what someone chose, and a default changed in a later version
 * still applies to it. Anything the dialog does not know of is kept.
 */
function sectionWith(onDisk: JsonObject, draft: JsonObject, defaults: object, keys: readonly string[]): JsonObject {
  const known = defaults as Record<string, unknown>
  const saved: JsonObject = { ...onDisk }
  for (const key of keys) {
    if (key in onDisk || !same(draft[key], known[key] as JsonValue)) saved[key] = draft[key]
  }
  return saved
}

export function recorderDraft(section: JsonObject, defaults: RecorderSettings): JsonObject {
  return draftOf(section, defaults, RECORDER_KEYS)
}

export function sectionToSave(onDisk: JsonObject, draft: JsonObject, defaults: RecorderSettings): JsonObject {
  return sectionWith(onDisk, draft, defaults, RECORDER_KEYS)
}

/**
 * What is wrong with the instruments typed, refused before anything is sent:
 * two under one label, or one twice, would each be recorded as an index of
 * their own.
 */
export function instrumentProblems(instruments: JsonValue | undefined): string[] {
  if (!Array.isArray(instruments)) return []
  const problems: string[] = []
  const labels = new Set<string>()
  const keys = new Set<string>()
  instruments.forEach((entry, index) => {
    const row = `Instrument ${index + 1}`
    if (typeof entry !== 'object' || entry === null || Array.isArray(entry)) {
      problems.push(`${row} is not an instrument`)
      return
    }
    const { label, uic, asset_type: assetType } = entry
    if (typeof label !== 'string' || label.trim() === '') problems.push(`${row} needs a label`)
    if (typeof uic !== 'number' || !Number.isInteger(uic) || uic <= 0) problems.push(`${row} needs a UIC, a whole number`)
    if (typeof assetType !== 'string' || assetType.trim() === '') problems.push(`${row} needs an asset type`)
    if (typeof label === 'string' && label.trim() !== '') {
      if (labels.has(label)) problems.push(`Two instruments are labelled "${label}"`)
      labels.add(label)
    }
    if (typeof uic === 'number' && typeof assetType === 'string') {
      const key = `${uic} ${assetType}`
      if (keys.has(key)) problems.push(`UIC ${uic} as ${assetType} is listed twice`)
      keys.add(key)
    }
  })
  return problems
}

function labelsOf(instruments: JsonValue | undefined): Map<string, string> {
  const found = new Map<string, string>()
  if (!Array.isArray(instruments)) return found
  for (const entry of instruments) {
    if (typeof entry === 'object' && entry !== null && !Array.isArray(entry) && typeof entry.label === 'string') {
      found.set(entry.label, JSON.stringify(entry))
    }
  }
  return found
}

/**
 * What a save would do that cannot be taken back, or does more than it says:
 * said in the review, before the slide that saves.
 */
export function recorderWarnings(before: JsonObject, after: JsonObject, indices: readonly string[]): string[] {
  const warnings: string[] = []
  if (before.enabled === true && after.enabled === false) {
    warnings.push(
      'The recorder stops at its next start: the prices of the time it is off can never be fetched afterwards.',
    )
  }
  const kept = typeof after.retention_months === 'number' ? after.retention_months : 0
  const keptBefore = typeof before.retention_months === 'number' ? before.retention_months : 0
  if (kept > 0 && (keptBefore === 0 || kept < keptBefore)) {
    warnings.push(
      `Only ${kept} month${kept === 1 ? '' : 's'} kept: the bars of the months before, their coverage and their volume are deleted at the recorder's next refresh, for good.`,
    )
  }
  const beforeLabels = labelsOf(before.instruments)
  for (const [label, entry] of labelsOf(after.instruments)) {
    if (indices.includes(label) && beforeLabels.get(label) !== entry) {
      warnings.push(`"${label}" is the name of an index WATA trades: this instrument is recorded as that index, in place of the one the recorder finds itself.`)
    }
  }
  return warnings
}

// ── the Capital.com feed's settings ──

export const CAPITAL_KEYS = [
  'enabled',
  'environment',
  'instruments',
  'minute_volume',
  'day_files',
  'retention_months',
  'day_files_retention_days',
  'quote_files',
  'quote_files_retention_days',
  'alert_after_seconds',
] as const

/** Capital.com's limit of instruments in one subscription of its stream. */
export const CAPITAL_MAX_INSTRUMENTS = 40
const EPIC = /^[A-Z0-9][A-Z0-9_.]{0,63}$/
const LABEL = /^[a-z0-9][a-z0-9_-]{0,31}$/

export function capitalDraft(section: JsonObject, defaults: CapitalSettings): JsonObject {
  return draftOf(section, defaults, CAPITAL_KEYS)
}

export function capitalSectionToSave(onDisk: JsonObject, draft: JsonObject, defaults: CapitalSettings): JsonObject {
  return sectionWith(onDisk, draft, defaults, CAPITAL_KEYS)
}

function entries(instruments: JsonValue | undefined): { epic: unknown; label: unknown }[] {
  if (!Array.isArray(instruments)) return []
  return instruments.map((entry) =>
    typeof entry === 'object' && entry !== null && !Array.isArray(entry)
      ? { epic: entry.epic, label: entry.label }
      : { epic: undefined, label: undefined },
  )
}

/**
 * What is wrong with the instruments typed, refused before anything is sent,
 * as the feed would refuse it at its start: an epic of Capital.com, a label
 * of WATA's, each once.
 */
export function capitalInstrumentProblems(instruments: JsonValue | undefined): string[] {
  const rows = entries(instruments)
  const problems: string[] = []
  if (rows.length === 0) problems.push('At least one instrument: the Nasdaq is US100, labelled us100')
  if (rows.length > CAPITAL_MAX_INSTRUMENTS) problems.push(`${CAPITAL_MAX_INSTRUMENTS} instruments at most: Capital.com's limit`)
  const epics = new Set<string>()
  const labels = new Set<string>()
  rows.forEach(({ epic, label }, index) => {
    const row = `Instrument ${index + 1}`
    if (typeof epic !== 'string' || !EPIC.test(epic)) problems.push(`${row} needs an epic, Capital.com's name of it in capitals (US100)`)
    if (typeof label !== 'string' || !LABEL.test(label))
      problems.push(`${row} needs a label: lower-case letters, digits, - or _ (us100)`)
    if (typeof epic === 'string' && epic !== '') {
      if (epics.has(epic)) problems.push(`${epic} is listed twice`)
      epics.add(epic)
    }
    if (typeof label === 'string' && label !== '') {
      if (labels.has(label)) problems.push(`Two instruments are labelled "${label}"`)
      labels.add(label)
    }
  })
  return problems
}

function labelsByEpic(instruments: JsonValue | undefined): Map<string, string> {
  const found = new Map<string, string>()
  for (const { epic, label } of entries(instruments)) {
    if (typeof epic === 'string' && typeof label === 'string') found.set(epic, label)
  }
  return found
}

/** What the feed's writer of quote files did, in one line of "The stream now". */
export function quoteFilesSaid(figures: CapitalQuoteFilesFigures): string {
  if (!figures.enabled) return 'Not kept'
  if (figures.locked_out) return 'Not written: another feed holds the quote files'
  const parts = [`${formatNumber(figures.written_today ?? 0)} written today`]
  if (figures.error) parts.push(`the last write failed (${figures.error}): its quotes wait for the next`)
  const lost = (figures.dropped ?? 0) + (figures.failed ?? 0)
  if (lost > 0) parts.push(`${formatNumber(lost)} lost`)
  if ((figures.late ?? 0) > 0) parts.push(`${formatNumber(figures.late ?? 0)} too late for their day`)
  if (figures.last_finished) parts.push(`last day finished ${figures.last_finished}`)
  return parts.join(', ')
}

/** What a save would do that cannot be taken back, or does more than it says: said in the review. */
export function capitalWarnings(before: JsonObject, after: JsonObject): string[] {
  const warnings: string[] = []
  if (before.enabled === true && after.enabled === false) {
    warnings.push('The feed stops at its next start: the prices of the time it is off can never be fetched afterwards.')
  }
  if (before.environment !== after.environment && after.environment === 'live') {
    warnings.push('The key logs into the live account at the feed’s next start: it must be a key of that account.')
  }
  const kept = typeof after.retention_months === 'number' ? after.retention_months : 0
  const keptBefore = typeof before.retention_months === 'number' ? before.retention_months : 0
  if (kept > 0 && (keptBefore === 0 || kept < keptBefore)) {
    warnings.push(
      `Only ${kept} month${kept === 1 ? '' : 's'} kept in the database: the bars of the months before, their coverage and Capital.com's minutes are deleted at the feed's next start, for good. The day files stay.`,
    )
  }
  const files = typeof after.day_files_retention_days === 'number' ? after.day_files_retention_days : 0
  const filesBefore = typeof before.day_files_retention_days === 'number' ? before.day_files_retention_days : 0
  if (files > 0 && (filesBefore === 0 || files < filesBefore)) {
    warnings.push(
      `Only ${files} day${files === 1 ? '' : 's'} of day files kept: the older files are removed at the feed's next start and not written again. A backtest on files finds no price on those days.`,
    )
  }
  if (before.quote_files !== false && after.quote_files === false) {
    warnings.push('Quotes are no longer kept from the feed’s next start: those of the time it is off can never be had afterwards.')
  }
  const quotes = typeof after.quote_files_retention_days === 'number' ? after.quote_files_retention_days : 0
  const quotesBefore = typeof before.quote_files_retention_days === 'number' ? before.quote_files_retention_days : 0
  if (quotes > 0 && (quotesBefore === 0 || quotes < quotesBefore)) {
    warnings.push(
      `Only ${quotes} day${quotes === 1 ? '' : 's'} of quote files kept: the older files are removed at the feed's next start, for good.`,
    )
  }
  const beforeLabels = labelsByEpic(before.instruments)
  const afterLabels = labelsByEpic(after.instruments)
  for (const [epic, label] of beforeLabels) {
    const next = afterLabels.get(epic)
    if (next === undefined) warnings.push(`${epic} is no longer recorded from the feed's next start: what was recorded of it stays.`)
    else if (next !== label)
      warnings.push(
        `The day files and quote files of ${epic} go under "${next}" from the feed's next start; those written stay under "${label}".`,
      )
  }
  return warnings
}

// ── Dukascopy's history kept up to date by the service ──

/** How far back the service may be told to keep the history up to date, in days. */
export const KEEP_DAYS = [30, 60, 120, 250, 500]

/** How many days of every instrument's history may be kept on the disk (0: every day). */
export const RETAIN_DAYS = [0, 365, 730, 1095, 1825]

/** The choices of the days kept on the disk: never fewer than those kept up to date, which would be fetched again. */
export function retainChoices(keep: PriceKeepStatus): { value: string; label: string }[] {
  const days = [...new Set([...RETAIN_DAYS, keep.retain_days])].filter((value) => value === 0 || value >= keep.days)
  return days.sort((a, b) => (a === 0 ? 1 : b === 0 ? -1 : a - b)).map((value) => ({
    value: String(value),
    label: value === 0 ? 'Every day' : `${value} days`,
  }))
}

/**
 * How far a download is, in the days of its period the market was open: those that need nothing more. None where
 * the days read do not hold that period.
 */
export function fetchProgress({
  from,
  to,
  days,
  fetch,
}: Pick<PriceCoverage, 'from' | 'to' | 'days' | 'fetch'>): { fetched: number; days: number } | null {
  if (!fetch.from || !fetch.to || fetch.from < from || fetch.to > to) return null
  const asked = days.filter((day) => day.state !== 'closed' && day.day >= fetch.from! && day.day <= fetch.to!)
  if (asked.length === 0) return null
  return { fetched: asked.filter((day) => day.state !== 'missing' && day.state !== 'incomplete').length, days: asked.length }
}

export function keepSentence(keep: PriceKeepStatus, formatMoment: (iso: string) => string): string {
  const missing = `${keep.missing} day${keep.missing === 1 ? '' : 's'}`
  switch (keep.state) {
    case 'off':
      return 'Prices are fetched only when asked for below.'
    case 'fetching':
      return `Fetching: ${missing} still to complete.`
    case 'up_to_date':
      return 'Up to date. The day that ends is fetched during the night.'
    case 'waiting_for_close':
      return `${missing} to fetch, once the market has closed: nothing is downloaded while WATA may be trading.`
    case 'backing_off':
      return (
        `${missing} to fetch. The source stopped answering ${keep.failures} time${keep.failures === 1 ? '' : 's'} in a row: ` +
        `left alone until ${keep.next_at ? formatMoment(keep.next_at) : 'later'}.`
      )
    case 'pausing':
      return `${missing} to fetch. Next download ${keep.next_at ? `at ${formatMoment(keep.next_at)}` : 'shortly'}: a few days at a time.`
    case 'due':
      return `${missing} to fetch: the next download starts within a minute.`
  }
}
