import { expect, test } from "@playwright/test"

test("configure indicators and share the selection with asset analysis", async ({ page }) => {
  await page.addInitScript(() => {
    if (localStorage.getItem("talon.candleIndicators") === null) {
      localStorage.setItem("talon.candleIndicators", JSON.stringify(["ema50", "atr14", "legacy-indicator"]))
    }
  })
  await page.route("**/api/v1/instruments?*", route => route.fulfill({ json: { data: [{
    id: "2", asset_id: "2", kind: "SPOT", ticker: "ETH", symbol: "ETHUSDT",
    status: "TRADING", watched: false, tick: "0.01", watch_revision: 0,
  }] } }))
  let barRequests = 0
  await page.route("**/api/v1/bars?*", route => {
    barRequests++
    const query = new URL(route.request().url()).searchParams
    const from = Number(query.get("from"))
    const to = Number(query.get("to"))
    const steps: Record<string, number> = { "1m": 1, "15m": 15, "1h": 60, "4h": 240 }
    const step = steps[query.get("interval") ?? ""] * 60_000
    return route.fulfill({ json: {
      as_of: Date.now(), gaps: [],
      data: Array.from({ length: (to - from) / step }, (_, index) => {
        const close = String(100 + index)
        return { open_at: from + index * step, open: close, close, high: close, low: close, base_volume: "25", closed: true }
      }),
    } })
  })

  await page.goto("/strategy-center")
  await expect(page.getByRole("heading", { name: "指标配置" })).toBeVisible()
  await expect(page.getByRole("checkbox", { name: "EMA50" })).toBeChecked()
  await expect(page.getByRole("checkbox", { name: "ATR14" })).toBeChecked()
  await page.getByRole("checkbox", { name: "RSI14" }).check()
  await page.getByRole("checkbox", { name: "MACD" }).check()
  await expect(page.getByRole("checkbox", { name: "MA20", exact: true })).toBeDisabled()
  await page.reload()
  await expect(page.getByRole("status")).toHaveText("已选 4 / 4 项")
  expect(barRequests).toBe(0)

  await page.getByRole("link", { name: "打开币种分析" }).click()
  await expect(page.getByRole("heading", { name: "币种分析" })).toBeVisible()
  await expect(page.getByText("RSI14 · 100.00", { exact: true })).toBeVisible()
  await page.getByText("指标 · 4 / 4", { exact: true }).click()
  await expect(page.getByRole("checkbox", { name: "RSI14" })).toBeChecked()
  await page.getByRole("checkbox", { name: "RSI14" }).uncheck()
  await expect(page.getByText("RSI14 · 100.00", { exact: true })).toHaveCount(0)
  await page.getByRole("navigation", { name: "主菜单" }).getByRole("link", { name: "指标配置", exact: true }).click()
  await expect(page.getByRole("checkbox", { name: "RSI14" })).not.toBeChecked()
  await page.getByRole("button", { name: "恢复默认" }).click()
  await expect(page.getByRole("checkbox", { name: "MA20", exact: true })).toBeChecked()
  await expect(page.getByRole("checkbox", { name: "EMA50" })).not.toBeChecked()
})

test("open a rule preview and follow the alert to its review", async ({ page }) => {
  const signal = {
    id: "7", name: "成交放量", instrument_id: "2", symbol: "ETHUSDT", market: "SPOT", version: 1,
    mode: "strict", cutoff_at: Date.now(), evidence: { truth: "TRUE" }, delivery: "recorded",
  }
  await page.route("**/api/v1/instruments?*", route => route.fulfill({ json: { data: [{
    id: "2", asset_id: "2", kind: "SPOT", ticker: "ETH", symbol: "ETHUSDT",
    status: "TRADING", watched: false, tick: "0.01", watch_revision: 0,
  }] } }))
  let acknowledged = false
  await page.route("**/api/v1/alerts?*", route => route.fulfill({ json: { data: [{
    id: "9", revision: 1, signal_id: signal.id, name: signal.name, symbol: signal.symbol,
    version: signal.version, severity: "P1", condition_state: "active", created_at: signal.cutoff_at,
    acknowledged_at: acknowledged ? Date.now() : null,
  }] } }))
  await page.route("**/api/v1/alerts/9/actions", route => {
    expect(route.request().postDataJSON().action).toBe("ack")
    acknowledged = true
    return route.fulfill({ json: {} })
  })
  await page.route("**/api/v1/strategy-signals/7", route => route.fulfill({ json: { data: signal } }))
  await page.route("**/api/v1/strategy-review?*", route => route.fulfill({ json: { data: [{
    rule_id: "3", version: 1, name: signal.name, mode: "strict", horizon_ms: 3600000, sample_group: "opportunity",
    total: 1, pending: 0, missing: 0, covered: 1, average_return: 0.02, average_excess: 0.01,
  }] } }))

  await page.goto("/strategies?instrument=2")
  const draft = page.getByRole("dialog", { name: "新建预警" })
  await expect(draft).toContainText("仅预览 ETHUSDT")
  await page.keyboard.press("Escape")
  await expect(page.getByRole("heading", { name: "从模板创建预警规则" })).toBeVisible()
  await expect(page.getByRole("button", { name: "确认", exact: true })).toHaveCount(0)

  await page.getByRole("link", { name: "查看告警" }).click()
  await expect(page.getByRole("heading", { name: "告警中心" })).toBeVisible()
  await page.getByRole("button", { name: "确认", exact: true }).click()
  await expect(page.getByText(/· 已确认$/)).toBeVisible()
  await page.getByRole("link", { name: "ETHUSDT · 成交放量 v1" }).click()
  await expect(page.getByRole("heading", { name: "研究中心" })).toBeVisible()
  await expect(page.getByRole("heading", { name: "预警复盘" })).toBeVisible()
  await expect(page.getByRole("cell", { name: "成交放量 v1 · 正式" })).toBeVisible()
  await expect(page.getByRole("heading", { name: "信号详情" })).toBeVisible()
})
