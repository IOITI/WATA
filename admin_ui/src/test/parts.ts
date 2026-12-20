import { screen, waitFor, within } from '@testing-library/react'

type Name = string | RegExp

/**
 * A part of a sheet, a dialog or a panel (ioiti-ui's `Section`), found by the name of its heading. A Section is no
 * landmark: a screen reader moves through the parts by their headings, and a test finds a part the same way, then what
 * it holds. Within a panel or a dialog when the page has several parts of one name.
 */
export function getPart(name: Name, container?: HTMLElement): HTMLElement {
  const heading = (container ? within(container) : screen).getByRole('heading', { name })
  const part = heading.closest('section')
  if (!part) throw new Error(`The heading ${String(name)} heads no part`)
  return part
}

export function findPart(name: Name, container?: HTMLElement): Promise<HTMLElement> {
  return waitFor(() => getPart(name, container))
}
