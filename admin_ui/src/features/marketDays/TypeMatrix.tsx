// The configurations against the kinds of day: each cell its mean result a session, how many of its sessions won,
// and how many it holds, always. A cell under the fewest sessions it is judged from is greyed and never tinted; the
// cells that hold enough are tested together against shuffled sessions, and the page says how many stand apart.
// The table is ioiti-ui's Matrix: its second line, its cells that rest on too little, its marks and its chosen cell.
// What the configurations are set against is chosen by when it is known: once the session is over, before its open,
// or an hour in (those two count only the trades bought after that hour).

import { Badge, EmptyText, Field, Hint, Matrix, Select, TextLink } from 'ioiti-ui'
import type { MatrixMark } from 'ioiti-ui'

import type { MarketDayCell, MarketDayConfiguration, MarketDayMatrix, MarketDaySession, MarketDayView } from '@/lib/types'

import {
  APART,
  cellLine,
  cellSentence,
  columnLabel,
  markKey,
  matrixSentence,
  releasePlacesSentence,
  rowHref,
  signedPercent,
  unknownReleases,
  VIEW_GROUPS,
  VIEW_LABELS,
  VIEW_NOTES,
} from './marketDays'

const RELEASE_VIEWS: readonly MarketDayView[] = ['release', 'release_kind']
const EARLY_VIEWS: readonly MarketDayView[] = ['early_size', 'early_shape']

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
  sessions,
  releaseKinds,
  earlyCut,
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
  /** The sessions of the period: where each one's releases fell against the window. */
  sessions: readonly MarketDaySession[]
  /** The kinds of release that count. */
  releaseKinds: readonly string[]
  /** The minute the looks of the "an hour in" views are read at. */
  earlyCut: number
}) {
  const byRelease = RELEASE_VIEWS.includes(by)
  const unknown = byRelease ? unknownReleases(sessions) : 0
  const avoiding = byRelease ? matrix.rows.filter((row) => configurations.find((each) => each.id === row.configuration)?.avoids_releases) : []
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
      <Field label="Set against" htmlFor="market-days-view" className="self-start">
        <Select id="market-days-view" value={by} onChange={(event) => onBy(event.target.value as MarketDayView)}>
          {VIEW_GROUPS.map((group) => {
            const offered = group.views.filter((view) => views.includes(view))
            if (offered.length === 0) return null
            return (
              <optgroup key={group.label} label={group.label}>
                {offered.map((view) => (
                  <option key={view} value={view}>
                    {VIEW_LABELS[view]}
                  </option>
                ))}
              </optgroup>
            )
          })}
        </Select>
      </Field>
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
                    {byRelease && configuration?.avoids_releases && (
                      <Hint content="Its run kept its entries away from US releases: it made none around them, so its sessions with a release hold fewer trades, by its own rule">
                        <Badge tone="neutral" variant="outline">
                          Avoids releases
                        </Badge>
                      </Hint>
                    )}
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
            if (!cell) return undefined
            const said = cellSentence(cell, names.get(row) ?? row, matrix.minimum)
            // A release counts for its whole session: the cell says where its sessions' releases fell.
            const places = byRelease
              ? releasePlacesSentence(cell.days, sessions, by === 'release_kind' && column !== 'no_release' ? [column] : releaseKinds)
              : null
            return places ? `${said} ${places}` : said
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
          {EARLY_VIEWS.includes(by) && (
            <p>
              The look is read {earlyCut} minutes into the window, by the type's own rules on those minutes; its size is set
              against the same first minutes of the ten sessions before.
            </p>
          )}
          {byRelease && (
            <p>
              The releases that count: {releaseKinds.join(', ')}.
              {unknown > 0
                ? ` ${unknown} typed session${unknown === 1 ? ' is' : 's are'} in no column: one of these kinds was not kept in the calendar yet on ${unknown === 1 ? 'its' : 'their'} day, so ${unknown === 1 ? 'it is' : 'they are'} not known to be without.`
                : ''}
              {avoiding.length > 0 ? ` ${avoiding.map((row) => row.name).join(', ')} kept ${avoiding.length === 1 ? 'its' : 'their'} entries away from releases.` : ''}
            </p>
          )}
          <p>
            A cell is the mean of its sessions' results in points of the turbo, a session's result being its trades bought in
            the window{EARLY_VIEWS.includes(by) ? ` after its first ${earlyCut} minutes` : ''}, compounded; a tested session without a trade counts as 0. Under {matrix.minimum} sessions a cell is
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
