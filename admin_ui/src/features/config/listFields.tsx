import { Badge, Button, DatePicker, Fold, FormDescription, FormLabel, Hint, Input, ItemList, Select } from 'ioiti-ui'
import { Plus, Trash2 } from 'lucide-react'
import { useId, useState } from 'react'

import type { JsonObject, JsonValue } from '@/lib/types'

import { getAt } from './configModel'
import type { ConfigPath } from './configModel'
import { fromConfigDate, sortConfigDates, toConfigDate } from './dates'
import { isNumberText, useDraft, useReportInvalid } from './draft-context'

export interface RowColumn {
  key: string
  label: string
  kind: 'text' | 'number'
  /** Relative width of the column in the grid. */
  width?: string
  /** The values a text cell may take, picked from a list (a map's sources, say). */
  choices?: string[]
}

interface CellProps {
  ariaLabel: string
  kind: RowColumn['kind']
  value: JsonValue | undefined
  disabled: boolean
  onChange: (value: JsonValue) => void
  choices?: string[]
}

/** One input of a row. A number being typed ("-", "1.") is kept as text until it parses. */
function Cell({ ariaLabel, kind, value, disabled, onChange, choices }: CellProps) {
  const [text, setText] = useState(value === undefined || value === null ? '' : String(value))
  const invalid = kind === 'number' && !isNumberText(text)
  useReportInvalid(invalid)

  if (choices) {
    // A value outside the list (written by hand in the file) stays listed, so that it is seen and changed.
    const listed = text === '' || choices.includes(text) ? choices : [text, ...choices]
    return (
      <Select
        aria-label={ariaLabel}
        value={text}
        disabled={disabled}
        options={listed.map((choice) => ({ value: choice, label: choice }))}
        onChange={(event) => {
          setText(event.target.value)
          onChange(event.target.value)
        }}
      />
    )
  }

  // No room for a message under a cell: the reason is the field's hint, the count in the bar under the form.
  return (
    <Hint content={invalid ? `Not a number: the value is still ${String(value ?? 'unset')}` : null} className="flex w-full">
      <Input
        aria-label={ariaLabel}
        inputMode={kind === 'number' ? 'decimal' : undefined}
        value={text}
        disabled={disabled}
        error={invalid}
        aria-invalid={invalid}
        onChange={(event) => {
          const next = event.target.value
          setText(next)
          if (kind === 'text') onChange(next)
          else if (isNumberText(next)) onChange(Number(next))
        }}
      />
    </Hint>
  )
}

/**
 * A key for each of *count* rows, which have no name of their own: a row that stays keeps its key as another is added or
 * taken away, so that what is typed in it goes with it to its new place.
 */
function useRowKeys(count: number) {
  const [{ keys, next }, setKeys] = useState(() => ({ keys: Array.from({ length: count }, (_, at) => at), next: count }))
  // Other rows, given by something else than this list: none of them is one that was there.
  if (keys.length !== count) setKeys({ keys: Array.from({ length: count }, (_, at) => next + at), next: next + count })
  return {
    keys,
    add: () => setKeys({ keys: [...keys, next], next: next + 1 }),
    removeAt: (index: number) => setKeys({ keys: keys.filter((_, at) => at !== index), next }),
  }
}

interface RowsEditorProps {
  label: string
  hint?: string
  columns: RowColumn[]
  rows: JsonObject[]
  disabled: boolean
  newRow: () => JsonObject
  onChange: (rows: JsonObject[]) => void
}

function RowsEditor({ label, hint, columns, rows, disabled, newRow, onChange }: RowsEditorProps) {
  const { keys, add, removeAt } = useRowKeys(rows.length)
  const template = `${columns.map((column) => column.width ?? '1fr').join(' ')} auto`

  return (
    <div className="space-y-2">
      <FormLabel>{label}</FormLabel>
      <div className="overflow-x-auto">
        <div className="min-w-[36rem]">
          <div className="grid items-center gap-2 text-xs text-muted-foreground" style={{ gridTemplateColumns: template }}>
            {columns.map((column) => (
              <span key={column.key}>{column.label}</span>
            ))}
            <span className="w-8" />
          </div>
          <ItemList as="div">
            {rows.map((row, index) => (
              <div
                key={keys[index]}
                // The room above a row is its own: none is left once the last one has gone.
                className="grid items-center gap-2 pt-2"
                style={{ gridTemplateColumns: template }}
              >
                {columns.map((column) => (
                  <Cell
                    key={column.key}
                    ariaLabel={`${column.label}, row ${index + 1}`}
                    kind={column.kind}
                    choices={column.choices}
                    value={row[column.key]}
                    disabled={disabled}
                    onChange={(value) =>
                      onChange(rows.map((other, at) => (at === index ? { ...other, [column.key]: value } : other)))
                    }
                  />
                ))}
                <button
                  type="button"
                  aria-label={`Remove row ${index + 1}`}
                  disabled={disabled}
                  onClick={() => {
                    removeAt(index)
                    onChange(rows.filter((_, at) => at !== index))
                  }}
                  className="grid size-8 place-items-center rounded-md text-muted-foreground transition-colors hover:bg-surface-hover hover:text-foreground focus-ring disabled:opacity-30"
                >
                  <Trash2 className="size-3.5" />
                </button>
              </div>
            ))}
          </ItemList>
        </div>
      </div>
      <Fold open={rows.length === 0}>
        <p className="text-xs text-muted-foreground">No row.</p>
      </Fold>
      <Button
        variant="outline"
        size="sm"
        leftIcon={<Plus className="size-3.5" />}
        disabled={disabled}
        onClick={() => {
          add()
          onChange([...rows, newRow()])
        }}
      >
        Add a row
      </Button>
      {hint && <FormDescription>{hint}</FormDescription>}
    </div>
  )
}

