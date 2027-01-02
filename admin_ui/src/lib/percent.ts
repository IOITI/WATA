import { formatNumber, formatPercent } from 'ioiti-ui'

// A percentage takes no space before its sign, on every page: "95%", and an amount has its currency first: "€5".
// `formatPercent` and `formatMoney` of ioiti-ui write what was measured, to so many figures; these write what somebody typed,
// and a price finer than a cent.

/** A percentage as it was typed, no nought added: "50%", "33.33%", "+2.5%" when its sign counts. */
export function typedPercent(value: number, withSign = false): string {
  return formatPercent(value, withSign, Math.min((String(value).split('.')[1] ?? '').length, 2))
}

/** A value with its unit: "-10%", "€1000", "24 points". */
export function withUnit(value: string | number, unit: string): string {
  if (unit === '€' || unit === '$') {
    const said = String(value)
    return /^[-−]/.test(said) ? `−${unit}${said.slice(1)}` : `${unit}${said}`
  }
  return unit.startsWith('%') ? `${value}${unit}` : `${value} ${unit}`
}

/** A turbo's price, or what one costs more, to a tenth of a cent and finer: "€0.003". */
export function finePrice(euros: number, digits = 3): string {
  return withUnit(formatNumber(euros, digits), '€')
}
