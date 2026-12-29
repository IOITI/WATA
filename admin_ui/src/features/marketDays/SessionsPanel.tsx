// What several things set side by side (bar sizes, the members of a portfolio) made of each kind of session, and of each
// session: three views of the same figures, every cell with its count.

import { formatDay, Matrix, Panel, SegmentedControl, ShowMore } from 'ioiti-ui'
import { useId, useMemo, useState } from 'react'

import type { DayShape, DaySize, MarketDayMatrix } from '@/lib/types'

import { APART, cellLine, cellSentence, columnLabel, matrixSentence, SHAPE_LABELS, signedPercent, SIZE_LABELS } from './marketDays'

const DAYS_SHOWN = 15

/** One of what is compared, in the order a session's values are in. */
export interface SessionColumn {
  id: string
  label: string
}

export interface SessionValues {
  day: string
  shape: DayShape | null
  size: DaySize | null
  /** What each made of it, null for one that did not trade. */
  values: (number | null)[]
}

interface Compared {
  /** What each of them is, and several: "size", "sizes". */
  one: string
  several: string
  corner: string
  columns: readonly SessionColumn[]
}

function KindMatrix({ matrix, by, several, corner, columns }: Compared & { matrix: MarketDayMatrix; by: string }) {
  const cellOf = (row: string, column: string) => matrix.rows.find((one) => one.configuration === row)?.cells.find((cell) => cell.column === column)
  const name = (id: string) => columns.find((column) => column.id === id)?.label ?? id
  return (
    <>
      <Matrix
        aria-label={`The ${several} by ${by}`}
        corner={corner}
        rows={matrix.rows.map((row) => ({ id: row.configuration, label: name(row.configuration) }))}
        columns={matrix.columns.map((column) => ({ id: column, label: columnLabel(column) }))}
        value={(row, column) => (cellOf(row, column)?.n ? cellOf(row, column)?.mean : null)}
        format={(value) => signedPercent(value)}
        detail={(row, column) => {
          const cell = cellOf(row, column)
          return cell && cellLine(cell)
        }}
        isCellMuted={(row, column) => cellOf(row, column)?.few ?? false}
        marked={matrix.rows.flatMap((row) => row.cells.filter((cell) => cell.marked).map((cell) => ({ row: row.configuration, column: cell.column, label: APART })))}
        cellHint={(row, column) => {
          const cell = cellOf(row, column)
          return cell && cellSentence(cell, name(row), matrix.minimum)
        }}
      />
      <p className="text-sm text-muted-foreground">{matrixSentence(matrix)} A kind is known after the close: it explains, and it chooses nothing.</p>
    </>
  )
}

function DayMatrix({ byDay, one, columns }: Compared & { byDay: readonly SessionValues[] }) {
  const id = useId()
  const [all, setAll] = useState(false)
  const newest = useMemo(() => [...byDay].reverse(), [byDay])
  const shown = all ? newest : newest.slice(0, DAYS_SHOWN)
  const place = new Map(columns.map((column, index) => [column.id, index]))
  const rows = new Map(newest.map((day) => [day.day, day]))
  return (
    <div className="flex flex-col gap-4">
      <div id={id}>
        <Matrix
          aria-label={`What each ${one} made of each session`}
          corner="Session"
          rows={shown.map((day) => {
            const kind = [day.shape && SHAPE_LABELS[day.shape], day.size && SIZE_LABELS[day.size].toLowerCase()].filter(Boolean).join(', ')
            return {
              id: day.day,
              label: formatDay(day.day),
              header: (
                <span className="flex flex-col py-0.5 font-normal">
                  <span className="whitespace-nowrap">{formatDay(day.day)}</span>
                  {kind && <span className="text-xs text-muted-foreground">{kind}</span>}
                </span>
              ),
            }
          })}
          columns={columns.map((column) => ({ id: column.id, label: column.label }))}
          value={(day, column) => rows.get(day)?.values[place.get(column) ?? 0]}
          format={(value) => signedPercent(value)}
        />
      </div>
      {newest.length > DAYS_SHOWN && (
        <ShowMore shown={shown.length} total={newest.length} controls={id} onShowAll={() => setAll(true)} onShowFewer={() => setAll(false)} />
      )}
    </div>
  )
}

const VIEWS = [{ value: 'shape', label: 'By shape' }, { value: 'size', label: 'By size' }, { value: 'day', label: 'Session by session' }] as const

export function SessionsPanel({ title, description, byShape, bySize, byDay, ...compared }: Compared & {
  title: string
  description: string
  byShape: MarketDayMatrix
  bySize: MarketDayMatrix
  byDay: readonly SessionValues[]
}) {
  const [view, setView] = useState<(typeof VIEWS)[number]['value']>('shape')
  return (
    <Panel
      title={title}
      description={description}
      action={<SegmentedControl label="How its sessions are shown" size="sm" value={view} onChange={setView} options={[...VIEWS]} />}
    >
      <div className="flex flex-col gap-3">
        {view === 'day' ? <DayMatrix {...compared} byDay={byDay} />
          : <KindMatrix {...compared} matrix={view === 'shape' ? byShape : bySize} by={view === 'shape' ? 'shape of session' : 'size of session'} />}
      </div>
    </Panel>
  )
}
