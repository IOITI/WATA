/// <reference types="node" />
// What a run of a Pine script leaves behind, every bar of it: to hold two ways of running one to each other. The scripts
// are made up, and read together most of what PineTS runs. Used by the tests of the runner's pieces
// (features/ta/engine/pieces.ts) and by those of what is changed of PineTS (vite/pinetsFaster.ts).

import { createHash } from 'node:crypto'

/** Functions with a state of their own, types, methods, collections, every loop and branch, history of all of them. */
const LANGUAGE = `//@version=6
indicator("Language", max_bars_back = 200)
enum Side
    up = "Up"
    down = "Down"
type Swing
    int bar = 0
    float level = na
    Side side = Side.up
type Leg
    Swing first
    Swing second
    array<float> path
method length(Leg this) =>
    na(this.second) ? 0.0 : math.abs(this.second.level - this.first.level)
smoothed(float source, simple int size) =>
    var float kept = na
    kept := na(kept) ? source : kept + (source - kept) / size
    kept
both(float source) =>
    float fast = smoothed(source, 3)
    float slow = smoothed(source, 9)
    [fast, slow, fast - slow]
counted(bool what) =>
    var int times = 0
    if what
        times += 1
    times
[quick, calm, apart] = both(close)
[quickHigh, calmHigh, _] = both(high)
var Swing last = Swing.new()
var array<Leg> legs = array.new<Leg>()
var map<string, float> seen = map.new<string, float>()
var matrix<float> grid = matrix.new<float>(2, 3, 0.0)
varip int ticks = 0
ticks += 1
bool turned = apart > 0 != apart[1] > 0 and bar_index > 5
if turned
    Swing next = Swing.new(bar_index, close, apart > 0 ? Side.up : Side.down)
    Leg leg = Leg.new(last, next, array.from(open, high, low, close))
    legs.push(leg)
    if legs.size() > 4
        legs.shift()
    last := next
float total = 0.0
for [index, leg] in legs
    total += leg.length() * (index + 1)
for leg in legs
    if na(leg.first.level)
        continue
    total -= array.max(leg.path) - array.min(leg.path)
int walked = 0
while walked < 12
    if close[walked] > close + 20
        break
    walked += 1
float mean = 0.0
for step = 10 to 1 by 3
    mean += nz(close[step], close) / 4
string kind = switch
    turned and apart > 0 => "turned up"
    turned => "turned down"
    walked >= 12 => "quiet"
    => "far"
seen.put(kind, nz(seen.get(kind)) + 1)
grid.set(bar_index % 2, bar_index % 3, close - calm)
float spread = switch last.side
    Side.up => quickHigh - calmHigh
    Side.down => calmHigh - quickHigh
float nested = if apart > 0
    if apart > apart[1]
        2.0
    else
        1.0
else
    -1.0
nested := nested + nz(nested[1]) / 2
plot(quick, "Quick")
plot(calm, "Calm", color = apart > 0 ? color.green : color.new(color.red, 40))
plot(total, "Total")
plot(mean, "Mean")
plot(spread, "Spread")
plot(nested, "Nested")
plot(grid.avg(), "Grid")
plot(counted(turned) * 100 + counted(kind == "quiet"), "Counted")
plot(nz(seen.get("quiet")), "Seen")
alertcondition(turned and apart > 0, "Turned up", '{"level": "{{plot("Quick")}}"}')
alertcondition(turned and apart <= 0, "Turned down")
if turned
    alert(kind + " at " + str.tostring(close, "#.##") + " after " + str.tostring(walked), alert.freq_all)
`

/** What ta. and math. keep from one bar to the next. */
const AVERAGES = `//@version=6
indicator("Averages")
length = input.int(9, "Length", minval = 1)
source = input.source(hlc3, "Source")
[middle, upper, lower] = ta.bb(source, length, 2.0)
[macdLine, signalLine, histogram] = ta.macd(close, 6, 13, 5)
[plus, minus, adx] = ta.dmi(7, 7)
[line, direction] = ta.supertrend(2.0, 5)
anchor = bar_index % 60 == 0
[vwap, above, below] = ta.vwap(hlc3, anchor, 1)
up = ta.crossover(ta.ema(close, 5), ta.sma(close, length))
down = ta.crossunder(ta.ema(close, 5), ta.sma(close, length))
plot(ta.rsi(close, length), "RSI")
plot(ta.atr(length), "ATR")
plot(ta.wma(close, length) + ta.rma(close, length) + ta.vwma(close, length) + ta.hma(close, length) + ta.swma(close), "Averages")
plot(upper - lower + middle, "Bands")
plot(histogram, "MACD")
plot(adx + plus - minus, "ADX")
plot(line * direction, "Supertrend")
plot(vwap + above - below, "VWAP")
plot(ta.highest(high, length) - ta.lowest(low, length) + ta.highestbars(high, length), "Range")
plot(ta.stdev(close, length) + ta.dev(close, length) + ta.variance(close, length), "Spread")
plot(ta.linreg(close, length, 0) + ta.percentrank(close, length) + ta.cci(close, length) + ta.mom(close, length), "Others")
plot(ta.correlation(close, bar_index, length), "Correlation")
plot(nz(ta.pivothigh(high, 3, 3), nz(ta.pivotlow(low, 3, 3))), "Pivots")
plot(nz(ta.valuewhen(up, close, 1)) + nz(ta.barssince(down), -1), "Since")
plot(ta.cum(volume) + ta.change(close, 2) + math.sum(high - low, length), "Sums")
plot(math.round(ta.stoch(close, high, low, length), 2) + math.sign(ta.tr(true)) + math.avg(open, close), "Maths")
alertcondition(up, "Up")
alertcondition(down, "Down")
`

