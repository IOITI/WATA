// In the top bar of every page: the documentation of the page shown, or its contents where no page of it is about this one.

import { useQuery } from '@tanstack/react-query'
import { ButtonLink, Hint } from 'ioiti-ui'
import { CircleQuestionMark } from 'lucide-react'
import { useLocation } from 'react-router'

import { docPath, DOCS_PATH, explainedBy, isDocsPage } from './docs'
import { DOCS_QUERY } from './docsQuery'

export function DocsButton() {
  const { pathname } = useLocation()
  const docs = useQuery(DOCS_QUERY)
  if (isDocsPage(pathname)) return null
  const page = explainedBy(docs.data, pathname)
  const said = page ? `Documentation: ${page.title}` : 'Documentation'
  return (
    <Hint content={said} side="bottom">
      <ButtonLink
        href={page ? docPath(page) : DOCS_PATH}
        variant="ghost"
        size="icon"
        aria-label={said}
        // As the bar's other buttons, which act (IconButton): this one leads somewhere.
        className="size-9 text-muted-foreground hover:text-foreground"
      >
        <CircleQuestionMark aria-hidden className="size-[18px]" />
      </ButtonLink>
    </Hint>
  )
}
