import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'

import { markdownHeadings } from 'ioiti-ui'
import { describe, expect, it } from 'vitest'

import { MENU } from '@/components/navigation'
import type { ConfigCatalog } from '@/lib/types'
import { DOCS, EXITS_PAGE } from '@/test/docs'

import { configGroupOf, docId, docPath, DOCS_PATH, explainedBy, isDocsPage, isPlace, pictureOf, placeSaid, sectionPath } from './docs'

const REPOSITORY = join(process.cwd(), '..')
const CATALOG: ConfigCatalog = JSON.parse(readFileSync(join(REPOSITORY, 'internal/admin/catalog/catalog.json'), 'utf8'))

const explained = (pathname: string, docs = DOCS) => {
  const page = explainedBy(docs, pathname)
  return page && docId(page)
}

describe('where the documentation is', () => {
  it('has an address for each page, each of its parts and each section', () => {
    expect(docPath(EXITS_PAGE)).toBe('/docs/trading/exits')
    expect(docPath(EXITS_PAGE, 'trailing-stop')).toBe('/docs/trading/exits#trailing-stop')
    expect(docPath(EXITS_PAGE, null)).toBe('/docs/trading/exits')
    expect(sectionPath('trading')).toBe('/docs#trading')
    expect([isDocsPage('/docs'), isDocsPage('/docs/trading/exits'), isDocsPage('/docsandmore'), isDocsPage('/exits')])
      .toEqual([true, true, false, false])
  })

  it('names the parts of a page as the server does, which finds them and links to them', () => {
    const anchors: Record<string, string> = JSON.parse(
      readFileSync(join(REPOSITORY, 'internal/admin/docs/testdata/anchors.json'), 'utf8'),
    )
    expect(Object.keys(anchors).length).toBeGreaterThan(5)
    for (const [words, anchor] of Object.entries(anchors)) {
      expect(markdownHeadings(`## ${words}`).map((heading) => heading.id), words).toEqual([anchor])
    }
  })
})

describe('the documentation of a page of the console', () => {
  it('is the page about its address, or about the page it is under', () => {
    expect(explained('/exits')).toBe('trading/exits')
    expect(explained('/config/exits')).toBe('trading/exits')
    // The day of the calendar, the disk of the system: under the page explained.
    expect(explained('/system/disk')).toBe('start/install')
  })

  it('is none where no page is about it, nor about an address that only begins the same', () => {
    expect(explained('/exitsandmore')).toBeNull()
    expect(explained('/positions')).toBeNull()
    expect(explainedBy(undefined, '/exits')).toBeNull()
  })

  it('is the nearest, and the dashboard’s for the dashboard alone', () => {
    const [start, trading] = DOCS.sections
    const docs = { ...DOCS, sections: [
      { ...start, pages: [{ ...start.pages[0], page: 'dashboard', explains: ['/', '/system'] }] },
      { ...trading, pages: [{ ...trading.pages[0], page: 'disk', explains: ['/system/disk'] }, { ...trading.pages[1], explains: ['/system'] }] },
    ] }
    expect(explained('/', docs)).toBe('start/dashboard')
    expect(explained('/positions', docs)).toBeNull()
    expect(explained('/system/disk', docs)).toBe('trading/disk')
    // Two pages about one address: the first in the order they are read.
    expect(explained('/system', docs)).toBe('start/dashboard')
  })

  it('tells the page of a record from the list it is in, and from the pages beside it', () => {
    const [start, trading] = DOCS.sections
    const docs = { ...DOCS, sections: [
      { ...start, pages: [{ ...start.pages[0], page: 'list', explains: ['/backtests', '/backtests/new'] }] },
      { ...trading, pages: [
        { ...trading.pages[0], page: 'run', explains: ['/backtests/*'] },
        { ...trading.pages[1], page: 'sizes', explains: ['/backtests/*/sizes', '/backtests/paper'] },
      ] },
    ] }
    expect(['/backtests', '/backtests/', '/backtests/new'].map((at) => explained(at, docs))).toEqual(['start/list', 'start/list', 'start/list'])
    expect(['/backtests/20261104-1', '/backtests/20261104-1/days/2026-11-03'].map((at) => explained(at, docs))).toEqual(['trading/run', 'trading/run'])
    expect(['/backtests/20261104-1/sizes', '/backtests/paper', '/backtests/paper/r1'].map((at) => explained(at, docs)))
      .toEqual(['trading/sizes', 'trading/sizes', 'trading/sizes'])
  })
})

