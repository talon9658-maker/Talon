import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { createRequire } from "node:module"
import { beforeEach, test } from "node:test"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import ts from "typescript"

const require = createRequire(import.meta.url)
let chart
let tooltip
const modules = {
  recharts: {
    useChartWidth: () => chart.width,
    useActiveTooltipCoordinate: () => ({ x: chart.x, y: 100 }),
    usePlotArea: () => ({ x: 9, y: 5, width: chart.width - 81, height: 202 }),
    useIsTooltipActive: () => chart.active
  },
  "@/components/ui/chart": { ChartTooltip: props => { tooltip = props; return null } }
}
const { outputText } = ts.transpileModule(readFileSync(new URL("./candle-tooltip.tsx", import.meta.url), "utf8"), {
  compilerOptions: { module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX, target: ts.ScriptTarget.ES2022 }
})
const exports = {}
new Function("require", "exports", outputText)(id => modules[id] ?? require(id), exports)
const { CandleTooltip, candleTooltipLayout } = exports

beforeEach(() => {
  chart = { width: 334, x: 160, active: true }
  tooltip = undefined
})

test("left and right selections place the popup on the other side", () => {
  const left = candleTooltipLayout(800, 719, 120, 50)
  const right = candleTooltipLayout(800, 719, 120, 700)
  assert.equal(left.placement, "right")
  assert.equal(right.placement, "left")
  assert(left.left >= 50 + 24)
  assert(right.left + right.width <= 700 - 24)
})

test("a narrow center selection moves data below the chart", () => {
  const layout = candleTooltipLayout(280, 199, 120, 110)
  assert.equal(layout.placement, "below")
  assert(layout.left >= 8)
  assert(layout.left + layout.width <= 272)
})

test("popup clears the selected candle and two adjacent candles across widths and ranges", () => {
  for (const width of [200, 264, 320, 334, 430, 600, 800, 1440]) {
    const plotWidth = width - 81
    for (const count of [1, 18, 30, 60, 120, 240]) {
      for (let index = 0; index < count; index++) {
        const x = 9 + (index + 0.5) * plotWidth / count
        const layout = candleTooltipLayout(width, plotWidth, count, x)
        const gap = Math.max(24, plotWidth / count * 2.5)
        assert(layout.left >= 8)
        assert(layout.left + layout.width <= width - 8)
        assert(layout.placement === "below" || layout.left + layout.width <= x - gap || layout.left >= x + gap)
      }
    }
  }
})

test("inline mode uses the portal's normal flow without moving the chart", () => {
  const portal = {}
  renderToStaticMarkup(createElement(CandleTooltip, { portal, count: 120, content: () => null }))
  assert.equal(tooltip.portal, portal)
  assert.equal(tooltip.wrapperStyle.position, "relative")
  assert.equal(tooltip.wrapperStyle.marginTop, 8)
  assert.equal(tooltip.isAnimationActive, false)
  assert.equal(tooltip.active, true)
  assert.equal(tooltip.wrapperStyle.pointerEvents, "auto")
})

test("wide layout floats inside the chart and inactive tooltips occupy no space", () => {
  chart.width = 800
  chart.x = 80
  renderToStaticMarkup(createElement(CandleTooltip, { portal: {}, count: 120, content: () => null }))
  assert.equal(tooltip.wrapperStyle.position, "absolute")
  assert.equal(tooltip.wrapperStyle.top, 8)
  assert.equal(tooltip.wrapperStyle.left, 568)
  assert.equal(tooltip.wrapperStyle.pointerEvents, "none")
  chart.active = false
  renderToStaticMarkup(createElement(CandleTooltip, { portal: {}, count: 120, content: () => null }))
  assert.equal(tooltip.wrapperStyle.display, "none")
})

test("tooltip waits for its portal before rendering", () => {
  renderToStaticMarkup(createElement(CandleTooltip, { portal: null, count: 120, content: () => null }))
  assert.equal(tooltip, undefined)
})
