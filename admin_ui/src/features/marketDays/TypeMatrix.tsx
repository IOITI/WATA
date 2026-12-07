// The configurations against the kinds of day: each cell its mean result a session, how many of its sessions won,
// and how many it holds, always. A cell under the fewest sessions it is judged from is greyed and never tinted; the
// cells that hold enough are tested together against shuffled sessions, and the page says how many stand apart.
// ioiti-ui's Matrix holds one figure a cell: this one is its Table with cells of its own, until the package's has
// a second line and a "too few" state.

import {
  Badge,
  cn,
  EmptyText,
  Hint,
  SegmentedControl,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
} from 'ioiti-ui'

import type { MarketDayConfiguration, MarketDayMatrix, MarketDayView } from '@/lib/types'

import {
  cellLine,
  cellSentence,
  cellTint,
  columnLabel,
  markKey,
  matrixScale,
  matrixSentence,
  signedPercent,
  VIEW_LABELS,
  VIEW_NOTES,
} from './marketDays'
import type { Tint } from './marketDays'

// The sign says the way, the tint how far: text stays the page's own on every step.
const TINTS: Record<Tint, string> = {
  none: '',
  'up-1': 'bg-positive/10',
  'up-2': 'bg-positive/20',
  'up-3': 'bg-positive/30',
  'down-1': 'bg-negative/10',
  'down-2': 'bg-negative/20',
  'down-3': 'bg-negative/30',
}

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
  configurations: readonly MarketDayConfiguration[]
  /** Each configuration's trades bought outside every window. */
  outside: Record<string, number>
}) {
  const scale = matrixScale(matrix)
  const left = matrix.rows.filter((row) => (outside[row.configuration] ?? 0) > 0)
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
        <Table aria-label={`Configurations by ${VIEW_LABELS[by].toLowerCase()}`} density="dense">
          <TableHead>
            <TableRow>
              <TableHeaderCell>Configuration</TableHeaderCell>
              {matrix.columns.map((column) => (
                <TableHeaderCell key={column} numeric>
                  {columnLabel(column)}
                </TableHeaderCell>
              ))}
              <TableHeaderCell numeric>All sessions</TableHeaderCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {matrix.rows.map((row) => {
              const configuration = configurations.find((each) => each.id === row.configuration)
              return (
                <TableRow key={row.configuration}>
                  <TableHeaderCell scope="row" className="align-top">
                    <span className="flex flex-wrap items-center gap-x-2 gap-y-1 font-normal">
                      <span className="font-mono text-xs text-muted-foreground" aria-hidden>
                        {letters[row.configuration] ?? ''}
                      </span>
                      <TextLink href={`/backtests/configurations/${row.configuration}`}>{row.name}</TextLink>
                      {configuration?.stale && (
                        <Hint content="Its run was made with older backtest code: make it again for today's">
                          <Badge tone="neutral" variant="outline">
                            Older code
                          </Badge>
                        </Hint>
                      )}
                    </span>
                  </TableHeaderCell>
                  {row.cells.map((cell) => {
                    const key = markKey(row.configuration, cell.column)
                    const pressed = mark === key
                    const said = cellSentence(cell, row.name, matrix.minimum)
                    return (
                      <TableCell key={cell.column} numeric className="p-1 align-top">
                        <Hint content={said}>
                          <button
                            type="button"
                            aria-pressed={pressed}
                            aria-label={`${said} ${pressed ? 'Its sessions are marked in the calendar.' : 'Press to mark its sessions in the calendar.'}`}
                            disabled={cell.n === 0}
                            onClick={() => onMark(pressed ? null : key)}
                            className={cn(
                              'block w-full min-w-[6.5rem] rounded-md px-2 py-1.5 text-right transition-colors',
                              TINTS[cellTint(cell, scale)],
                              cell.few ? 'text-muted-foreground' : 'text-foreground',
                              cell.n > 0 && 'hover:bg-surface-raised',
                              pressed && 'ring-2 ring-inset ring-foreground',
                            )}
                          >
                            <span className="block font-medium tabular-nums">
                              {cell.n === 0 ? '—' : signedPercent(cell.mean)}
                              {cell.marked && <span aria-hidden> ★</span>}
                            </span>
                            <span className="block text-xs tabular-nums text-muted-foreground">{cellLine(cell)}</span>
                          </button>
                        </Hint>
                      </TableCell>
                    )
                  })}
                  <TableCell numeric className="align-top">
                    <span className="block py-1.5 font-medium tabular-nums">{row.n === 0 ? '—' : signedPercent(row.mean)}</span>
                    <span className="block text-xs tabular-nums text-muted-foreground">n {row.n}</span>
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      )}
      {matrix.rows.length > 0 && (
        <div className="space-y-2 text-sm text-muted-foreground">
          <p className="text-foreground">{matrixSentence(matrix)}</p>
          <p>{VIEW_NOTES[by]}</p>
          <p>
            A cell is the mean of its sessions' results in points of the turbo, a session's result being its trades bought in
            the window, compounded; a tested session without a trade counts as 0. Under {matrix.minimum} sessions a cell is
            greyed, never tinted and never tested. ★ marks a cell that stands apart from the configuration's other sessions
            once every tested cell is taken together.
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
