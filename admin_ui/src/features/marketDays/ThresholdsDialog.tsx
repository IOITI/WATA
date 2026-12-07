// The Market days page's own settings (GET|PUT /api/market-days/settings): the thresholds a session's type is read
// with, the fewest sessions a cell of the matrix is judged from, and the windows of a session. Beside them, the
// thresholds the sessions kept would suggest (GET /api/market-days/calibration): taken into the form, then saved or
// not. A type is read again from the stored figures each time: saving thresholds rewrites nothing; other windows are
// computed again from the bars. Nothing here is config.json's, and nothing trades.

import { useQuery } from '@tanstack/react-query'
import {
  Button,
  Dialog,
  ErrorText,
  Field,
  Input,
  NumberInput,
  QueryState,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'

import { api } from '@/lib/api'
import type { MarketDayCalibration, MarketDayFrequencies, MarketDaySettings, MarketDaySettingsBody, MarketDayWindow } from '@/lib/types'

import { cityOf, SHAPE_LABELS, SHAPES, SIZE_LABELS, SIZES } from './marketDays'
import { MARKET_DAY_SETTINGS_QUERY, MARKET_DAYS_KEY, marketDayCalibrationQuery } from './marketDaysQuery'

function Frequencies({ current, suggested }: { current: MarketDayFrequencies; suggested: MarketDayFrequencies }) {
  const rows = [
    ...SHAPES.map((shape) => ({ name: SHAPE_LABELS[shape], now: current.shapes[shape] ?? 0, then: suggested.shapes[shape] ?? 0 })),
    ...SIZES.map((size) => ({ name: SIZE_LABELS[size], now: current.sizes[size] ?? 0, then: suggested.sizes[size] ?? 0 })),
  ]
  return (
    <Table aria-label="What each set of thresholds calls the same sessions" density="tight">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Type</TableHeaderCell>
          <TableHeaderCell numeric>In force</TableHeaderCell>
          <TableHeaderCell numeric>Suggested</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {rows.map((row) => (
          <TableRow key={row.name}>
            <TableHeaderCell scope="row">{row.name}</TableHeaderCell>
            <TableCell numeric>{row.now}</TableCell>
            <TableCell numeric>{row.then}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

/** What the form holds: the settings as they were read, until something is changed. */
interface Form {
  values: Record<string, number | null>
  minimum: number | null
  coverage: number | null
  windows: MarketDayWindow[]
  /** Windows written here are sent; otherwise the rules' own hours are followed. */
  custom: boolean
}

function formOf(settings: MarketDaySettings): Form {
  return {
    values: Object.fromEntries(settings.thresholds.map((threshold) => [threshold.name, threshold.value])),
    minimum: settings.minimum_days,
    coverage: settings.min_coverage,
    windows: settings.windows,
    custom: settings.custom_windows,
  }
}

function isComplete(form: Form, settings: MarketDaySettings): boolean {
  return form.minimum !== null && form.coverage !== null && settings.thresholds.every((threshold) => form.values[threshold.name] !== null)
}

function bodyOf(form: Form, settings: MarketDaySettings): MarketDaySettingsBody {
  const changed: Record<string, number> = {}
  for (const threshold of settings.thresholds) {
    const value = form.values[threshold.name]
    if (value !== null && value !== undefined && value !== threshold.default) changed[threshold.name] = value
  }
  return {
    revision: settings.revision,
    thresholds: changed,
    minimum_days: form.minimum ?? settings.minimum_days,
    min_coverage: form.coverage ?? settings.min_coverage,
    windows: form.custom ? form.windows : null,
  }
}

function SettingsFields({
  settings,
  calibration,
  form,
  change,
}: {
  settings: MarketDaySettings
  calibration: MarketDayCalibration | undefined
  form: Form
  change: (next: Partial<Form>) => void
}) {
  const suggested = calibration?.suggested ?? null
  const setValue = (name: string, value: number | null) => change({ values: { ...form.values, [name]: value } })
  const setWindow = (name: string, next: Partial<MarketDayWindow>) =>
    change({ windows: form.windows.map((window) => (window.name === name ? { ...window, ...next } : window)), custom: true })

  return (
    <div className="flex flex-col gap-6 text-sm">
      <section className="space-y-3" aria-labelledby="thresholds-suggested">
        <h3 id="thresholds-suggested" className="font-medium text-foreground">
          What the sessions kept suggest
        </h3>
        {!calibration ? (
          <p className="text-muted-foreground">Reading the sessions…</p>
        ) : suggested ? (
          <>
            <p className="leading-relaxed text-muted-foreground">
              Read from the {calibration.current.frequencies.typed} typed sessions of {calibration.asset}: a quarter of them
              quiet and a quarter expansions, the straightest three in ten candidates for a trend and the least straight
              three in ten for a range. Take them into the form, look at what they change, then save or not: once saved
              they stay until you change them, so that a type means the same next month.
            </p>
            <Frequencies current={calibration.current.frequencies} suggested={suggested.frequencies} />
            <div>
              <Button variant="outline" size="sm" onClick={() => change({ values: { ...form.values, ...suggested.changes } })}>
                Take the suggested values
              </Button>
            </div>
          </>
        ) : (
          <p className="leading-relaxed text-muted-foreground">
            A suggestion needs {calibration.least} typed sessions of one index: {calibration.asset} has{' '}
            {calibration.current.frequencies.typed}. Until then the defaults stand.
          </p>
        )}
      </section>

      <section className="space-y-3" aria-labelledby="thresholds-types">
        <h3 id="thresholds-types" className="font-medium text-foreground">
          The thresholds of a type
        </h3>
        <div className="grid gap-x-6 gap-y-4 sm:grid-cols-2">
          {settings.thresholds.map((threshold) => {
            const hinted = suggested?.changes[threshold.name]
            const value = form.values[threshold.name]
            return (
              <Field
                key={threshold.name}
                label={threshold.what}
                description={`${value !== threshold.default ? 'Changed. ' : ''}Default ${threshold.default}${
                  hinted !== undefined ? `, suggested ${hinted}` : ''
                }; ${threshold.low} to ${threshold.high}`}
              >
                <NumberInput
                  value={value}
                  onChange={(next) => setValue(threshold.name, next)}
                  min={threshold.low}
                  max={threshold.high}
                  step={threshold.whole ? 1 : 0.05}
                  integer={threshold.whole}
                  error={value === null}
                />
              </Field>
            )
          })}
        </div>
        <div>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => change({ values: Object.fromEntries(settings.thresholds.map((threshold) => [threshold.name, threshold.default])) })}
          >
            Back to the defaults
          </Button>
        </div>
      </section>

      <section className="space-y-3" aria-labelledby="thresholds-matrix">
        <h3 id="thresholds-matrix" className="font-medium text-foreground">
          What counts
        </h3>
        <div className="grid gap-x-6 gap-y-4 sm:grid-cols-2">
          <Field
            label="Fewest sessions a cell of the matrix is judged from"
            description={`Under it a cell is greyed, never tinted, never tested; ${settings.minimum_days_bounds[0]} to ${settings.minimum_days_bounds[1]}`}
          >
            <NumberInput
              value={form.minimum}
              onChange={(minimum) => change({ minimum })}
              min={settings.minimum_days_bounds[0]}
              max={settings.minimum_days_bounds[1]}
              integer
              suffix="sessions"
              error={form.minimum === null}
            />
          </Field>
          <Field
            label="Share of its minutes a window needs a bar for"
            description={`Under it a window is too thin for a type; ${settings.min_coverage_bounds[0]} to ${settings.min_coverage_bounds[1]}`}
          >
            <NumberInput
              value={form.coverage}
              onChange={(coverage) => change({ coverage })}
              min={settings.min_coverage_bounds[0]}
              max={settings.min_coverage_bounds[1]}
              step={0.01}
              precision={2}
              error={form.coverage === null}
            />
          </Field>
        </div>
      </section>

      <section className="space-y-3" aria-labelledby="thresholds-windows">
        <h3 id="thresholds-windows" className="font-medium text-foreground">
          The windows of a session
        </h3>
        <p className="leading-relaxed text-muted-foreground">
          {form.custom
            ? 'Written here: they do not follow the trading hours of config.json.'
            : 'They follow the trading hours of config.json (market_hours), in the market’s own timezone, and the US open at 09:30 New York.'}{' '}
          Other hours are computed again from the bars, a few sessions at a time.
        </p>
        <ul className="space-y-3">
          {form.windows.map((window) => (
            <li key={window.name} className="grid items-end gap-3 sm:grid-cols-[1fr_8rem_8rem]">
              <p>
                <span className="block text-foreground">{window.label}</span>
                <span className="block text-xs text-muted-foreground">
                  {cityOf(window.timezone)} time
                  {window.end_timezone && window.end_timezone !== window.timezone ? `, its end ${cityOf(window.end_timezone)}'s` : ''}
                </span>
              </p>
              <Field label={`${window.label}: from`}>
                <Input type="time" value={window.start} onChange={(event) => setWindow(window.name, { start: event.target.value })} />
              </Field>
              <Field label={`${window.label}: to`}>
                <Input type="time" value={window.end} onChange={(event) => setWindow(window.name, { end: event.target.value })} />
              </Field>
            </li>
          ))}
        </ul>
        {form.custom && (
          <div>
            <Button variant="ghost" size="sm" onClick={() => change({ custom: false, windows: settings.windows })}>
              Follow the trading hours of config.json
            </Button>
          </div>
        )}
      </section>
    </div>
  )
}

export function ThresholdsDialog({
  open,
  onClose,
  windowName,
}: {
  open: boolean
  onClose: () => void
  /** The window the page shows: the suggestion is read on it. */
  windowName: string | undefined
}) {
  const settings = useQuery({ ...MARKET_DAY_SETTINGS_QUERY, enabled: open })
  const calibration = useQuery({ ...marketDayCalibrationQuery(windowName), enabled: open })
  // What was changed, from the revision it was changed from: settings read again (saved meanwhile) start it anew.
  const [draft, setDraft] = useState<{ revision: number; form: Form } | null>(null)
  const found = settings.data
  const form = found ? (draft && draft.revision === found.revision ? draft.form : formOf(found)) : null
  const close = () => {
    setDraft(null)
    onClose()
  }
  const save = useAction({
    mutationFn: (body: MarketDaySettingsBody) => api.saveMarketDaySettings(body),
    invalidates: [MARKET_DAYS_KEY],
    // Refused because they were saved meanwhile: the newer ones are read, and the form starts from them.
    invalidatesOnFailure: [MARKET_DAY_SETTINGS_QUERY.queryKey],
    failure: 'inline',
    success: { title: 'Thresholds saved', description: 'The types are read again with them.' },
    onSuccess: close,
  })
  return (
    <Dialog
      open={open}
      onClose={close}
      title="Thresholds and windows"
      description="What a session's type is read with. Saved for this page alone; nothing here trades."
      size="xl"
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={close}>
            Cancel
          </Button>
          <Button
            size="sm"
            pending={save.isPending}
            disabled={!found || !form || !isComplete(form, found)}
            onClick={() => found && form && save.mutate(bodyOf(form, found))}
          >
            Save
          </Button>
        </>
      }
    >
      <QueryState query={settings}>
        {(read) =>
          form && (
            <>
              <SettingsFields
                settings={read}
                calibration={calibration.data}
                form={form}
                change={(next) => setDraft({ revision: read.revision, form: { ...form, ...next } })}
              />
              <ErrorText error={save.error} className="mt-3" />
            </>
          )
        }
      </QueryState>
    </Dialog>
  )
}
