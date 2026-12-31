// WATA's documentation (/docs): its contents, a section after the other, and what is found in it for the words typed, kept in
// the address (?q=) so that Back from a page read comes to the same results.

import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { EmptyText, FilterBar, Input, PageHeader, Panel, param, QueryState, TextLink, Views } from 'ioiti-ui'
import { useAddressParam } from 'ioiti-ui/react-router'
import { Search } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'

import { useAgentState } from '@/features/agent/useConversation'
import { api } from '@/lib/api'
import type { DocFound, DocListed, Docs } from '@/lib/types'

import { docPath } from './docs'
import { DOCS_QUERY } from './docsQuery'

const TEXT = param.text()
/** The search is asked, and written in the address, once the typing pauses. */
const PAUSE_MS = 250
/** The longest search the server takes. */
const MOST_CHARS = 200

/** What is typed, how it is typed, and what is asked of the server. The address may change by itself too: Back, a link. */
function useSearch(): [typed: string, type: (words: string) => void, asked: string] {
  const [asked, ask] = useAddressParam('q', TEXT)
  const [typed, type] = useState(asked)
  const written = useRef(asked)
  useEffect(() => {
    if (asked === written.current) return
    written.current = asked
    type(asked)
  }, [asked])
  useEffect(() => {
    if (typed === written.current) return
    const timer = window.setTimeout(() => {
      written.current = typed
      ask(typed)
    }, PAUSE_MS)
    return () => window.clearTimeout(timer)
  }, [typed, ask])
  return [typed, type, asked.trim()]
}

function Entry({ page, anchor, title, place, children }: {
  page: DocListed
  anchor?: string | null
  title: string
  /** The page a part found is on, where its own title is not the page's. */
  place?: string
  children: string
}) {
  return (
    <li className="min-w-0">
      <TextLink variant="hover" href={docPath(page, anchor)} className="font-medium">{title}</TextLink>
      {place && <span className="text-sm text-muted-foreground"> · {place}</span>}
      <p className="mt-0.5 text-pretty break-words text-sm text-muted-foreground">{children}</p>
    </li>
  )
}

function Contents({ docs }: { docs: Docs }) {
  return docs.sections.map((section) => (
    <Panel key={section.id} id={section.id} title={section.title} density="compact">
      <ul className="grid gap-x-8 gap-y-4 md:grid-cols-2">
        {section.pages.map((page) => (
          <Entry key={page.page} page={page} title={page.title}>{page.summary}</Entry>
        ))}
      </ul>
    </Panel>
  ))
}

function Results({ words, found }: { words: string; found: DocFound[] }) {
  const agent = useAgentState().data?.enabled
  return (
    <Panel title={`Found for “${words}”`} density="compact">
      {found.length === 0 ? (
        <EmptyText>
          No page has these words. Try fewer of them{agent ? <>, or ask <TextLink href="/agent">the AI agent</TextLink></> : null}.
        </EmptyText>
      ) : (
        <ul className="flex flex-col gap-4">
          {found.map((one) => (
            <Entry key={docPath(one, one.anchor)} page={one} anchor={one.anchor} title={one.heading ?? one.title}
              place={one.heading ? one.title : undefined}>
              {one.excerpt}
            </Entry>
          ))}
        </ul>
      )}
    </Panel>
  )
}

export function DocsPage() {
  const docs = useQuery(DOCS_QUERY)
  const [typed, type, words] = useSearch()
  const search = useQuery({
    queryKey: ['docs', 'search', words],
    queryFn: () => api.docsSearch(words),
    enabled: words !== '',
    placeholderData: keepPreviousData,
    staleTime: Infinity,
  })
  return (
    <>
      <PageHeader title="Documentation" description={docs.data?.summary} />
      <FilterBar>
        <Input
          type="search"
          className="w-full sm:w-96"
          aria-label="Search the documentation"
          placeholder="Stop-loss, go live, backup…"
          leftIcon={<Search className="size-3.5" />}
          maxLength={MOST_CHARS}
          value={typed}
          onChange={(event) => type(event.target.value)}
        />
      </FilterBar>
      <Views value={words ? 'found' : 'contents'}>
        {words ? (
          // What was found for the words before stays, dimmed, until the answer to these comes.
          <QueryState query={search}>{(data) => <Results words={data.query} found={data.found} />}</QueryState>
        ) : (
          <QueryState query={docs} className="flex flex-col gap-6">{(data) => <Contents docs={data} />}</QueryState>
        )}
      </Views>
    </>
  )
}
