// WATA's documentation as the server answers it (GET /api/docs), three pages of it made up for the tests.

import type { DocListed, Docs, DocWhole } from '@/lib/types'

const INSTALL: DocListed = { section: 'start', page: 'install', title: 'Install and start', summary: 'From an empty server to a console you can sign in to.' }
const EXITS: DocListed = { section: 'trading', page: 'exits', title: 'Exits', summary: 'Why and when WATA sells a position.' }
const CALENDAR: DocListed = { section: 'trading', page: 'market-hours', title: 'Market hours', summary: 'When WATA trades, and when it does not.' }

export const DOCS: Docs = {
  title: 'WATA’s documentation',
  summary: 'How WATA works, and how to use it.',
  sections: [
    { id: 'start', title: 'Start', pages: [{ ...INSTALL, explains: ['/system'] }] },
    { id: 'trading', title: 'Trading', pages: [
      { ...EXITS, explains: ['/exits', '/config/exits'] },
      { ...CALENDAR, explains: ['/market-calendar'] },
    ] },
  ],
}

export const EXITS_PAGE: DocWhole = {
  ...EXITS,
  explains: ['/exits', '/config/exits'],
  text: [
    'WATA sells for one of these reasons.',
    '',
    '## Stop-loss',
    '',
    'The turbo is sold once it has lost what you set. See [Install and start](/docs/start/install#passwords).',
    '',
    '![A position that follows the index up](/api/docs/pictures/stop.svg?v=0123456789ab)',
    '',
    '## Trailing stop',
    '',
    '### How far it follows',
    '',
    'By as much as you say.',
  ].join('\n'),
  pictures: { '/api/docs/pictures/stop.svg?v=0123456789ab': { width: 760, height: 300, dark: '/api/docs/pictures/stop-dark.svg?v=ba9876543210' } },
  previous: INSTALL,
  next: CALENDAR,
}
