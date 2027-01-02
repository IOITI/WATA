import { formatNumber } from 'ioiti-ui'

/** So many of something, in words: "1 trade", "3 trades", "2 losses" (given `many` where an s does not do). */
export function plural(count: number, one: string, many = `${one}s`): string {
  return `${formatNumber(count)} ${count === 1 ? one : many}`
}

/** What a service says of itself, its counts with their noun: "3 rule(s) on" is "3 rules on". Its own words are the trading services'. */
export function counted(said: string): string {
  return said.replace(/\b(\d{1,9}) ((?:[a-z]{1,20} )?[a-z]{1,20})\(s\)/gi, (_, count: string, noun: string) => `${count} ${noun}${count === '1' ? '' : 's'}`)
}
