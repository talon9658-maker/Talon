export interface Page<T> {
  data: T[]
  next_cursor?: string | null
  as_of?: number
}

export class ApiError extends Error {
  constructor(message: string, readonly status: number, readonly code: string) {
    super(message)
  }
}

export function message(error: unknown) {
  return error instanceof ApiError ? error.message : "本地服务连接失败，请检查工作台服务"
}

export const displayZone = "Asia/Shanghai"
const dateTime = new Intl.DateTimeFormat("sv-SE", {
  timeZone: displayZone, year: "numeric", month: "2-digit", day: "2-digit",
  hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23",
})

export function stamp(value?: number | null) {
  return value ? dateTime.format(value) : "—"
}

export async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const response = await fetch("/api/v1/" + path, { cache: "no-store", ...options })
  if (!response.headers.get("content-type")?.includes("application/json")) {
    throw new ApiError("请从 Go 工作台地址打开页面，默认端口 18760", response.status, "origin")
  }
  const body = await response.json()
  if (!response.ok) throw new ApiError(body.message ?? "请求失败", response.status, body.code)
  return body
}

let session: Promise<{ csrf_token: string }> | undefined
export function openSession() {
  session ??= request<{ csrf_token: string }>("session", { headers: { "X-Talon-Session": "1" } })
    .finally(() => { session = undefined })
  return session
}

export async function write<T = unknown>(path: string, body: unknown, method: "PUT" | "POST" = "POST", key?: string) {
  const { csrf_token } = await openSession()
  return request<T>(path, {
    method, body: JSON.stringify(body),
    headers: {
      "Content-Type": "application/json", "X-Talon-CSRF": csrf_token,
      ...(key ? { "Idempotency-Key": key } : {}),
    },
  })
}

export async function pages<T>(path: string, signal: AbortSignal) {
  const rows: T[] = []
  let cursor = ""
  do {
    const page = await request<Page<T>>(path + (cursor ? "&cursor=" + encodeURIComponent(cursor) : ""), { signal })
    rows.push(...(page.data ?? []))
    cursor = page.next_cursor ?? ""
  } while (cursor)
  return rows
}
