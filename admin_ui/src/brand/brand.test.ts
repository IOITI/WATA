import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

import { waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

/** A file of the console, from admin_ui. */
const own = (path: string) => readFileSync(join(process.cwd(), path))
/** A file of the logo kit as it was delivered (docs/brand/wata-kit). */
const kit = (path: string) => readFileSync(join(process.cwd(), '../docs/brand/wata-kit', path))
const digest = (bytes: Buffer) => createHash('sha256').update(bytes).digest('hex')

/** What the console copied from the kit, and where from: never edited, a newer kit copied over them. */
const COPIES: [string, string][] = [
  ['public/favicon.ico', 'icone/favicon.ico'],
  ['public/favicon.svg', 'icone/favicon.svg'],
  ['public/apple-touch-icon.png', 'icone/apple-touch-icon.png'],
  ['public/wata-icone-192.png', 'icone/wata-icone-192.png'],
  ['public/wata-icone-512.png', 'icone/wata-icone-512.png'],
  ['public/wata-icone-maskable-512.png', 'icone/wata-icone-maskable-512.png'],
  ['src/brand/wata-logo.js', 'web/wata-logo.js'],
]

interface ManifestIcon {
  src: string
  sizes: string
  type: string
  purpose?: string
}

describe('the logo kit', () => {
  it.each(COPIES)('keeps %s as the kit has it', (copy, original) => {
    expect(digest(own(copy))).toBe(digest(kit(original)))
  })

  it('lets the admin be added to a home screen, on night blue', () => {
    const manifest = JSON.parse(own('public/manifest.webmanifest').toString('utf8'))
    expect(manifest).toMatchObject({
      name: 'WATA Admin',
      short_name: 'WATA',
      id: '/',
      start_url: '/',
      scope: '/',
      display: 'standalone',
      theme_color: '#000B24',
      background_color: '#000B24',
    })
    for (const icon of manifest.icons as ManifestIcon[]) {
      // Each in public/, a PNG of the size it says (its header's width and height).
      const file = own(join('public', icon.src))
      expect(icon.type).toBe('image/png')
      expect(`${file.readUInt32BE(16)}x${file.readUInt32BE(20)}`).toBe(icon.sizes)
    }
    // Android's mask keeps the safe zone of the one made for it alone.
    const masked = (manifest.icons as ManifestIcon[]).filter((icon) => icon.purpose === 'maskable')
    expect(masked.map((icon) => icon.src)).toEqual(['/wata-icone-maskable-512.png'])
  })

  it('names the icons, the manifest and the colour of a phone\'s bar in the page\'s head', () => {
    const page = new DOMParser().parseFromString(own('index.html').toString('utf8'), 'text/html')
    // A parsed document's elements are no elements of the page's window: their attributes are read as they are.
    const href = (selector: string) => page.querySelector(selector)?.getAttribute('href')
    expect(href('link[rel="icon"][sizes="any"]')).toBe('/favicon.ico')
    expect(href('link[rel="icon"][type="image/svg+xml"]')).toBe('/favicon.svg')
    expect(href('link[rel="apple-touch-icon"]')).toBe('/apple-touch-icon.png')
    expect(href('link[rel="manifest"]')).toBe('/manifest.webmanifest')
    expect(page.querySelector('meta[name="theme-color"]')?.getAttribute('content')).toBe('#000B24')
  })

  it('plays as WataLogo asks: its intro once drawn with the attribute, one play at a time', async () => {
    // The kit's own file, not the tests' stand-in (setup.ts).
    await vi.importActual('@/brand/wata-logo.js')
    const logo = document.createElement('wata-logo')
    logo.setAttribute('intro', '')
    document.body.append(logo)
    const svg = logo.shadowRoot?.querySelector('svg') as SVGSVGElement
    expect(svg).toHaveAttribute('aria-label', 'wata')

    await waitFor(() => expect(svg.dataset.play).toBe('intro'))
    // Asked while it plays, nothing changes.
    logo.play('hover')
    expect(svg.dataset.play).toBe('intro')
    // Its star ends last: then it plays again.
    svg.querySelector('.st')?.dispatchEvent(new Event('animationend', { bubbles: true }))
    expect(svg.dataset.play).toBeUndefined()
    logo.play('hover')
    expect(svg.dataset.play).toBe('hover')
    logo.remove()
  })
})
