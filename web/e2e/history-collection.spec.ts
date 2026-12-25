import { expect, test } from "@playwright/test"

test("market switches are independent and confirmed replay appears in history", async ({ page }) => {
  const from = Date.UTC(2026, 10, 25)
  const to = Date.UTC(2026, 11, 25)
  const job = {
    id: "11", instrument_id: "1", symbol: "BTCUSDT", state: "running", phase: "replaying",
    from, to, next_at: from + 86400000, updated_at: to, missing_hours: 0, flow_hours: 24, profile_hours: 24,
  }
  let submitted = false
  let perpetualEnabled = true
  await page.route("**/api/v1/instruments?*", route => route.fulfill({json: {data: [
    {id: "1", asset_id: "1", kind: "SPOT", status: "TRADING", ticker: "BTC", symbol: "BTCUSDT", tick: "0.01", watched: false, watch_revision: 0},
  ]}}))
  await page.route("**/api/v1/sources", route => route.fulfill({json: {
    as_of: to, ingestion_enabled: true, feeds: [], markets: {
      SPOT: {enabled: true, stream: "online", catalog: "ready"},
      USDT_PERP: {enabled: perpetualEnabled, stream: perpetualEnabled ? "timeout" : "paused", catalog: perpetualEnabled ? "timeout" : "paused"},
    },
  }}))
  await page.route("**/api/v1/sources/markets/USDT_PERP", route => {
    expect(route.request().method()).toBe("PUT")
    perpetualEnabled = route.request().postDataJSON().enabled
    return route.fulfill({json: {enabled: perpetualEnabled}})
  })
  await page.route("**/api/v1/jobs", route => route.fulfill({json: {bars: [], trades: submitted ? [job] : [], spot_enabled: true}}))
  await page.route("**/api/v1/jobs/trade-replay/preview?*", route => route.fulfill({json: {
    enabled: true, from, to, flow_hours: 24, profile_hours: 24, minimum_hours: 648, job: submitted ? job : null,
  }}))
  await page.route("**/api/v1/jobs/trade-replay", route => {
    expect(route.request().method()).toBe("POST")
    expect(route.request().postDataJSON()).toEqual({instrument_id: "1", to})
    submitted = true
    return route.fulfill({status: 202, json: {job_id: job.id, data: job}})
  })

  await page.goto("/data")
  const spot = page.getByRole("switch", {name: "现货采集"})
  const perpetual = page.getByRole("switch", {name: "永续合约采集"})
  await expect(spot).toBeChecked()
  await expect(perpetual).toBeChecked()
  await perpetual.click()
  await expect(perpetual).not.toBeChecked()
  await expect(page.getByText("手动暂停采集")).toBeVisible()
  await expect(spot).toBeChecked()
  await perpetual.click()
  await expect(perpetual).toBeChecked()
  await expect(page.getByText("目录 请求超时 · 行情 请求超时")).toBeVisible()

  await page.goto("/assets?instrument=1")
  await page.getByRole("button", {name: "采集", exact: true}).click()
  const dialog = page.getByRole("dialog", {name: "确认采集历史成交"})
  await expect(dialog).toContainText("大单 624 小时")
  expect(submitted).toBe(false)
  await dialog.getByRole("button", {name: "确认采集", exact: true}).click()
  await page.getByRole("link", {name: "查看采集进度"}).click()
  await expect(page.getByRole("heading", {name: "后台历史任务"})).toBeVisible()
  await expect(page.getByRole("progressbar", {name: "BTCUSDT成交回放进度"})).toBeVisible()
  await expect(page.getByText("已处理 1 / 30 天")).toBeVisible()
})
