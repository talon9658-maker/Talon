import { expect, test } from "@playwright/test"

test("import spot depth history from the selected asset", async ({ page }) => {
  await page.route("**/api/v1/instruments?*", route => route.fulfill({ json: { data: [
    { id: "1", asset_id: "1", kind: "SPOT", status: "TRADING", ticker: "BTC", symbol: "BTCUSDT", tick: "0.01", watched: false, watch_revision: 0 },
    { id: "534", asset_id: "534", kind: "SPOT", status: "TRADING", ticker: "HOME", symbol: "HOMEUSDT", tick: "0.0001", watched: false, watch_revision: 0 },
  ] } }))
  const csv = ["venue,market,symbol,observed_at_ms,covered,bid_1pct_usdt", "binance,SPOT,HOMEUSDT,1798117200000,true,1200"].join("\n")
  let uploaded = false
  await page.route("**/api/v1/depth/history/import?*", route => {
    const request = route.request()
    const query = new URL(request.url()).searchParams
    expect(request.method()).toBe("POST")
    expect(query.get("instrument_id")).toBe("534")
    expect(query.get("source")).toBe("盘口归档")
    expect(request.headers()["content-type"]).toContain("text/csv")
    expect(request.postData()).toBe(csv)
    uploaded = true
    return route.fulfill({ json: { valid_hours: 3, added_hours: 2, covered_hours: 92, minimum_hours: 648 } })
  })

  await page.goto("/data?symbol=HOMEUSDT#depth-history")
  await expect(page.getByRole("heading", { name: "现货盘口补采" })).toBeVisible()
  await expect(page.getByRole("combobox", { name: "盘口交易对" })).toHaveValue("534")
  await page.getByLabel("数据来源名称").fill("盘口归档")
  await page.getByLabel("历史深度 CSV").setInputFiles({ name: "home-depth.csv", mimeType: "text/csv", buffer: Buffer.from(csv) })
  expect(uploaded).toBe(false)
  await page.getByRole("button", { name: "导入并补算" }).click()
  await expect(page.getByText("文件可用 3 小时，新增 2 小时。近 30 天覆盖 92 / 648 小时。")).toBeVisible()
})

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
