/**
 * A stand-in for lightweight-charts in tests: jsdom has no canvas to draw on.
 * It draws nothing and records what ioiti-ui's CandlestickChart asks of the
 * library, in order; its time scale holds the time points of its series as the
 * library's does. As the one of the package's own tests (test/fake-charts.ts
 * there): what the chart asks more of the library goes in here too.
 *
 *   vi.mock('lightweight-charts', async () => (await import('@/test/fakeCharts')).fakeLightweightCharts)
 *
 * The package imports the library, not the admin: `test.server.deps.inline`
 * (vite.config.ts) has Vitest load its chart itself, so that the mock reaches it.
 */

import { fakeCanvas } from './fakeCanvas'

type Point = Record<string, unknown> & { time: number }

export interface FakeSeries {
  type: 'Candlestick' | 'Line' | 'Histogram'
  /** The panel it was added to: 0 for the prices, 1 under them. */
  pane: number
  options: Record<string, unknown>
  data: Point[]
  /** What was given to `update`, in order: the last bar changed, or one added after it. */
  updates: Point[]
  markers: Record<string, unknown>[]
  /** The options of its price scale (the volume's margins under the prices). */
  scaleOptions: Record<string, unknown>
  removed: boolean
}

export interface FakeChart {
  container: HTMLElement
  options: Record<string, any>
  series: FakeSeries[]
  /** Every call that changes what is drawn, in the order it was made. */
  calls: string[]
  fits: number
  /** The last range of times the chart was told to bring into view. */
  range: { from: number; to: number } | null
  /** What is in view, in logical indexes (a time point each); null before the chart has any. */
  logical: { from: number; to: number } | null
  /** Where the crosshair was put by `setCrosshairPosition`; null once cleared. */
  crosshair: { price: number; time: number } | null
  removed: boolean
  /** Moves the pointer over the chart as the library tells of it: to a time, or off the chart (none). */
  hover: (time?: number) => void
  /**
   * Moves the crosshair as the library does by itself: kept on its pixel while the view slides, over another time. One that
   * is not there (none put it, or it was taken away) stays so, and is told of to nobody.
   */
  carry: (time: number) => void
  /** Moves the view as the reader does by the wheel: to these logical indexes. */
  show: (logical: { from: number; to: number }) => void
  /** The time points of its series, in order: what the logical indexes count. */
  times: () => number[]
}

export const charts: FakeChart[] = []

export function resetCharts() {
  charts.length = 0
}

/** The chart on the page. Fails when there is none, or more than one still alive. */
export function theChart(): FakeChart {
  const alive = charts.filter((chart) => !chart.removed)
  if (alive.length !== 1) throw new Error(`Expected one chart on the page, found ${alive.length}`)
  return alive[0]
}

export function seriesOf(chart: FakeChart, type: FakeSeries['type'], pane?: number): FakeSeries | undefined {
  return chart.series.find((series) => series.type === type && !series.removed && (pane === undefined || series.pane === pane))
}

export function allSeriesOf(chart: FakeChart, type: FakeSeries['type']): FakeSeries[] {
  return chart.series.filter((series) => series.type === type && !series.removed)
}

type CrosshairEvent = { time?: number; point?: { x: number; y: number }; sourceEvent?: unknown }

/** Options copied part by part, their functions kept (a formatter): what the chart was made with stays as it was. */
function copied(options: Record<string, any>): Record<string, any> {
  return Object.fromEntries(
    Object.entries(options).map(([key, value]) => [key, value && typeof value === 'object' && !Array.isArray(value) ? copied(value) : value]),
  )
}

