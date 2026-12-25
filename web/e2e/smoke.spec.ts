import { expect, test } from "@playwright/test"

test.describe("TALON smoke", () => {
  test("health endpoint reports ready", async ({ request }) => {
    const response = await request.get("/api/v1/health")
    expect(response.ok()).toBe(true)
    const health = await response.json()
    expect(health).toMatchObject({ ready: true, live: true })
  })

  test("home renders the watch dashboard without page errors", async ({ page }) => {
    const pageErrors: string[] = []
    page.on("pageerror", (error) => pageErrors.push(error.message))

    await page.goto("/")
    await expect(page.getByRole("heading", { name: "行情分析看板" })).toBeVisible()
    await expect(page.getByRole("link", { name: "市场监控", exact: true }).first()).toBeVisible()
    expect(pageErrors).toEqual([])
  })

  test("sidebar navigates to key pages", async ({ page }) => {
    await page.goto("/")

    const destinations = [
      { link: "市场监控", heading: "市场监控", path: "/markets" },
      { link: "新闻中心", heading: "新闻中心", path: "/news" },
      { link: "预警中心", heading: "预警中心", path: "/strategies" },
      { link: "系统管理", heading: "系统状态", path: "/system" },
    ]

    for (const destination of destinations) {
      await page.getByRole("link", { name: destination.link, exact: true }).first().click()
      await expect(page).toHaveURL(new RegExp(`${destination.path}$`))
      await expect(page.getByRole("heading", { name: destination.heading })).toBeVisible()
    }
  })

  test("deep links serve the static export", async ({ page }) => {
    await page.goto("/system")
    await expect(page.getByRole("heading", { name: "系统状态" })).toBeVisible()
  })
})