/** The date and time of a bar in one zone and another, sessions, moments made from their parts. */
const TIMES = `//@version=6
indicator("Times")
zone = input.string("Europe/Paris", "Zone", options = ["Europe/Paris", "America/New_York", "Asia/Kolkata", "UTC+2"])
hours = input.session("0900-1730", "Hours")
minutes = hour(time, zone) * 60 + minute(time, zone)
started = not na(time(timeframe.period, hours, zone)) and na(time(timeframe.period, hours, zone)[1])
nine = timestamp(zone, year(time, zone), month(time, zone), dayofmonth(time, zone), 9, 0, 0)
plot(minutes, "Minutes")
plot(second(time_close, "America/New_York") + dayofweek(time, zone) * 100 + weekofyear(time, zone) * 1000, "Days")
plot(hour(time[1], "America/New_York"), "New York, a bar ago")
plot(hour + minute + dayofmonth + month + year, "Plain")
plot((time - nine) / 60000, "Since nine")
plot(timestamp("2026-10-25 01:30") - time, "To a date")
plot(started ? 1 : 0, "Started")
plot(timeframe.change("60") ? 1 : 0, "New hour")
plot(str.length(str.format_time(time, "yyyy-MM-dd HH:mm:ss", zone)), "Said")
if started
    alert(str.format_time(time, "EEE d MMM HH:mm", zone))
`

/** An input of every kind, given and not. */
const INPUTS = `//@version=6
indicator("Inputs")
enum Way
    long = "Long only"
    both = "Both ways"
size = input(14, "Size")
label_ = input("some words", title = "Words")
on = input(true, "On")
src = input(hl2, "Any source")
whole = input.int(3, "Whole", minval = 1, maxval = 50, step = 2, tooltip = "One of them", group = "Numbers", inline = "a")
part = input.float(defval = -0.5, title = "Part", minval = -1.0, maxval = 1.0, step = 0.25, group = "Numbers", inline = "a", confirm = false)
pick = input.string("two", "Pick", options = ["one", "two", "three"], group = "Texts")
turns = input.int(5, "Turns", options = [3, 5, 8])
flag = input.bool(false, "Flag")
shade = input.color(color.new(color.blue, 30), "Shade")
plain = input.color(#FF8800, "Plain")
way = input.enum(Way.both, "Way")
level = input.price(25000.0, "Level")
when = input.time(timestamp("2026-10-15T07:00:00Z"), "When")
hours = input.session("0800-1200", "Hours")
symbol = input.symbol("CAPITAL:CAPITAL_US100", "Symbol")
frame = input.timeframe("15", "Frame")
words = input.text_area("a few\\nlines", "Lines")
other = input.source(close, "Another source")
again = input.int(minval = 1, defval = 2, title = "By name")
float used = ta.sma(other, whole) * part + ta.ema(src, turns) + (on ? size : 0) + (flag ? 1 : 0)
plot(used, "Used", color = close > level ? shade : plain)
plot(time >= when ? str.length(pick) + str.length(words) + str.length(label_) : str.length(symbol), "Texts")
plot(way == Way.both ? again : -again, "Way")
plot(str.length(hours) + str.length(frame), "Others")
alertcondition(ta.cross(close, level), "Level")
`

