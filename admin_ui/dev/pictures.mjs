// Takes the guide's pictures (docs/guide/pictures) from the console over a made-up WATA, never from a real one: each in light
// and in dark, at twice the size it is shown at, as WebP.
//
//   npm run dev:pictures                     (in one terminal: the made-up WATA on the day the pictures are taken on)
//   npm run pictures                         (in another: all of them; or npm run pictures -- dashboard going-live)
//
// It drives this machine's Chrome (playwright-core has no browser of its own). What a picture shows and the made-up WATA does
// not have as it starts, a backtest or a conversation with the agent, is asked through the console as the pages ask it.

import { mkdir, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

import { chromium } from 'playwright-core'

const CONSOLE = `http://127.0.0.1:${process.env.FAKE_PORT ?? 8082}`
// The made-up console's own (dev/fake_api.py), printed as it starts.
const PASSWORD = 'wata-admin-dev'
const INTO = fileURLToPath(new URL('../../docs/guide/pictures/', import.meta.url))

// ── what of a page is taken ──

/** The smallest part of the window that holds some elements, with a little of the page around them and nothing else in it. */
const holding = (...found) => async (page) => {
  const elements = await Promise.all(found.map((one) => one(page).elementHandle()))
  await page.evaluate((pictured) => {
    const kept = new Set()
    for (const one of pictured) for (let at = one; at; at = at.parentElement) kept.add(at)
    for (const at of kept) {
      if (pictured.includes(at)) continue
      for (const beside of at.children) if (!kept.has(beside)) beside.style.visibility = 'hidden'
    }
  }, elements)
  const boxes = await Promise.all(elements.map((one) => one.boundingBox()))
  const around = 12
  const [left, top] = [Math.min(...boxes.map((box) => box.x)), Math.min(...boxes.map((box) => box.y))].map((edge) => edge - around)
  const right = Math.max(...boxes.map((box) => box.x + box.width)) + around
  const bottom = Math.max(...boxes.map((box) => box.y + box.height)) + around
  return { x: left, y: top, width: right - left, height: bottom - top }
}

/** The whole window, the menu and the top bar with the page. */
const theWindow = async (page) => ({ x: 0, y: 0, ...page.viewportSize() })

/** The page from its title down, without the shell around it: as far as an element goes, or so many pixels. */
const downTo = (end) => async (page) => {
  const [title, column] = await Promise.all([page.getByRole('heading', { level: 1 }), page.getByRole('main')].map((one) => one.boundingBox()))
  const top = title.y - 24
  const last = typeof end === 'number' ? null : await end(page).boundingBox()
  return { x: column.x, y: top, width: column.width, height: last ? last.y + last.height + 12 - top : end }
}

/** What `of` takes, cut just under an element: a page goes on, a picture stops. */
const cutUnder = (of, last) => async (page) => {
  const [clip, box] = [await of(page), await last(page).boundingBox()]
  return { ...clip, height: box.y + box.height + 12 - clip.y }
}

const heading = (name) => (page) => page.getByRole('main').getByRole('heading', { name, exact: true }).first()

/** The frame an element stands in: a panel's, or a setting's on the Configuration page. */
const frameOf = (found) => (page) =>
  found(page).first().locator('xpath=ancestor::*[contains(@class,"rounded-") and contains(@class,"border")][1]')
const panel = (title) => frameOf(heading(title))
const setting = (label) => frameOf((page) => page.getByRole('main').locator('label', { hasText: new RegExp(`^${label}`) }))

// ── what the made-up WATA is asked first ──

/** Something made once, whichever pictures show it. */
const once = (make) => {
  let made
  return (ask) => (made ??= make(ask))
}

async function until(done, seconds = 120) {
  for (let waited = 0; waited < seconds; waited++) {
    const found = await done()
    if (found) return found
    await new Promise((resolve) => setTimeout(resolve, 1000))
  }
  throw new Error(`Not done after ${seconds} s`)
}

const RUN = 'EMA cross 20/50, 3 minutes'
/**
 * The backtests, by their names: one script, its two lengths and its bars changed. The first is the one the pictures read.
 * They stop for the day at the example's own target: the made-up day's is higher, for its open position (dev/console.py).
 */
const BACKTESTS = { [RUN]: ['3', 20, 50], 'EMA cross 9/21, 10 minutes': ['10', 9, 21], 'EMA cross 12/26, 5 minutes': ['5', 12, 26] }

const script = async (ask) => (await ask('/api/ta/scripts')).items.find((one) => one.name === 'EMA cross')

const backtests = once(async (ask) => {
  const { id, version } = await script(ask)
  const there = async () => (await ask('/api/backtests')).items.filter((one) => one.name in BACKTESTS)
  const known = (await there()).map((one) => one.name)
  for (const [name, [timeframe, ...lengths]] of Object.entries(BACKTESTS)) {
    if (known.includes(name)) continue
    await ask('/api/backtests', {
      name, from: '2026-11-02', to: '2026-12-16', indice: 'us100', changes: { day_profit_target: 1.7 }, baseline: { repetitions: 100 },
      source: {
        kind: 'pine', script: { id, version }, asset: { provider: 'capital', key: 'US100' }, side: 'bid',
        bars: { type: 'time', timeframe }, inputs: lengths.map((value, place) => ({ id: `in_${place}`, value })),
        alerts: [{ title: 'Cross up', action: 'long' }, { title: 'Cross down', action: 'short' }],
      },
    })
  }
  return until(async () => {
    const runs = await there()
    return runs.length === Object.keys(BACKTESTS).length && runs.every((one) => one.status.state === 'done') && runs
  })
})
const run = async (ask) => (await backtests(ask)).find((one) => one.name === RUN).id
/** The configurations of those runs, in their order: the letters of Market days. */
const configurations = async (ask) => {
  await backtests(ask)
  const { items } = await ask('/api/backtests/configurations')
  return Object.keys(BACKTESTS).map((name) => `configurations=${items.find((one) => one.name === name).id}`).join('&')
}

const conversation = once(async (ask) => {
  const about = { kind: 'run', id: await run(ask) }
  const [known] = (await ask(`/api/agent/conversations?subject=run:${about.id}`)).items
  const { id } = known ?? await ask('/api/agent/conversations', { prompt: 'Can this run be believed? Where does it lose, and what would you try?', subject: about })
  await until(async () => !['queued', 'running', 'waiting'].includes((await ask(`/api/agent/conversations/${id}`)).status))
  return id
})

/** The signal of 15:45 in Paris that became an order: the live rule's. */
const signal = async (ask) =>
  (await ask('/api/journal?limit=60')).items.find((one) => one.signal_timestamp.includes('T14:45:00') && one.position_id).signal_uuid

/** The conversation's answer, without the list of what the agent did to find it. */
const answerAlone = (page) => page.getByRole('main').getByRole('button', { name: /^Steps/ }).click()

/** What the page has opened of itself, folded: a timeline's moments say when, each on its line. */
const foldAll = async (page) => {
  const open = page.getByRole('main').getByRole('list').locator('button[aria-expanded="true"]')
  while ((await open.count()) > 0) await open.first().click()
}

/** Sections of the menu opened: all but Trading's are folded in a browser that opens the console for the first time. */
const unfold = (...sections) => async (page) => {
  for (const name of sections) await page.getByRole('navigation').getByRole('button', { name, exact: true }).click()
}

/** RUN asked in the form of a new backtest, as the guide's walkthrough asks it, as far as the step that starts it. */
const askTheRun = async (page) => {
  const form = page.getByRole('main')
  const next = () => form.getByRole('button', { name: 'Next', exact: true }).click()
  const [minutes, ...lengths] = BACKTESTS[RUN]
  await form.locator('select').filter({ hasText: 'Other length…' }).selectOption({ label: 'Other length…' })
  await form.getByRole('textbox', { name: 'Length of the bars' }).fill(minutes)
  await next()
  for (const [place, name] of ['Fast length', 'Slow length'].entries()) await form.getByLabel(name).fill(String(lengths[place]))
  for (const [alert, signal] of [['Cross up', 'Long'], ['Cross down', 'Short']]) {
    await form.getByRole('combobox', { name: `What “${alert}” becomes` }).selectOption({ label: signal })
  }
  await next()
  // The session of the pictures' day is not over: the period ends the day before.
  await form.getByRole('button', { name: /2 Nov 2026/ }).click()
  await page.getByRole('button', { name: /^Monday, 2 November/ }).click()
  await page.getByRole('button', { name: /next month/i }).click()
  await page.getByRole('button', { name: /^Wednesday, 16 December/ }).click()
  await form.getByText(/^33 days of the 45 can be traded/).waitFor()
  await next()
  await next()
  await form.getByLabel('Name (optional)').fill(RUN)
  await form.getByLabel('Name (optional)').blur()
}

// ── the pictures ──

/** The width of a window that gives a page of tables and charts its place. */
const WIDE = 1100

/**
 * `at`: the page, or what finds its address; `of`: what of it is taken, the smallest part that holds something unless it says
 * otherwise. The window is as wide as makes a panel the width the guide shows it at, with the menu folded unless `menu` is set.
 * `phones`: pages on a phone, side by side, each with what is done on it first.
 */
const PICTURES = {
  dashboard: { at: '/', of: theWindow, width: 1360, height: 1020, menu: true, first: unfold('Results', 'Research', 'Technical Analysis') },
  'signal-path': { at: async (ask) => `/signals/${await signal(ask)}`, of: downTo(860), width: WIDE, first: foldAll },
  'signal-rules': { at: '/ta/signals', of: downTo(860), width: WIDE },
  indicator: { at: async (ask) => `/ta/indicators/${(await script(ask)).id}?tab=chart`, of: downTo(panel('On a chart')), width: WIDE },
  'new-backtest': {
    at: async (ask) => `/backtests/new?script=${(await script(ask)).id}`, width: WIDE, first: askTheRun,
    of: downTo(frameOf((page) => page.getByRole('button', { name: 'Start the backtest' }))),
  },
  // With what the agent said of the run, which its conversation leaves on the run's page.
  backtest: {
    at: async (ask) => `/backtests/${await conversation(ask) && await run(ask)}`, width: WIDE,
    of: downTo((page) => page.getByText(/days asked were traded/)),
  },
  'market-days': {
    at: async (ask) => `/market-days?${await configurations(ask)}`, width: WIDE,
    of: cutUnder(holding(panel('December 2026'), panel('Configurations by kind of day')), (page) => page.getByText(/cells tested together/)),
  },
  'ai-agent': {
    at: async (ask) => `/agent/${await conversation(ask)}`, width: WIDE, first: answerAlone,
    of: cutUnder(holding((page) => page.getByRole('article', { name: 'Request 1' })), frameOf((page) => page.getByText('Its total, day after day', { exact: true }))),
  },
  phones: {
    phones: [
      { at: '/' },
      { at: '/', first: (page) => page.getByRole('button', { name: /^Navigation/ }).click() },
      { at: async (ask) => `/signals/${await signal(ask)}` },
    ],
  },
  'exits-settings': {
    at: '/config/exits',
    of: holding(heading('Stop-loss, take-profit and trailing stop'), setting('Stop-loss'), setting('Take-profit')),
  },
  // The rule that has been in shadow for some days (dev/fake_ta.py, PAPER_RULE_ID).
  'going-live': { at: '/ta/signals/00000000a1a1', of: holding(panel('Going live')) },
}

const asked = process.argv.slice(2)
const unknown = asked.filter((name) => !PICTURES[name])
if (unknown.length > 0) throw new Error(`No picture named ${unknown.join(', ')}: ${Object.keys(PICTURES).join(', ')}`)

// ── taking them ──

/** Pictures taken one beside the other (one alone most often) as WebP, made by the browser itself. */
async function webp(page, taken, line) {
  const base64 = await page.evaluate(async ([pictures, colour]) => {
    const drawn = await Promise.all(pictures.map(async (data) => createImageBitmap(await (await fetch(`data:image/png;base64,${data}`)).blob())))
    const alone = drawn.length === 1
    const [apart, round] = alone ? [0, 0] : [48, 72]
    const canvas = new OffscreenCanvas(drawn.reduce((all, one) => all + one.width + apart, apart), drawn[0].height + 2 * apart)
    const brush = canvas.getContext('2d')
    let left = apart
    for (const one of drawn) {
      brush.save()
      brush.beginPath()
      brush.roundRect(left, apart, one.width, one.height, round)
      brush.clip()
      brush.drawImage(one, left, apart)
      brush.restore()
      if (!alone) {
        brush.strokeStyle = colour
        brush.lineWidth = 4
        brush.stroke()
      }
      left += one.width + apart
    }
    const bytes = new Uint8Array(await (await canvas.convertToBlob({ type: 'image/webp', quality: 0.86 })).arrayBuffer())
    let text = ''
    for (const byte of bytes) text += String.fromCharCode(byte)
    return btoa(text)
  }, [taken.map((png) => png.toString('base64')), line])
  return Buffer.from(base64, 'base64')
}

const browser = await chromium.launch({ channel: 'chrome' })

/** A page of the console, signed in, at the hour it is for the made-up WATA. */
async function opened({ at, width = 880, height = 2400, menu = false, first }, theme, phone = false) {
  const context = await browser.newContext({
    baseURL: CONSOLE, viewport: phone ? { width: 390, height: 844 } : { width, height }, isMobile: phone, hasTouch: phone,
    deviceScaleFactor: 2, colorScheme: theme, reducedMotion: 'reduce', locale: 'en-GB', timezoneId: 'Europe/Paris',
  })
  const ask = async (address, body) => {
    const answer = await (body ? context.request.post(address, { data: body, headers: { Origin: CONSOLE } }) : context.request.get(address))
    if (!answer.ok()) throw new Error(`${address}: ${answer.status()} ${(await answer.text()).slice(0, 300)}`)
    return answer.status() === 204 ? null : answer.json()
  }
  await ask('/api/session', { password: PASSWORD })
  const hour = Date.parse((await context.request.get('/api/session')).headers().date)
  await context.addInitScript(([ahead, folded]) => {
    window.localStorage.setItem('wata.sidebar.collapsed', String(folded))
    const Machine = Date
    window.Date = class extends Machine {
      constructor(...given) {
        super(...(given.length > 0 ? given : [Machine.now() + ahead]))
      }
      static now() {
        return Machine.now() + ahead
      }
    }
  }, [hour - Date.now(), !menu])
  const page = await context.newPage()
  page.setDefaultTimeout(5000)
  await page.goto(typeof at === 'string' ? at : await at(ask), { waitUntil: 'load' })
  await page.waitForTimeout(2000)
  if (first) {
    await first(page)
    await page.waitForTimeout(800)
  }
  return page
}

async function taken(picture, theme) {
  if (picture.phones) {
    const found = []
    for (const one of picture.phones) {
      const page = await opened(one, theme, true)
      found.push(await page.screenshot({ scale: 'device' }))
      await page.context().close()
    }
    return found
  }
  const page = await opened(picture, theme)
  const png = await page.screenshot({ clip: await picture.of(page), scale: 'device' })
  await page.context().close()
  return [png]
}

try {
  await mkdir(INTO, { recursive: true })
  const blank = await (await browser.newContext()).newPage()
  for (const name of asked.length > 0 ? asked : Object.keys(PICTURES)) {
    await Promise.all(['light', 'dark'].map(async (theme) => {
      const file = path.join(INTO, `${name}${theme === 'dark' ? '-dark' : ''}.webp`)
      const bytes = await webp(blank, await taken(PICTURES[name], theme), theme === 'dark' ? '#404040' : '#d4d4d4')
      await writeFile(file, bytes)
      console.log(`${path.basename(file)}: ${Math.round(bytes.length / 1000)} kB`)
    }))
  }
} finally {
  await browser.close()
}
