import { formatNumber } from 'ioiti-ui'

/** So many of something, in words: "1 trade", "3 trades", "2 losses" (given `many` where an s does not do). */
export function plural(count: number, one: string, many = `${one}s`): string {
  return `${formatNumber(count)} ${count === 1 ? one : many}`
}