/** Labels, lines, boxes, tables and the rest, made, moved and deleted. */
const DRAWINGS = `//@version=6
indicator("Drawings", overlay = true, max_labels_count = 12, max_lines_count = 10, max_boxes_count = 6)
var line trail = na
var array<label> marks = array.new<label>()
var array<box> ranges = array.new<box>()
var table board = table.new(position.top_right, 2, 2, bgcolor = color.new(color.gray, 80))
bool peak = high > ta.highest(high, 12)[1]
bool trough = low < ta.lowest(low, 12)[1]
if peak
    marks.push(label.new(bar_index, high, str.tostring(high, format.mintick), color = color.green, style = label.style_label_down))
    line old = trail
    trail := line.new(nz(line.get_x2(trail), bar_index - 1), nz(line.get_y2(trail), low), bar_index, high, color = color.teal, width = 2)
    if not na(old)
        linefill.new(old, trail, color.new(color.teal, 85))
if trough
    ranges.push(box.new(bar_index - 5, high, bar_index, low, border_color = color.red, bgcolor = color.new(color.red, 90)))
    if ranges.size() > 3
        box.delete(ranges.shift())
if marks.size() > 5
    label.delete(marks.shift())
if marks.size() > 0
    label.set_text(marks.last(), "last of " + str.tostring(marks.size()))
if not na(trail)
    line.set_x2(trail, bar_index)
if bar_index % 25 == 0 and bar_index > 25
    polyline.new(array.from(chart.point.from_index(bar_index - 20, high), chart.point.from_index(bar_index - 10, low), chart.point.now(close)), closed = false, line_color = color.orange)
table.cell(board, 0, 0, "Marks", text_color = color.white)
table.cell(board, 1, 0, str.tostring(marks.size()))
top = plot(ta.sma(high, 5), "Top", color = color.new(color.green, 60))
bottom = plot(ta.sma(low, 5), "Bottom", color = color.new(color.red, 60))
fill(top, bottom, color = close > open ? color.new(color.green, 90) : na, title = "Between")
hline(25000, "Level")
bgcolor(peak ? color.new(color.green, 90) : trough ? color.new(color.red, 90) : na, title = "Turns")
barcolor(close > open ? color.lime : na)
plotshape(peak, "Peak", shape.triangleup, location.abovebar, color.green, text = "P", size = size.tiny)
plotchar(trough, "Trough", "x", location.belowbar, color.red)
plotarrow(close - open, "Arrow", minheight = 3, maxheight = 12)
plotcandle(open, high, low, close, "Candles", color = close > open ? color.green : color.red)
alertcondition(peak, "Peak", "A peak at {{close}}")
alertcondition(trough, "Trough")
`

/** Orders of a strategy: PineTS's broker reads what the script left at each bar. */
const STRATEGY = `//@version=6
strategy("Orders", overlay = true, initial_capital = 10000, default_qty_type = strategy.percent_of_equity, default_qty_value = 10, pyramiding = 1)
fast = ta.ema(close, input.int(5, "Fast"))
slow = ta.ema(close, input.int(13, "Slow"))
if ta.crossover(fast, slow)
    strategy.entry("Long", strategy.long)
if ta.crossunder(fast, slow)
    strategy.entry("Short", strategy.short)
strategy.exit("Out of long", "Long", stop = strategy.position_avg_price - 40, limit = strategy.position_avg_price + 60)
if bar_index % 90 == 89
    strategy.close_all("Pause")
plot(strategy.equity, "Equity")
plot(strategy.position_size, "Size")
plot(strategy.closedtrades, "Closed")
`

/** Another timeframe of the chart's asset, a tuple of it, and a shorter one: each runs the script on bars of its own. */
const SERIES = `//@version=6
indicator("Series")
length = input.int(4, "Length")
trend(float source) =>
    ta.ema(source, length) - ta.ema(source, 2 * length)
[hourClose, hourTrend] = request.security(syminfo.tickerid, "60", [close, trend(close)])
held = fixnan(request.security(syminfo.tickerid, "60", high))
far = request.security(syminfo.tickerid, "240", ta.sma(close, 3), lookahead = barmerge.lookahead_off)
above = close > nz(hourClose, close)
plot(hourClose, "Hour")
plot(hourTrend, "Hour's trend")
plot(held - low, "Held")
plot(far, "Four hours")
plot(ta.barssince(above), "Since")
alertcondition(above and not above[1], "Above")
`

export const PINE_SCRIPTS = { LANGUAGE, AVERAGES, TIMES, INPUTS, DRAWINGS, STRATEGY, SERIES }

export interface PineCandle {
  openTime: number
  closeTime: number
  open: number
  high: number
  low: number
  close: number
  volume: number
}

const MINUTE = 60_000

