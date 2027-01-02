// The end of each service's log (/logs). Which service, from which level and the words searched are in the address:
// a service that fails leads here on its own lines (`logHref`), and a reload shows the same ones.

import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Badge, Button, cn, EmptyText, FilterBar, formatDateTime, Input, PageHeader, Panel, param, QueryState, SelectMenu } from 'ioiti-ui'
import type { BadgeTone } from 'ioiti-ui'
import { useAddress, useAddressParam } from 'ioiti-ui/react-router'
import { Pause, Play, Search } from 'lucide-react'
import { useState } from 'react'

import { useAddressSearch } from '@/components/useAddressSearch'
import { useSession } from '@/features/auth/auth-context'
import { api } from '@/lib/api'
import { plural } from '@/lib/plural'
import type { LogEntry } from '@/lib/types'

const LINE_COUNT = 300
/** The longest search the server takes. */
const MOST_CHARS = 200
const ANY_LEVEL = 'ALL'
/** The trader's: the one read most. */
const FIRST_LOG = 'wata-trader-async'

const SERVICE = param.text(FIRST_LOG)
const LEVEL = param.oneOf([ANY_LEVEL, 'DEBUG', 'INFO', 'WARNING', 'ERROR', 'CRITICAL'] as const, ANY_LEVEL)

const LEVEL_TONE: Record<string, BadgeTone> = {
  DEBUG: 'neutral',
  INFO: 'neutral',
  WARNING: 'warning',
  ERROR: 'danger',
  CRITICAL: 'danger',
}

/** A line: when, its level, what it says; what it says under the two others on a phone, which has no room beside them. */
function LogLine({ entry }: { entry: LogEntry }) {
  return (
    <li className="grid grid-cols-[auto_1fr] items-baseline gap-x-3 gap-y-0.5 px-4 py-1.5 font-mono text-xs leading-relaxed sm:grid-cols-[auto_auto_1fr]">
      <span className="whitespace-nowrap text-muted-foreground">{entry.timestamp ?? ''}</span>
      <span className="sm:w-[4.5rem]">
        {entry.level && <Badge tone={LEVEL_TONE[entry.level] ?? 'neutral'}>{entry.level}</Badge>}
      </span>
      <span className="col-span-2 min-w-0 whitespace-pre-wrap break-words text-foreground/90 sm:col-span-1">
        {entry.logger && <span className="text-muted-foreground">{entry.logger} </span>}
        {entry.message}
      </span>
    </li>
  )
}

export function LogsPage() {
  const { timezone } = useSession()
  const [, update] = useAddress()
  const [asked, setService] = useAddressParam('service', SERVICE)
  const [level, setLevel] = useAddressParam('level', LEVEL)
  const [search, setSearch, words] = useAddressSearch()
  const [following, setFollowing] = useState(true)
  // The lines laid over the page, which then have all its height.
  const [large, setLarge] = useState(false)

  const servicesQuery = useQuery({ queryKey: ['log-services'], queryFn: api.logServices, staleTime: Infinity })
  const known = servicesQuery.data
  // An address that names a log there is not is read as if it named none.
  const service = !known || known.services.some((entry) => entry.id === asked) ? asked : FIRST_LOG
  const narrowed = level !== ANY_LEVEL || words !== ''
  const tailQuery = useQuery({
    queryKey: ['log', service, level, words],
    queryFn: () => api.logTail(service, { lines: LINE_COUNT, level: level === ANY_LEVEL ? null : level, q: words || null }),
    refetchInterval: following ? 3_000 : false,
    placeholderData: keepPreviousData,
  })

  const serviceOptions = (known?.services ?? [{ id: service, name: service }]).map((entry) => ({
    value: entry.id,
    label: entry.name,
    description: entry.id,
  }))
  const levelOptions = [
    { value: ANY_LEVEL, label: 'All levels' },
    ...(known?.levels ?? []).map((name) => ({ value: name, label: `${name} and above` })),
  ]

  return (
    <>
      <PageHeader
        title="Logs"
        description="The end of each service's log file. Timestamps are the server's own clock, as written by the service."
      />

      <FilterBar align="end">
        <SelectMenu className="w-56" label="Service" options={serviceOptions} value={service} onChange={setService} />
        <SelectMenu className="w-48" label="Level" options={levelOptions} value={level} onChange={(value) => setLevel(value as typeof level)} />
        <div className="min-w-[14rem] flex-1">
          <Input
            aria-label="Search the log"
            placeholder="Search…"
            leftIcon={<Search className="size-3.5" />}
            value={search}
            maxLength={MOST_CHARS}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
        <Button
          variant="outline"
          size="md"
          leftIcon={following ? <Pause className="size-4" /> : <Play className="size-4" />}
          onClick={() => setFollowing(!following)}
        >
          {/* Not "Pause" alone: elsewhere that word stops new entries. */}
          {following ? 'Pause updates' : 'Resume updates'}
        </Button>
      </FilterBar>

      {/* Another service, level or search keeps the lines there, dimmed, until its own arrive. */}
      <QueryState query={tailQuery}>
        {(tail) => (
          <Panel
            expandable
            expanded={large}
            onExpandedChange={setLarge}
            // The service these lines are of, while another's are on their way.
            title={serviceOptions.find((entry) => entry.value === tail.service)?.label ?? tail.service}
            description={
              tail.exists
                ? `${plural(tail.entries.length, 'entry', 'entries')}, newest first`
                : 'This service has not written a log file yet'
            }
            action={
              tail.modified_at && (
                <span className="text-xs text-muted-foreground">File last written {formatDateTime(tail.modified_at, timezone)}</span>
              )
            }
            className="overflow-hidden"
            bodyClassName="mt-4 border-t border-border/50 p-0"
          >
            {tail.entries.length === 0 ? (
              <div className="flex flex-col items-center gap-3 px-4 py-10 text-center">
                <EmptyText>{tail.exists ? (narrowed ? 'No entry matches.' : 'No entry yet.') : 'Nothing to show.'}</EmptyText>
                {tail.exists && narrowed && (
                  <Button variant="outline" size="sm" onClick={() => update({ level: null, q: null })}>
                    Show every entry
                  </Button>
                )}
              </div>
            ) : (
              <ol className={cn('divide-y divide-border/30 overflow-y-auto', large ? 'max-h-full' : 'max-h-[65vh]')}>
                {tail.entries.toReversed().map((entry, index) => (
                  <LogLine key={`${entry.timestamp}-${index}`} entry={entry} />
                ))}
              </ol>
            )}
          </Panel>
        )}
      </QueryState>
    </>
  )
}