describe('what the documentation calls the console’s pages', () => {
  it('says them as the menu does, and a group of settings after the Configuration', () => {
    expect(placeSaid('/exits')).toBe('Exits')
    expect(placeSaid('/ta/monitor')).toBe('Engine monitor')
    expect(placeSaid('/config/exits', CATALOG)).toBe('Configuration › Exits')
    // Until the catalog is read.
    expect(placeSaid('/config/exits')).toBe('Configuration')
    expect([configGroupOf('/config/exits'), configGroupOf('/config'), configGroupOf('/exits')]).toEqual(['exits', null, null])
  })

  it('opens those of the menu and the settings, not a record’s', () => {
    expect(['/exits', '/config/exits', '/backtests/paper'].map(isPlace)).toEqual([true, true, true])
    expect(['/backtests/*', '/backtests/new', '/nowhere'].map(isPlace)).toEqual([false, false, false])
  })
})

describe('a picture', () => {
  it('is given with its dark twin and its size, and as it is when the server says nothing of it', () => {
    expect(pictureOf(EXITS_PAGE.pictures, '/api/docs/pictures/stop.svg?v=0123456789ab')).toEqual({
      src: '/api/docs/pictures/stop.svg?v=0123456789ab', dark: '/api/docs/pictures/stop-dark.svg?v=ba9876543210', width: 760, height: 300,
    })
    expect(pictureOf({}, '/api/docs/pictures/other.webp')).toEqual({ src: '/api/docs/pictures/other.webp' })
  })
})

// The guide itself, docs/guide: what it says of the console's pages, held by the router's addresses and the settings' groups.
describe('the guide', () => {
  const guide = join(REPOSITORY, 'docs/guide')
  const pages = readdirSync(guide, { recursive: true, encoding: 'utf8' })
    .filter((file) => /^[a-z-]+\/[a-z0-9-]+\.md$/.test(file))
    .map((file) => {
      const named = /^<!-- pages: (.*) -->$/m.exec(readFileSync(join(guide, file), 'utf8'))?.[1] ?? ''
      return { file, addresses: named.split(', ').filter(Boolean) }
    })

  it('explains pages that the console has', () => {
    expect(pages.length).toBeGreaterThan(0)
    const routes = [...readFileSync(join(process.cwd(), 'src/App.tsx'), 'utf8').matchAll(/\bpath="([^"]+)"/g)]
      .map(([, path]) => `/${path.replace(/:\w+/g, '*')}`)
    expect(routes.length).toBeGreaterThan(40)
    const isShown = (address: string) => address === '/' || routes.some((route) => route === address || route.startsWith(`${address}/`))
    const groups = CATALOG.groups.map((group) => group.id)
    for (const { file, addresses } of pages) {
      for (const address of addresses) {
        const group = configGroupOf(address)
        expect(group ? groups.includes(group) : isShown(address), `${file}: ${address}`).toBe(true)
      }
    }
  })

  it('has the pages, and the parts of them, that the console’s own pages send to', () => {
    const source = join(process.cwd(), 'src')
    const sent = readdirSync(source, { recursive: true, encoding: 'utf8' })
      .filter((file) => /\.tsx?$/.test(file) && !/\.test\.tsx?$/.test(file) && !file.startsWith('test/'))
      .flatMap((file) => [...readFileSync(join(source, file), 'utf8').matchAll(/"\/docs\/([a-z-]+\/[a-z0-9-]+)(?:#([a-z0-9-]+))?"/g)])
    expect(sent.length).toBeGreaterThan(0)
    for (const [, page, part] of sent) {
      const parts = markdownHeadings(readFileSync(join(guide, `${page}.md`), 'utf8')).map((heading) => heading.id)
      if (part) expect(parts, page).toContain(part)
    }
  })

  it('explains every page of the menu, and every group of settings', () => {
    const explained = pages.flatMap(({ addresses }) => addresses)
    const shown = [...MENU.map((entry) => entry.path), ...CATALOG.groups.map((group) => `/config/${group.id}`)]
    expect(shown.length).toBeGreaterThan(50)
    expect(shown.filter((address) => !explained.includes(address))).toEqual([DOCS_PATH])
  })
})
