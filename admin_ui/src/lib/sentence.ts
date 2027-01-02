/** What another program said, as a sentence that another can follow: with its full stop. */
export function withFullStop(text: string): string {
  const said = text.trimEnd()
  return said === '' || /[.!?…]$/.test(said) ? said : `${said}.`
}
