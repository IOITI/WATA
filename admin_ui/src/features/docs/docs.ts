// WATA's documentation in the console (docs/guide/ of the repository, which the admin holds: internal/admin/docs): where each
// page of it is, which one explains the page of the console that is shown, and what the console calls the pages it explains.
// Pure.

import { menuEntry } from 'ioiti-ui'
import type { MarkdownPicture } from 'ioiti-ui'

import { ADMIN_MENU } from '@/components/navigation'
import type { ConfigCatalog, DocListed, Docs, DocWhole } from '@/lib/types'

export const DOCS_PATH = '/docs'

type Named = Pick<DocListed, 'section' | 'page'>

/** What a page is called where the AI agent is asked about it: "trading/exits". */
export function docId({ section, page }: Named): string {
  return `${section}/${page}`
}

/** Where a page of the documentation is, at one of its parts when `anchor` says one. */
export function docPath({ section, page }: Named, anchor?: string | null): string {
  return `${DOCS_PATH}/${encodeURIComponent(section)}/${encodeURIComponent(page)}${anchor ? `#${anchor}` : ''}`
}

/** A section, on the documentation's own page. */
export function sectionPath(section: string): string {
  return `${DOCS_PATH}#${section}`
}

export function isDocsPage(pathname: string): boolean {
  return pathname === DOCS_PATH || pathname.startsWith(`${DOCS_PATH}/`)
}

/** Every page, in the order they are read. */
export function docsPages(docs: Docs | undefined) {
  return docs?.sections.flatMap((section) => section.pages) ?? []
}

/**
 * The page of the documentation about a page of the console: the one that names its address, or the address nearest above it
 * (a signal rule's own page is explained with the signal rules).
 */
export function explainedBy(docs: Docs | undefined, pathname: string): DocListed | null {
  let nearest: DocListed | null = null
  let most = 0
  for (const page of docsPages(docs)) {
    for (const address of page.explains) {
      const near = nearness(address, pathname)
      if (near > most) {
        nearest = page
        most = near
      }
    }
  }
  return nearest
}

/**
 * How much of a page's address one of the documentation says, 0 where the page is not under it. A `*` stands for any one step:
 * "/backtests/*" is a run's page, and says less of "/backtests/paper" than the address that names it.
 */
function nearness(address: string, pathname: string): number {
  const shown = pathname.split('/').slice(1)
  const steps = address.split('/').slice(1)
  if (!steps.every((step, at) => (step === '*' ? Boolean(shown[at]) : step === shown[at]))) return 0
  return steps.reduce((sum, step) => sum + (step === '*' ? 1 : 2), 0)
}

/** Whether a page of the documentation can open an address it is about: the menu's and the settings', not a record's ("/backtests/*"). */
export function isPlace(address: string): boolean {
  return configGroupOf(address) !== null || menuEntry(ADMIN_MENU, address)?.path === address
}

/** The group of the Configuration page an address leads to: "/config/exits" to `exits`. */
export function configGroupOf(address: string): string | null {
  return /^\/config\/([a-z_]+)$/.exec(address)?.[1] ?? null
}

/** What the console calls a page the documentation explains: "Exits", "Configuration › Exits". */
export function placeSaid(address: string, catalog?: ConfigCatalog): string {
  const page = menuEntry(ADMIN_MENU, address)?.label ?? address
  const group = catalog?.groups.find((one) => one.id === configGroupOf(address))
  return group ? `${page} › ${group.title}` : page
}

/** A picture of a page as ioiti-ui's Markdown takes it: its dark one, and the room it needs before it comes. */
export function pictureOf(pictures: DocWhole['pictures'], src: string): MarkdownPicture {
  const known = pictures[src]
  return known ? { src, dark: known.dark ?? undefined, width: known.width, height: known.height } : { src }
}