/** Bars of ``minutes`` that rise and fall at several paces, over Europe's clock change of 25 October 2026. */
export function pineCandles(count: number, minutes = 15, from = Date.UTC(2026, 9, 24, 3)): PineCandle[] {
  const step = minutes * MINUTE
  return Array.from({ length: count }, (_, index) => {
    const at = (index * minutes) / 15
    const middle = 25_000 + 90 * Math.sin(at / 17) + 35 * Math.sin(at / 3.7) + 6 * Math.cos(at * 1.9)
    const [open, close] = [middle - 5 * Math.sin(at * 2.3), middle + 5 * Math.cos(at * 1.3)].map((price) => Math.round(price * 10) / 10)
    const openTime = from + index * step
    return {
      openTime, closeTime: openTime + step, open, close,
      high: Math.round((Math.max(open, close) + 3 + 2 * Math.sin(at)) * 10) / 10,
      low: Math.round((Math.min(open, close) - 3 - 2 * Math.cos(at)) * 10) / 10,
      volume: 1 + (index % 7),
    }
  })
}

/** The bars of ``minutes`` made of shorter ones, for a script that reads another timeframe. */
function merged(candles: PineCandle[], minutes: number): PineCandle[] {
  const step = minutes * MINUTE
  const found: PineCandle[] = []
  for (const candle of candles) {
    const openTime = Math.floor(candle.openTime / step) * step
    const last = found.at(-1)
    if (last?.openTime === openTime) {
      last.high = Math.max(last.high, candle.high)
      last.low = Math.min(last.low, candle.low)
      last.close = candle.close
      last.volume += candle.volume
    } else {
      found.push({ ...candle, openTime, closeTime: openTime + step })
    }
  }
  return found
}

/** PineTS's provider of one asset, whose longer bars are made of the chart's. */
export function pineProvider(candles: PineCandle[], minutes = 15) {
  return {
    getMarketData: async (_ticker: string, timeframe: string, limit?: number, from?: number, to?: number) => {
      const bars = Number(timeframe) === minutes ? candles : merged(candles, Number(timeframe))
      const asked = bars.filter((bar) => (from === undefined || bar.closeTime > from) && (to === undefined || bar.openTime <= to))
      return limit === undefined ? asked : asked.slice(-limit)
    },
    getSymbolInfo: async (ticker: string) => ({ ticker, tickerid: ticker, description: ticker, type: 'index', timezone: 'UTC', session: '24x7' }),
    configure: () => undefined,
  }
}

interface Left {
  [name: string]: unknown
}

/** Not read: what leads back to the whole run, the bars it was given, and what is kept to answer sooner. */
const PASSED_OVER = new Set(['context', '_context', '_helper', 'marketData', '_drawingHelpers', '_inputOptionsCache', '__wataInputs'])

/**
 * Everything a run left, by name, each as a digest: every variable at every bar, plots, alerts, drawings, the orders of a
 * strategy, what ta. kept. Two runs of a script give the same when each value of theirs is the same, bar for bar.
 */
export function leftBy(run: unknown): Record<string, string> {
  const context = run as Left & { lctx?: Map<string, Left> }
  const seen = new Map<object, number>()
  const digests: Record<string, string> = {}
  const note = (name: string, value: unknown) => {
    const parts: string[] = []
    const read = (one: unknown) => {
      if (one === null || typeof one !== 'object') {
        parts.push(typeof one === 'function' ? `function ${one.name}` : `${typeof one} ${Object.is(one, -0) ? '-0' : String(one)}`)
        return
      }
      const before = seen.get(one)
      parts.push(before === undefined ? `${one.constructor?.name ?? 'object'}{` : `#${before}`)
      if (before !== undefined) return
      seen.set(one, seen.size)
      if (Array.isArray(one) || one instanceof Map || one instanceof Set) for (const held of one) read(held)
      else {
        for (const [key, held] of Object.entries(one)) {
          // A drawing's number goes on from one run to the next of a process: which drawing it is, is read above.
          if (PASSED_OVER.has(key) || (key === 'id' && typeof held === 'number')) continue
          parts.push(key)
          read(held)
        }
      }
      parts.push('}')
    }
    read(value)
    digests[name] = createHash('sha256').update(parts.join('\n')).digest('hex').slice(0, 16)
  }
  const tables = (holder: Left, where: string) => {
    for (const table of ['const', 'var', 'let']) {
      for (const [name, value] of Object.entries((holder[table] ?? {}) as Left)) note(`${where}${table}.${name}`, value)
    }
  }
  tables(context, '')
  for (const [key, local] of context.lctx ?? []) tables(local, `${key}: `)
  for (const [title, plot] of Object.entries(context.plots as Left)) note(`plot ${title}`, plot)
  for (const name of ['alerts', 'warnings', 'result', 'strategy']) note(name, context[name])
  for (const [key, state] of Object.entries((context.taState ?? {}) as Left)) note(`ta ${key}`, state)
  return digests
}
