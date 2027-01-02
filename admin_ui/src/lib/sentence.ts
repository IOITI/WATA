import { formatDay } from 'ioiti-ui'

/** A text with a capital: what begins a sentence, a tile or a cell of its own. */
export function capital(text: string): string {
  return `${text.charAt(0).toUpperCase()}${text.slice(1)}`
}

/** What another program said, as a sentence that another can follow: with its full stop. */
export function withFullStop(text: string): string {
  const said = text.trimEnd()
  return said === '' || /[.!?…]$/.test(said) ? said : `${said}.`
}

/**
 * What a service says of itself, written as the pages write: "3 rule(s) on" is "3 rules on", "64 %" is "64%", and
 * "2026-12-17 15:12" is "17 Dec 2026, 15:12". Its words stay its own: a change there would make another program of it.
 */
export function asPagesWrite(said: string): string {
  return said
    .replace(/\b(\d{1,9}) ((?:[a-z]{1,20} )?[a-z]{1,20})\(s\)/gi, (_, count: string, noun: string) => `${count} ${noun}${count === '1' ? '' : 's'}`)
    .replace(/(\d) %/g, '$1%')
    // A day by itself: not the one of a file's name.
    .replace(/(^|[\s("“])(20\d\d-\d\d-\d\d)(?: (\d\d:\d\d(?::\d\d)?))?(?=$|[\s),;:"”]|\.(?:\s|$))/g, (_, before: string, day: string, time?: string) =>
      `${before}${formatDay(day)}${time ? `, ${time}` : ''}`)
}
