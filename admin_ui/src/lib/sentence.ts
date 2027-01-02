/** A text with a capital: what begins a sentence, a tile or a cell of its own. */
export function capital(text: string): string {
  return `${text.charAt(0).toUpperCase()}${text.slice(1)}`
}

/** What another program said, as a sentence that another can follow: with its full stop. */
export function withFullStop(text: string): string {
  const said = text.trimEnd()
  return said === '' || /[.!?…]$/.test(said) ? said : `${said}.`
}
