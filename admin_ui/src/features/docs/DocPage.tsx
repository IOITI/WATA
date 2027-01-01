// A page of WATA's documentation (/docs/<section>/<page>): its text as GitHub draws the same file, the list of its parts beside
// it, the page of the console it explains, the AI agent asked about it, and the pages before and after it.

import { useQuery } from '@tanstack/react-query'
import {
  ButtonLink,
  Columns,
  Markdown,
  markdownHeadings,
  PageHeader,
  Panel,
  QueryState,
  ScrollProgressNav,
  Skeleton,
  SplitButton,
  useMainScroll,
} from 'ioiti-ui'
import { ArrowLeft, ArrowRight, ArrowUpRight } from 'lucide-react'
import { useMemo } from 'react'
import { useParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { api, isNotFound } from '@/lib/api'
import type { DocListed, DocWhole } from '@/lib/types'

import { configGroupOf, docId, docPath, DOCS_PATH, isPlace, pictureOf, placeSaid, sectionPath } from './docs'
import { DOCS_QUERY } from './docsQuery'

const DOC_NOT_FOUND = {
  title: 'No such page',
  description: 'WATA’s documentation has no page at this address.',
  suggestions: [{ label: 'Documentation', href: DOCS_PATH, description: 'Its contents, and a search in every page' }],
}

/** To the pages of the console it is about: the first in a press, the others behind it. */
function OpenExplained({ addresses }: { addresses: readonly string[] }) {
  const catalog = useQuery({
    queryKey: ['config-catalog'], queryFn: api.configCatalog, staleTime: Infinity, enabled: addresses.some(configGroupOf),
  })
  if (addresses.length === 0) return null
  const [first, ...others] = addresses.map((href) => ({ href, value: href, label: placeSaid(href, catalog.data) }))
  const icon = <ArrowUpRight aria-hidden className="size-3.5" />
  if (others.length === 0) return <ButtonLink href={first.href} size="sm" variant="outline" leftIcon={icon}>Open {first.label}</ButtonLink>
  return <SplitButton label={`Open ${first.label}`} href={first.href} icon={icon} size="sm" variant="secondary" menuLabel="Other pages it is about" options={others} />
}

/** The page before, the page after, in the order of the contents. */
function Around({ previous, next }: { previous: DocListed | null; next: DocListed | null }) {
  if (!previous && !next) return null
  return (
    <nav aria-label="Pages before and after" className="flex flex-wrap items-center justify-between gap-3">
      {previous && (
        <ButtonLink href={docPath(previous)} variant="outline" shortcut="p" leftIcon={<ArrowLeft aria-hidden />}>{previous.title}</ButtonLink>
      )}
      {next && (
        <ButtonLink href={docPath(next)} variant="outline" shortcut="n" rightIcon={<ArrowRight aria-hidden />} className="ml-auto">{next.title}</ButtonLink>
      )}
    </nav>
  )
}

function Text({ doc }: { doc: DocWhole }) {
  const main = useMainScroll()
  const parts = useMemo(() => markdownHeadings(doc.text).map((heading) => ({ ...heading, href: `#${heading.id}` })), [doc.text])
  const about = { label: 'On this page', containerRef: main ?? undefined }
  const listed = parts.length > 1
  return (
    // By the room the page has: the AI agent's panel beside it takes half of the window.
    <Columns layout="main-side" by="room">
      <div className="flex min-w-0 flex-col gap-6">
        {/* Where there is no room for a column beside the text: its first level alone, in a bar that stays at the top. */}
        {listed && <ScrollProgressNav {...about} sections={parts.filter((part) => part.level === 2)} mode="sticky" className="@4xl:hidden" />}
        <Panel>
          <Markdown content={doc.text} anchors resolvePicture={(src) => pictureOf(doc.pictures, src)} className="max-w-3xl" />
        </Panel>
        <Around previous={doc.previous} next={doc.next} />
      </div>
      {listed && <ScrollProgressNav {...about} sections={parts} mode="side" className="@max-4xl:hidden" />}
    </Columns>
  )
}

export function DocPage() {
  const { section = '', page = '' } = useParams()
  const doc = useQuery({ queryKey: ['docs', section, page], queryFn: () => api.doc(section, page), staleTime: Infinity })
  const contents = useQuery(DOCS_QUERY)
  if (isNotFound(doc.error)) return <NotFoundState {...DOC_NOT_FOUND} />
  const found = doc.data
  const under = contents.data?.sections.find((one) => one.id === section)
  const subject = found && { kind: 'doc' as const, id: docId(found), label: found.title }
  return (
    <>
      <PageHeader
        title={found?.title}
        description={found?.summary}
        parents={under && [{ label: under.title, href: sectionPath(under.id) }]}
        actions={
          found && subject && (
            <>
              <AskAgentLink subject={subject} />
              <OpenExplained addresses={found.explains.filter(isPlace)} />
            </>
          )
        }
      />
      <QueryState query={doc} skeleton={<Skeleton className="h-96 w-full rounded-2xl" />}>
        {(data) => <Text key={docId(data)} doc={data} />}
      </QueryState>
      {subject && <AgentSheet subject={subject} />}
    </>
  )
}
