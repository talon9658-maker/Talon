"use client"

import { useEffect, useState } from "react"
import { message, openSession, pages } from "@/lib/talon"
import type { Bar, Period } from "@/lib/bars"
import { useApi } from "./use-api"

export type Kind = "SPOT" | "USDT_PERP"
export interface Instrument {
  id: string
  asset_id: string
  logo_sha256?: string
  ticker: string
  symbol: string
  kind: Kind
  tick: string
  status: string
  watched: boolean
  watch_revision: number
}
export interface Quote {
  instrument_id: string
  last: string
  change_24h: string
  quote_volume: string
  quality: string
  source?: string
  observed_at: number
}
interface Feed {
  kind: Kind
  quotes: Map<string, Quote>
  connected: boolean
  fresh: boolean
  error?: string
}

const empty = new Map<string, Quote>()

function socketURL() {
  const url = new URL("/ws/v1", window.location.href)
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:"
  return url
}

export function useChartStream(id: string | null, period: Period) {
  const [snapshot, setSnapshot] = useState<{ id: string, period: Period, bar: Bar }>()
  useEffect(() => {
    if (!id) return
    const instrument = id
    let disposed = false
    let socket: WebSocket | undefined
    let retry: ReturnType<typeof setTimeout>
    let delay = 2000
    function reconnect() {
      if (disposed) return
      retry = setTimeout(connect, delay)
      delay = Math.min(30000, delay * 2)
    }
    async function connect() {
      try {
        await openSession()
        if (disposed) return
        const url = socketURL()
        url.search = new URLSearchParams({ topic: "bars", instrument_id: instrument, interval: period.toLowerCase() }).toString()
        const ws = new WebSocket(url)
        socket = ws
        ws.onmessage = event => {
          if (disposed || ws !== socket) return
          const bar: Bar = JSON.parse(event.data)
          delay = 2000
          setSnapshot({ id: instrument, period, bar })
        }
        ws.onclose = event => {
          if (disposed) return
          setSnapshot(undefined)
          if (event.code !== 1008) reconnect()
        }
      } catch {
        reconnect()
      }
    }
    // Coalesce rapid interval changes before opening a new exchange stream.
    retry = setTimeout(connect, 250)
    return () => {
      disposed = true
      clearTimeout(retry)
      socket?.close()
    }
  }, [id, period])
  return snapshot?.id === id && snapshot.period === period ? snapshot.bar : undefined
}

export function useMarketData(kind: Kind) {
  const catalog = useApi("instruments?kind=" + kind + "&limit=500", 60000, pages<Instrument>)
  const [feed, setFeed] = useState<Feed>()
  useEffect(() => {
    let disposed = false
    let retry: ReturnType<typeof setTimeout>
    let socket: WebSocket | undefined
    function reconnect(error: string) {
      if (disposed) return
      setFeed((previous) => ({ kind, quotes: previous?.kind === kind ? previous.quotes : empty, connected: false, fresh: false, error }))
      retry = setTimeout(connect, 4000)
    }
    async function connect() {
      try {
        await openSession()
        if (disposed) return
        const ws = new WebSocket(socketURL())
        socket = ws
        let epoch = ""
        let sequence = 0
        ws.onclose = () => reconnect("行情断开，正在重连")
        ws.onmessage = (event) => {
          if (disposed || ws !== socket) return
          const frame = JSON.parse(event.data)
          if (frame.op === "hello" && frame.schema === 1 && frame.epoch) {
            epoch = frame.epoch
            ws.send(JSON.stringify({ op: "subscribe", topic: "quotes", subscription: "market", kind }))
            return
          }
          if (!epoch || frame.epoch !== epoch || frame.subscription !== "market" ||
              frame.op !== (sequence ? "delta" : "snapshot") || frame.prev_seq !== sequence ||
              frame.seq !== sequence + 1 || !Array.isArray(frame.data)) {
            ws.close()
            return
          }
          sequence = frame.seq
          setFeed((previous) => {
            const quotes = new Map<string, Quote>(frame.op === "snapshot" ? [] : previous?.quotes)
            for (const quote of frame.data) quotes.set(quote.instrument_id, quote)
            for (const id of frame.removed ?? []) quotes.delete(id)
            return { kind, connected: true, fresh: frame.quote_fresh, quotes }
          })
        }
      } catch (error) {
        reconnect(message(error))
      }
    }
    void connect()
    return () => {
      disposed = true
      clearTimeout(retry)
      socket?.close()
    }
  }, [kind])
  const current = feed?.kind === kind ? feed : undefined
  const fallback = useApi(current && !current.connected ? "quotes?kind=" + kind + "&limit=500" : null, 15000, pages<Quote>)
  const snapshot = fallback.data && new Map(fallback.data.map(quote => [quote.instrument_id, quote]))
  return {
    instruments: catalog.data ?? [], quotes: snapshot ?? current?.quotes ?? empty,
    usingSnapshot: snapshot != null,
    connected: current?.connected ?? false, fresh: current?.fresh ?? false,
    error: catalog.error ?? current?.error, loading: catalog.loading, refresh: catalog.refresh,
  }
}
