import { formatPercent } from 'ioiti-ui'

// A percentage takes no space before its sign, on every page: "95%". `formatPercent` of ioiti-ui writes what was measured,
// to so many figures; these two write what somebody typed.

/** A percentage as it was typed, no nought added: "50%", "33.33%", "+2.5%" when its sign counts. */
export function typedPercent(value: number, withSign = false): string {
  return formatPercent(value, withSign, Math.min((String(value).split('.')[1] ?? '').length, 2))
}

/** A value with its unit: "-10%", "24 points". */
export function withUnit(value: string | number, unit: string): string {
  return unit.startsWith('%') ? `${value}${unit}` : `${value} ${unit}`
}