function createChart(container: HTMLElement, options: Record<string, any>) {
  const crosshairHandlers = new Set<(event: CrosshairEvent) => void>()
  const rangeHandlers = new Set<() => void>()
  const times = () =>
    [...new Set(chart.series.filter((series) => !series.removed).flatMap((series) => series.data.map((point) => point.time)))].sort(
      (a, b) => a - b,
    )
  const tell = (event: CrosshairEvent) => crosshairHandlers.forEach((handler) => handler(event))
  // The crosshair is there: under a pointer, or where it was put.
  let there = false
  const chart: FakeChart = {
    container,
    options: copied(options),
    series: [],
    calls: [],
    fits: 0,
    range: null,
    logical: null,
    crosshair: null,
    removed: false,
    // A pointer's move comes with the event that made it, and a place on the chart.
    hover: (time) => {
      there = time !== undefined
      tell(time === undefined ? { sourceEvent: {} } : { time, point: { x: 10, y: 10 }, sourceEvent: {} })
    },
    // The library's own move of it, as the view slides under a crosshair kept on its pixel: it tells of it without one.
    carry: (time) => {
      if (!there) return
      if (chart.crosshair) chart.crosshair = { price: Number.NaN, time }
      tell({ time, point: { x: 10, y: 10 } })
    },
    show: (logical) => moved(logical),
    times,
  }
  charts.push(chart)

  const moved = (logical: { from: number; to: number } | null) => {
    chart.logical = logical
    rangeHandlers.forEach((handler) => handler())
  }
  /** The index of a time among the time points: the nearest at or before it, where it is none of them. */
  const indexOf = (time: number) => {
    const all = times()
    let found = 0
    all.forEach((each, index) => {
      if (each <= time) found = index
    })
    return found
  }

  return {
    addSeries(type: FakeSeries['type'], seriesOptions: Record<string, unknown> = {}, pane = 0) {
      const series: FakeSeries = {
        type,
        pane,
        options: { ...seriesOptions },
        data: [],
        updates: [],
        markers: [],
        scaleOptions: {},
        removed: false,
      }
      chart.series.push(series)
      chart.calls.push(`add ${type}`)
      return {
        fake: series,
        setData(data: Point[]) {
          series.data = data
          chart.calls.push(`${type} data ${data.length}`)
        },
        update(point: Point) {
          // As the library: a point before the last one is refused.
          const last = series.data[series.data.length - 1]
          if (last && point.time < last.time) throw new Error('Cannot update oldest data')
          series.updates.push(point)
          const before = times().length
          if (last && last.time === point.time) series.data = [...series.data.slice(0, -1), point]
          else series.data = [...series.data, point]
          chart.calls.push(`${type} update`)
          // As the library: the view slides with a point added past the last, while that one was in view, if only a part of it.
          const added = times().length - before
          if (added > 0 && chart.logical && Math.ceil(chart.logical.to) >= before - 1) moved({ from: chart.logical.from + added, to: chart.logical.to + added })
        },
        priceScale() {
          return {
            applyOptions(changes: Record<string, unknown>) {
              Object.assign(series.scaleOptions, changes)
            },
          }
        },
        applyOptions(changes: Record<string, unknown>) {
          Object.assign(series.options, changes)
        },
      }
    },
    // As the library: the options given go into those it has, part by part (a look applied where the chart stands).
    applyOptions(changes: Record<string, any>) {
      const merge = (into: Record<string, any>, from: Record<string, any>) => {
        for (const [key, value] of Object.entries(from)) {
          if (value && typeof value === 'object' && !Array.isArray(value)) merge((into[key] ??= {}), value)
          else into[key] = value
        }
      }
      merge(chart.options, changes)
    },
    removeSeries(api: { fake: FakeSeries }) {
      api.fake.removed = true
      chart.calls.push(`remove ${api.fake.type}`)
    },
    panes() {
      const count = chart.series.some((series) => series.pane === 1 && !series.removed) ? 2 : 1
      return Array.from({ length: count }, () => ({ setStretchFactor() {} }))
    },
    timeScale() {
      return {
        applyOptions(changes: Record<string, unknown>) {
          chart.options.timeScale = { ...chart.options.timeScale, ...changes }
        },
        // As the library: every bar whole, from the left edge of the first to the right edge of the last.
        fitContent() {
          chart.fits += 1
          chart.calls.push('fit')
          const count = times().length
          moved(count ? { from: -0.5, to: count - 0.5 } : null)
        },
        setVisibleRange(range: { from: number; to: number }) {
          chart.range = range
          chart.calls.push('range')
          moved({ from: indexOf(range.from), to: indexOf(range.to) })
        },
        getVisibleRange() {
          const all = times()
          if (!chart.logical || all.length === 0) return null
          const clamp = (index: number) => Math.max(0, Math.min(all.length - 1, index))
          return { from: all[clamp(Math.ceil(chart.logical.from))], to: all[clamp(Math.floor(chart.logical.to))] }
        },
        getVisibleLogicalRange() {
          return chart.logical
        },
        setVisibleLogicalRange(range: { from: number; to: number }) {
          chart.calls.push('logical range')
          moved({ from: range.from, to: range.to })
        },
        subscribeVisibleTimeRangeChange(handler: () => void) {
          rangeHandlers.add(handler)
        },
        unsubscribeVisibleTimeRangeChange(handler: () => void) {
          rangeHandlers.delete(handler)
        },
        timeToIndex(time: number) {
          return indexOf(time)
        },
        // jsdom lays nothing out: no place on the chart is a time.
        coordinateToLogical() {
          return null
        },
        // A plot of 300 px over a scale of 20, what is in view across all of it. As the library: a whole index only, 0 for any
        // other, and none while it has no point.
        width() {
          return 300
        },
        height() {
          return 20
        },
        logicalToCoordinate(logical: number) {
          if (!chart.logical || times().length === 0) return null
          return Number.isInteger(logical) ? ((logical - chart.logical.from) / (chart.logical.to - chart.logical.from)) * 300 : 0
        },
        subscribeVisibleLogicalRangeChange(handler: () => void) {
          rangeHandlers.add(handler)
        },
        unsubscribeVisibleLogicalRangeChange(handler: () => void) {
          rangeHandlers.delete(handler)
        },
        subscribeSizeChange() {},
        unsubscribeSizeChange() {},
      }
    },
    subscribeCrosshairMove(handler: (event: CrosshairEvent) => void) {
      crosshairHandlers.add(handler)
    },
    unsubscribeCrosshairMove(handler: (event: CrosshairEvent) => void) {
      crosshairHandlers.delete(handler)
    },
    // As the library: the crosshair put somewhere, or taken away, tells of nothing.
    setCrosshairPosition(price: number, time: number) {
      there = true
      chart.crosshair = { price, time }
      chart.calls.push('crosshair')
    },
    clearCrosshairPosition() {
      there = false
      chart.crosshair = null
    },
    remove() {
      chart.removed = true
    },
    takeScreenshot(addTopLayer = false) {
      chart.calls.push(`screenshot ${addTopLayer ? 'with' : 'without'} markers`)
      return fakeCanvas('lightweight-charts')
    },
  }
}

function createSeriesMarkers(api: { fake: FakeSeries }, markers: Record<string, unknown>[] = []) {
  api.fake.markers = markers
  return {
    setMarkers(next: Record<string, unknown>[]) {
      api.fake.markers = next
    },
    markers: () => api.fake.markers,
    detach() {},
  }
}

export const fakeLightweightCharts = {
  CandlestickSeries: 'Candlestick',
  LineSeries: 'Line',
  HistogramSeries: 'Histogram',
  ColorType: { Solid: 'solid' },
  CrosshairMode: { Normal: 0 },
  LineStyle: { Solid: 0, Dashed: 2 },
  createChart,
  createSeriesMarkers,
}
