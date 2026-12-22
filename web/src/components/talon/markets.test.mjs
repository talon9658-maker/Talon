import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { createRequire } from "node:module"
import { beforeEach, test } from "node:test"
import { createElement, Fragment } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import ts from "typescript"

const require = createRequire(import.meta.url)
let state
const passthrough = ({ children }) => createElement(Fragment, null, children)
const table = tag => function TableElement({ children }) {
  return createElement(tag, null, children)
}
const modules = {
  react: { useState: () => [state.view, () => {}] },
  "next/link": { default: passthrough },
  recharts: {
    Line: () => null, LineChart: () => null, YAxis: () => null,
    ResponsiveContainer: passthrough,
    Treemap: ({ data }) => { state.heat = data; return null }
  },
  "@/hooks/use-api": { useApi: path => { state.trendPath = path; return {} } },
  "./filters": {
    Options: () => null,
    useListPage: (_label, items) => {
      state.list = items
      return { rows: items.slice(0, 10), offset: 0, controls: null }
    }
  },
  "lucide-react": { Search: () => null },
  "@/components/ui/button": { Button: passthrough },
  "@/components/ui/input": { Input: () => null },
  "@/components/ui/table": {
    Table: table("table"), TableBody: table("tbody"), TableCell: table("td"),
    TableHead: table("th"), TableHeader: table("thead"), TableRow: table("tr")
  },
  "@/lib/talon": { request: () => {}, stamp: String },
  "@/hooks/use-workspace": {
    useMarket: () => state.market,
    useWorkspace: () => ({ query: state.query, setQuery: () => {} })
  },
  "./desk": { Heading: () => null, LoadState: () => null, Panel: passthrough, Status: passthrough },
  "./quote": {
    assetHref: asset => "/assets?instrument=" + asset.id,
    Change: () => null, Coin: () => null, formatPrice: String, formatVolume: String
  },
  "./market-insights": { MarketOverview: () => null }
}
const { outputText } = ts.transpileModule(readFileSync(new URL("./markets.tsx", import.meta.url), "utf8"), {
  compilerOptions: { module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX, target: ts.ScriptTarget.ES2022 }
})
const exports = {}
// Render the real page with controlled market data and lightweight UI dependencies.
new Function("require", "exports", outputText)(id => modules[id] ?? require(id), exports)

function addAsset(id, quote = {}, status = "TRADING") {
  state.market.instruments.push({ id, ticker: id, symbol: id + "USDT", status, tick: "0.01" })
  if (quote !== null) state.market.quotes.set(id, {
    instrument_id: id, last: "10", change_24h: "0.1", quote_volume: "100", quality: "OK", ...quote
  })
}

function render() {
  return renderToStaticMarkup(createElement(exports.Markets))
}

beforeEach(() => {
  state = { view: "列表", query: "", market: {
    instruments: [], quotes: new Map(), fresh: true, usingSnapshot: false,
    watched: [], loading: false, refresh: () => {}
  } }
})

test("market list and trend requests include only available trading quotes", () => {
  addAsset("BTC")
  addAsset("MISSING", null)
  addAsset("STALE", { quality: "STALE" })
  addAsset("HALTED", {}, "BREAK")
  const html = render()
  assert.deepEqual(state.list.map(asset => asset.id), ["BTC"])
  assert.equal(state.trendPath, "bars/trends?ids=BTC")
  assert.match(html, /BTCUSDT/)
  assert.doesNotMatch(html, /MISSINGUSDT|STALEUSDT|HALTEDUSDT/)
})

test("a quote with missing or invalid price, change or volume stays out of every view", () => {
  addAsset("VALID", { change_24h: "0", quote_volume: "0" })
  for (const [index, last] of ["", " ", "0", "-1", "NaN", "Infinity"].entries()) addAsset("PRICE" + index, { last })
  for (const [index, change_24h] of ["", " ", "NaN", "Infinity"].entries()) addAsset("CHANGE" + index, { change_24h })
  for (const [index, quote_volume] of ["", " ", "-1", "NaN", "Infinity"].entries()) addAsset("VOLUME" + index, { quote_volume })
  for (const view of ["列表", "涨幅榜", "跌幅榜", "热力图"]) {
    state.view = view
    render()
    assert.deepEqual(state.list.map(asset => asset.id), ["列表", "热力图"].includes(view) ? ["VALID"] : [])
  }
})

test("unavailable feed has an empty state and accepts valid fallback snapshots", () => {
  addAsset("BTC")
  state.market.fresh = false
  assert.match(render(), /等待有效行情/)
  assert.deepEqual(state.list, [])
  assert.equal(state.trendPath, null)
  state.market.usingSnapshot = true
  assert.match(render(), /BTCUSDT/)
  assert.deepEqual(state.list.map(asset => asset.id), ["BTC"])
})

test("expired quotes disappear and return after a valid update", () => {
  addAsset("BTC")
  render()
  assert.equal(state.list.length, 1)
  state.market.quotes.get("BTC").quality = "STALE"
  assert.match(render(), /等待有效行情/)
  assert.deepEqual(state.list, [])
  state.market.quotes.get("BTC").quality = "OK"
  render()
  assert.equal(state.list.length, 1)
})

test("search, gainers, losers and heatmap retain their filters and ordering", () => {
  addAsset("BTC", { change_24h: "0.1", quote_volume: "100" })
  addAsset("ETH", { change_24h: "0.2", quote_volume: "200" })
  addAsset("SOL", { change_24h: "-0.1", quote_volume: "50" })
  state.query = " btc "
  render()
  assert.deepEqual(state.list.map(asset => asset.id), ["BTC"])
  state.query = ""
  state.view = "涨幅榜"
  render()
  assert.deepEqual(state.list.map(asset => asset.id), ["ETH", "BTC"])
  state.view = "跌幅榜"
  render()
  assert.deepEqual(state.list.map(asset => asset.id), ["SOL"])
  state.view = "热力图"
  render()
  assert.deepEqual(state.heat.map(item => item.asset.id), ["ETH", "BTC", "SOL"])
})
