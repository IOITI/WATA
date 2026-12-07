// The configurations against the kinds of day: each cell its mean result a session, how many of its sessions won,
// and how many it holds, always. A cell under the fewest sessions it is judged from is greyed and never tinted; the
// cells that hold enough are tested together against shuffled sessions, and the page says how many stand apart.
// The table is ioiti-ui's Matrix: its second line, its cells that rest on too little, its marks and its chosen cell.

import { Badge, EmptyText, Hint, Matrix, SegmentedControl, TextLink } from 'ioiti-ui'
import type { MatrixMark } from 'ioiti-ui'

import type { MarketDayCell, MarketDayConfiguration, MarketDayMatrix, MarketDayView } from '@/lib/types'

import {
  APART,
  cellLine,
  cellSentence,
  columnLabel,
  markKey,
  matrixSentence,
  rowHref,
  signedPercent,
  VIEW_LABELS,
  VIEW_NOTES,
} from './marketDays'

export function TypeMatrix({
  matrix,
  by,
  views,
  onBy,
  mark,
  onMark,
  letters,
  configurations,
  outside,
}: {
  matrix: MarketDayMatrix
  by: MarketDayView
  views: readonly MarketDayView[]
  onBy: (view: MarketDayView) => void
  /** The cell whose sessions the calendar marks, as `markKey` writes it. */
  mark: string | null
  onMark: (mark: string | null) => void
  letters: Record<string, string>
  /** What each row is: the configurations, and the live rules' own rows. */
  configurations: readonly MarketDayConfiguration[]
  /** Each row's trades bought outside every window. */
  outside: Record<string, number>
}) {
  const left = matrix.rows.filter((row) => (outside[row.configuration] ?? 0) > 0)
  const cells = new Map<string, MarketDayCell>()
  for (const row of matrix.rows) for (const cell of row.cells) cells.set(markKey(row.configuration, cell.column), cell)
  const cellOf = (row: string, column: string) => cells.get(markKey(row, column))
  const names = new Map(matrix.rows.map((row) => [row.configuration, row.name]))
  const apart: MatrixMark[] = matrix.rows.flatMap((row) =>
    row.cells.filter((cell) => cell.marked).map((cell) => ({ row: row.configuration, column: cell.column, label: APART })),
  )
  const [chosenRow, chosenColumn] = mark ? mark.split(':') : []
  const selected = chosenRow && chosenColumn && cellOf(chosenRow, chosenColumn) ? { row: chosenRow, column: chosenColumn } : null

  return (
    <div className="flex flex-col gap-4">
      <SegmentedControl
        label="Kinds of day the configurations are set against"
        className="self-start"
        size="sm"
        value={by}
        onChange={onBy}
        options={views.map((view) => ({ value: view, label: VIEW_LABELS[view] }))}
      />
      {matrix.rows.length === 0 ? (
        <EmptyText>No configuration is picked: choose some above to set them against the kinds of day.</EmptyText>
      ) : (
        <Matrix
          aria-label={`Configurations by ${VIEW_LABELS[by].toLowerCase()}`}
          corner="Configuration"
          rows={matrix.rows.map((row) => {
            const configuration = configurations.find((each) => each.id === row.configuration)
            return {
              id: row.configuration,
              label: row.name,
              header: (
                <span className="flex flex-col gap-1 py-1 font-normal">
                  <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span className="font-mono text-xs text-muted-foreground" aria-hidden>
                      {letters[row.configuration] ?? ''}
                    </span>
                    <TextLink href={rowHref(configuration ?? { id: row.configuration })}>{row.name}</TextLink>
                    {configuration?.stale && (
                      <Hint
                        content={
                          configuration.kind
                            ? 'Some of its days on paper were made with older backtest code: paper trading makes them again'
                            : "Its run was made with older backtest code: make it again for today's"
                        }
                      >
                        <Badge tone="neutral" variant="outline">
                          Older code
                        </Badge>
                      </Hint>
                    )}
                  </span>
                  <span className="tabular-nums">
                    All sessions: {row.n === 0 ? 'none' : `${signedPercent(row.mean)} · n ${row.n}`}
                  </span>
                </span>
              ),
            }
          })}
          columns={matrix.columns.map((column) => ({ id: column, label: columnLabel(column) }))}
          value={(row, column) => {
            const cell = cellOf(row, column)
            return cell && cell.n > 0 ? cell.mean : null
          }}
          format={(value) => signedPercent(value)}
          detail={(row, column) => {
            const cell = cellOf(row, column)
            return cell ? cellLine(cell) : undefined
          }}
          isCellMuted={(row, column) => cellOf(row, column)?.few ?? false}
          marked={apart}
          selected={selected}
          cellHint={(row, column) => {
            const cell = cellOf(row, column)
            return cell ? cellSentence(cell, names.get(row) ?? row, matrix.minimum) : undefined
          }}
          onCellPress={(row, column) => {
            const key = markKey(row, column)
            onMark(mark === key ? null : key)
          }}
        />
      )}
      {matrix.rows.length > 0 && (
        <div className="space-y-2 text-sm text-muted-foreground">
          <p className="text-foreground">{matrixSentence(matrix)}</p>
          <p>{VIEW_NOTES[by]}</p>
          <p>
            A cell is the mean of its sessions' results in points of the turbo, a session's result being its trades bought in
            the window, compounded; a tested session without a trade counts as 0. Under {matrix.minimum} sessions a cell is
            greyed, never tinted and never tested. A ring marks a cell that stands apart from the configuration's other
            sessions once every tested cell is taken together. Press a cell to mark its sessions in the calendar.
          </p>
          <p>
            Under a day target and a day stop, a session's result is mostly whether its first trade won: read how many
            sessions won beside the mean, and the run's "The day's caps" for what the caps hide.
          </p>
          {left.length > 0 && (
            <p>
              Bought outside every window, and in no cell: {left.map((row) => `${outside[row.configuration]} trade${outside[row.configuration] === 1 ? '' : 's'} of ${row.name}`).join(', ')}.
            </p>
          )}
        </div>
      )}
    </div>
  )
}
