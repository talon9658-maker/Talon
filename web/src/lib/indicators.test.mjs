import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import ts from "typescript"

async function loadModule(file) {
  const source = readFileSync(new URL(file, import.meta.url), "utf8")
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 }
  })
  return import("data:text/javascript;base64," + Buffer.from(outputText).toString("base64"))
}
const { calculateIndicators } = await loadModule("./indicators.ts")
const { assessDirection } = await loadModule("./direction.ts")
const bar = (index, volume = 2) => ({
  time: Date.UTC(2026, 11, 20) + index * 900_000,
  label: String(index),
  openClose: [10, 12],
  high: 16,
  low: 8,
  volume
})

test("VWAP uses typical price and resets on a UTC day boundary", () => {
  const first = bar(0)
  const rows = calculateIndicators([
    first,
    { ...bar(1), high: 22, low: 10, openClose: [12, 16], volume: 4 },
    { ...bar(96), high: 20, low: 10, openClose: [10, 15] }
  ])
  assert.ok(Math.abs(rows[0].vwap - 12) < 1e-10)
  assert.ok(Math.abs(rows[1].vwap - (12 * 2 + 16 * 4) / 6) < 1e-10)
  assert.equal(rows[2].vwap, 15)
})

test("volume average requires twenty consecutive observed volumes", () => {
  const source = Array.from({ length: 40 }, (_, index) => bar(index))
  source[20].volume = null
  const rows = calculateIndicators(source)
  assert.equal(rows[19].volumeMean20, 2)
  assert.equal(rows[20].volumeMean20, null)
  assert.equal(rows[39].volumeMean20, null)
  assert.equal(calculateIndicators([...source, bar(40)])[40].volumeMean20, 2)
})

test("indicator warmup restarts after a candle gap", () => {
  const source = Array.from({ length: 201 }, (_, index) => bar(index))
  source.push({ time: bar(201).time, label: "gap", openClose: null }, bar(202))
  const rows = calculateIndicators(source)
  assert.equal(rows[199].ema200, 12)
  assert.equal(rows[202].ema200, null)
  assert.equal(rows[202].mean, null)
  assert.equal(rows[202].rsi14, null)
})

test("direction assessment does not reuse a stale candle across the latest gap", () => {
  const rows = calculateIndicators(
    Array.from({ length: 60 }, (_, index) => ({
      ...bar(index),
      openClose: [10 + index, 12 + index],
      high: 16 + index,
      low: 8 + index
    }))
  )
  assert.equal(assessDirection(rows).direction, "偏多")
  assert.equal(assessDirection([...rows, { ...bar(60), openClose: null }]).direction, "样本不足")
})
