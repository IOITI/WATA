import type { CandleLive } from 'ioiti-ui/candles'
import { useEffect, useMemo, useRef, useState } from 'react'

import { rowCandle } from '@/features/prices/chartData'
import type { QuotedCandle, Side } from '@/features/prices/chartData'
import { startTail, quoteAge, tailRows, withBar, withQuote } from '@/features/prices/liveTail'
import type { LiveTail } from '@/features/prices/liveTail'
import { assetLiveUrl } from '@/lib/api'
import type { LiveBarMessage, LiveQuoteMessage, LiveSnapshot, LiveStateMessage, PriceBarRow, PriceBars } from '@/lib/types'

/** How often what the page says of the stream (its delay, the market) is drawn again: a quote moves the chart, not the page. */
const STATUS_EVERY_MS = 250
/** Closed ten seconds kept to fold again into bars read later: an hour of them. */
const RECENT_BARS = 360

export interface LiveStatus {
  /** The stream to this page is open. */
  connected: boolean
  /** The admin receives the feed's prices. */
  live: boolean
  /** Why it is not live. */
  detail: string | null
  /** When the last quote arrived here, by this browser's clock. */
  at: number | null
  /** How long ago Capital.com quoted the last quote received, as the server's clock counts. */
  delayMs: number | null
  market: 'open' | 'closed' | null
}

const IDLE: LiveStatus = { connected: false, live: false, detail: null, at: null, delayMs: null, market: null }

interface UseLiveTailOptions {
  /** The asset whose prices are followed (its ref); null follows nothing. */
  assetRef: string | null
  /** The bars read: what the stream adds to. */
  prices: PriceBars | undefined
  side: Side
  /** Ten seconds closed: range bars are asked for again then. */
  onBar?: () => void
  /** Bars may have been missed (the stream came back, or fell behind): read them again. */
  onResync?: () => void
}

function parse<T>(message: MessageEvent<string>): T | null {
  try {
    return JSON.parse(message.data) as T
  } catch {
    return null
  }
}

/**
 * What the chart is given to move: the tail of the bars read, as the stream
 * goes on from it. Made with those bars: given beside them, it is never the
 * tail of the bars before, whose ten seconds would be drawn among minutes.
 */
function tailOf(prices: PriceBars | undefined, side: Side) {
  const listeners = new Set<(bars: QuotedCandle[]) => void>()
  let tail = prices ? startTail(prices.bars, prices.through, prices.interval) : null
  const drawn = () => (tail ? tailRows(tail).map((row) => rowCandle(row, side)).filter((candle) => candle !== null) : [])
  let shown = drawn()
  const chart: CandleLive<QuotedCandle> = {
    current: () => shown,
    subscribe: (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
  }
  return {
    chart,
    /** What the stream brought, drawn at once: nothing where the tail has it already, or no bars are read to go on from. */
    move(change: (tail: LiveTail) => LiveTail) {
      const next = tail && change(tail)
      if (next === tail) return
      tail = next
      shown = drawn()
      for (const listener of listeners) listener(shown)
    },
  }
}

/**
 * Follow an asset's live prices: the chart gets a channel that moves its last
 * candles at each quote (its figures with them), the page a status a few times a second. While
 * `assetRef` is null (a period that does not reach today, another provider),
 * nothing is opened.
 */
export function useLiveTail({ assetRef, prices, side, onBar, onResync }: UseLiveTailOptions) {
  // Another period, length or side, or the same bars read again: another tail to go on from. None while the page still
  // shows the bars of the asset before: the quotes received are not theirs.
  const own = prices?.instrument.ref === assetRef ? prices : undefined
  const tail = useMemo(() => tailOf(own, side), [own, side])
  const followed = useRef(tail)
  const recent = useRef<PriceBarRow[]>([])
  const callbacks = useRef({ onBar, onResync })
  const [status, setStatus] = useState<LiveStatus>(IDLE)
  const pending = useRef<Partial<LiveStatus>>({})
  const statusTimer = useRef<ReturnType<typeof setTimeout> | null>(null)

  useEffect(() => {
    callbacks.current = { onBar, onResync }
  }, [onBar, onResync])

  function report(changes: Partial<LiveStatus>) {
    pending.current = { ...pending.current, ...changes }
    if (statusTimer.current !== null) return
    statusTimer.current = setTimeout(() => {
      statusTimer.current = null
      const next = pending.current
      pending.current = {}
      setStatus((before) => ({ ...before, ...next }))
    }, STATUS_EVERY_MS)
  }

  useEffect(() => {
    followed.current = tail
    // What closed since the bars were read and is not in them yet: one at a time, the chart keeps each it is given.
    for (const bar of recent.current) tail.move((now) => withBar(now, bar))
  }, [tail])

  useEffect(() => {
    if (!assetRef || typeof EventSource === 'undefined') {
      setStatus(IDLE)
      return
    }
    const source = new EventSource(assetLiveUrl(assetRef))
    let offsetMs = 0
    let opened = false

    source.addEventListener('snapshot', (message) => {
      const snapshot = parse<LiveSnapshot>(message as MessageEvent<string>)
      if (!snapshot) return
      offsetMs = snapshot.server_ms - Date.now()
      // Coming back after a break: bars closed meanwhile are read again.
      if (opened) callbacks.current.onResync?.()
      opened = true
      report({ connected: true, live: snapshot.live, detail: snapshot.detail, market: snapshot.state?.market ?? null })
      const { quote } = snapshot
      if (quote) {
        followed.current.move((now) => withQuote(now, quote.bar))
        report({ at: Date.now(), delayMs: quoteAge(quote, offsetMs, Date.now()) })
      }
    })
    source.addEventListener('quote', (message) => {
      const quote = parse<LiveQuoteMessage>(message as MessageEvent<string>)
      if (!quote) return
      followed.current.move((now) => withQuote(now, quote.bar))
      report({ at: Date.now(), delayMs: quoteAge(quote, offsetMs, Date.now()), market: 'open' })
    })
    source.addEventListener('bar', (message) => {
      const closed = parse<LiveBarMessage>(message as MessageEvent<string>)
      if (!closed) return
      recent.current = [...recent.current, closed.bar].slice(-RECENT_BARS)
      followed.current.move((now) => withBar(now, closed.bar))
      callbacks.current.onBar?.()
    })
    source.addEventListener('state', (message) => {
      const state = parse<LiveStateMessage>(message as MessageEvent<string>)
      if (state?.market) report({ market: state.market })
    })
    source.addEventListener('live', (message) => {
      const live = parse<{ live: boolean; detail: string | null }>(message as MessageEvent<string>)
      if (live) report({ live: live.live, detail: live.detail })
    })
    source.addEventListener('resync', () => callbacks.current.onResync?.())
    // The browser comes back by itself; meanwhile the page says so.
    source.addEventListener('error', () => report({ connected: false }))

    return () => {
      source.close()
      recent.current = []
      if (statusTimer.current !== null) clearTimeout(statusTimer.current)
      statusTimer.current = null
      pending.current = {}
      setStatus(IDLE)
    }
    // `report` reads refs only.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [assetRef])

  return { chart: tail.chart, status }
}
