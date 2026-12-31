// Takes the guide's pictures (docs/guide/pictures) from the console over a made-up WATA, never from a real one: each in light
// and in dark, at twice the size it is shown at, as WebP.
//
//   npm run dev:api                          (in one terminal)
//   npm run pictures                         (in another: all of them; or npm run pictures -- exits-settings going-live)
//
// It drives this machine's Chrome (playwright-core has no browser of its own).

import { mkdir, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

import { chromium } from 'playwright-core'

const CONSOLE = `http://127.0.0.1:${process.env.FAKE_PORT ?? 8082}`
// The made-up console's own (dev/fake_api.py), printed as it starts.
const PASSWORD = 'wata-admin-dev'
const INTO = fileURLToPath(new URL('../../docs/guide/pictures/', import.meta.url))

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

const heading = (name) => (page) => page.getByRole('main').getByRole('heading', { name, exact: true }).first()

/** The frame an element stands in: a panel's, or a setting's on the Configuration page. */
const frameOf = (found) => (page) =>
  found(page).first().locator('xpath=ancestor::*[contains(@class,"rounded-") and contains(@class,"border")][1]')
const panel = (title) => frameOf(heading(title))
const setting = (label) => frameOf((page) => page.getByRole('main').locator('label', { hasText: new RegExp(`^${label}`) }))

/** `at`: the page; `of`: what of it is taken. The window is as wide as makes a panel the width the guide shows it at. */
const PICTURES = {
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

/** The picture as WebP, made by the browser itself. */
async function webp(page, png) {
  const base64 = await page.evaluate(async (data) => {
    const picture = await createImageBitmap(await (await fetch(`data:image/png;base64,${data}`)).blob())
    const canvas = new OffscreenCanvas(picture.width, picture.height)
    canvas.getContext('2d').drawImage(picture, 0, 0)
    const bytes = new Uint8Array(await (await canvas.convertToBlob({ type: 'image/webp', quality: 0.86 })).arrayBuffer())
    let text = ''
    for (const byte of bytes) text += String.fromCharCode(byte)
    return btoa(text)
  }, png.toString('base64'))
  return Buffer.from(base64, 'base64')
}

const browser = await chromium.launch({ channel: 'chrome' })
try {
  await mkdir(INTO, { recursive: true })
  const blank = await (await browser.newContext()).newPage()
  for (const name of asked.length > 0 ? asked : Object.keys(PICTURES)) {
    const { at, of, width = 880 } = PICTURES[name]
    for (const theme of ['light', 'dark']) {
      const context = await browser.newContext({
        baseURL: CONSOLE, viewport: { width, height: 2400 }, deviceScaleFactor: 2, colorScheme: theme, reducedMotion: 'reduce', locale: 'en-GB',
        timezoneId: 'Europe/Paris',
      })
      await context.addInitScript(() => window.localStorage.setItem('wata.sidebar.collapsed', 'true'))
      const signedIn = await context.request.post('/api/session', { data: { password: PASSWORD }, headers: { Origin: CONSOLE } })
      if (!signedIn.ok()) throw new Error(`The console refused the sign-in: ${signedIn.status()}`)
      const page = await context.newPage()
      page.setDefaultTimeout(5000)
      await page.goto(at, { waitUntil: 'load' })
      await page.waitForTimeout(1200)
      const png = await page.screenshot({ clip: await of(page), scale: 'device' })
      const file = path.join(INTO, `${name}${theme === 'dark' ? '-dark' : ''}.webp`)
      const bytes = await webp(blank, png)
      await writeFile(file, bytes)
      console.log(`${path.basename(file)}: ${Math.round(bytes.length / 1000)} kB`)
      await context.close()
    }
  }
} finally {
  await browser.close()
}