interface RowsFieldProps {
  label: string
  path: ConfigPath
  columns: RowColumn[]
  newRow: () => JsonObject
  hint?: string
}

/** A list of objects of the config (sizing periods, scaling rules...), one row each. */
export function RowsField({ label, path, columns, newRow, hint }: RowsFieldProps) {
  const { draft, update, disabled } = useDraft()
  const current = getAt(draft, path)
  const rows = Array.isArray(current)
    ? current.filter((row): row is JsonObject => typeof row === 'object' && row !== null && !Array.isArray(row))
    : []

  return (
    <RowsEditor
      label={label}
      hint={hint}
      columns={columns}
      rows={rows}
      disabled={disabled}
      newRow={newRow}
      onChange={(next) => update(path, next)}
    />
  )
}

interface MapFieldProps {
  label: string
  path: ConfigPath
  keyLabel: string
  valueLabel: string
  hint?: string
  /** The values a name may take, picked from a list; any text without. */
  valueChoices?: string[]
}

/** An object of the config edited as name/value rows (the allowed indices and their Saxo identifiers). */
export function MapField({ label, path, keyLabel, valueLabel, hint, valueChoices }: MapFieldProps) {
  const { draft, update, disabled } = useDraft()
  const current = getAt(draft, path)
  // Rows are kept here while they are being typed: a row without a name yet has no place in the object.
  const [rows, setRows] = useState<JsonObject[]>(() =>
    typeof current === 'object' && current !== null && !Array.isArray(current)
      ? Object.entries(current).map(([name, value]) => ({ name, value }))
      : [],
  )

  const commit = (next: JsonObject[]) => {
    setRows(next)
    const original = typeof current === 'object' && current !== null && !Array.isArray(current) ? current : {}
    const entries = next
      .map((row) => [String(row.name ?? '').trim(), String(row.value ?? '').trim()] as const)
      .filter(([name]) => name !== '')
      // A value left as it was keeps its type (a number stays a number).
      .map(([name, value]) => [name, String(original[name]) === value ? original[name] : value] as const)
    update(path, Object.fromEntries(entries))
  }

  return (
    <RowsEditor
      label={label}
      hint={hint}
      columns={[
        { key: 'name', label: keyLabel, kind: 'text' },
        { key: 'value', label: valueLabel, kind: 'text', choices: valueChoices },
      ]}
      rows={rows}
      disabled={disabled}
      newRow={() => ({ name: '', value: valueChoices?.[0] ?? '' })}
      onChange={commit}
    />
  )
}

function startOfToday(): Date {
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  return today
}

interface DateListFieldProps {
  label: string
  path: ConfigPath
  hint?: string
}

/** The market-closed dates (DD/MM/YYYY in the config), picked on a calendar and listed in order. */
export function DateListField({ label, path, hint }: DateListFieldProps) {
  const { draft, update, disabled } = useDraft()
  const id = useId()
  const current = getAt(draft, path)
  const dates = sortConfigDates(Array.isArray(current) ? current.filter((date) => typeof date === 'string') : [])
  // Read once when the field appears: "past" does not need to follow the clock.
  const [today] = useState(startOfToday)
  const past = dates.filter((date) => {
    const parsed = fromConfigDate(date)
    return parsed !== null && parsed < today
  })

  return (
    <div className="space-y-3">
      <FormLabel id={id}>{label}</FormLabel>
      <ItemList aria-labelledby={id} className="flex flex-wrap gap-2">
        {dates.map((date) => (
          <li key={date}>
            <Badge
              variant="outline"
              className={fromConfigDate(date) === null ? 'border-rose-500/50' : undefined}
              onRemove={disabled ? undefined : () => update(path, dates.filter((other) => other !== date))}
            >
              {date}
            </Badge>
          </li>
        ))}
        {dates.length === 0 && (
          <li key="none" className="text-xs text-muted-foreground">
            No date.
          </li>
        )}
      </ItemList>
      <div className="flex flex-wrap items-center gap-2">
        <DatePicker
          // Emptied after each pick, ready for the next date.
          value={null}
          placeholder="Add a date"
          locale="en-GB"
          weekStartsOn={1}
          disabled={disabled}
          onChange={(date) => {
            if (!date) return
            const added = toConfigDate(date)
            if (!dates.includes(added)) update(path, sortConfigDates([...dates, added]))
          }}
        />
        {past.length > 0 && (
          <Button
            variant="ghost"
            size="sm"
            disabled={disabled}
            onClick={() => update(path, dates.filter((date) => !past.includes(date)))}
          >
            Remove the {past.length} past date{past.length === 1 ? '' : 's'}
          </Button>
        )}
      </div>
      {hint && <FormDescription>{hint}</FormDescription>}
    </div>
  )
}
