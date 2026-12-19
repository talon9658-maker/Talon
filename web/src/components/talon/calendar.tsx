"use client"

import { useEffect, useState } from "react"
import { Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useAction, useApi } from "@/hooks/use-api"
import { Input } from "@/components/ui/input"
import { write } from "@/lib/talon"
import { Category } from "./news-tools"
import { useMarket } from "@/hooks/use-workspace"
import { stamp, type Page } from "@/lib/talon"
import { Options, useListPage } from "./filters"
import { Heading, LoadState, Panel, split, Status } from "./desk"

const reminders = [
  ["macro", "高关注宏观事件"], ["watch", "关注资产相关事件"], ["low", "时间待定事件"],
] as const
const storageKey = "talon-demo-reminders"
const defaults = { macro: true, watch: true, low: false }

function useReminders() {
  const [preferences, setPreferences] = useState(defaults)
  const [message, setMessage] = useState("")
  useEffect(() => {
    function restore() {
      try {
        const saved = new Map<string, unknown>(JSON.parse(localStorage.getItem(storageKey) ?? "[]"))
        const next = { ...defaults }
        for (const [key] of reminders) {
          const value = saved.get(key)
          if (typeof value === "boolean") next[key] = value
        }
        setPreferences(next)
      } catch {
        setMessage("无法读取本地偏好，已使用默认值")
      }
    }
    restore()
  }, [])

  function save() {
    try {
      localStorage.setItem(storageKey, JSON.stringify(Object.entries(preferences)))
      setMessage("偏好已保存到当前浏览器")
    } catch {
      setMessage("保存失败，请检查浏览器存储设置")
    }
  }

  function update(key: keyof typeof defaults, checked: boolean) {
    setPreferences({ ...preferences, [key]: checked })
    setMessage("")
  }
  return { preferences, message, save, update }
}

interface Entry {
  key: string
  title: string
  category: string
  source: string
  asset_id: string
  importance: number
  scheduled_at: number
  local_date: string
  time_zone: string
  cancelled: boolean
  revision: number
  prior: string
  forecast: string
  actual: string
  url: string
}

function EntryEditor({ path, close }: Readonly<{path: string, close: () => void}>) {
  const detail = useApi<{data: Entry}>(path || null)
  const action = useAction()
  const row = detail.data?.data
  const [newKey] = useState(() => crypto.randomUUID())
  if (path && !row) return <LoadState source={detail} />
  const zone = row?.time_zone ?? Intl.DateTimeFormat().resolvedOptions().timeZone
  const time = row?.scheduled_at ? new Date(row.scheduled_at).toLocaleTimeString("en-GB", { timeZone: zone, hour: "2-digit", minute: "2-digit" }) : ""
  const locked = row?.source === "fomc"
  return <form onSubmit={event => {
    event.preventDefault()
    const fields = Object.fromEntries(new FormData(event.currentTarget))
    const body = { ...fields, revision: row?.revision ?? 0, importance: Number(fields.importance), cancelled: fields.cancelled === "on",
      time_zone: zone, asset_id: row?.asset_id ?? "", url: row?.url ?? "", prior: row?.prior ?? "", forecast: row?.forecast ?? "", actual: row?.actual ?? "" }
    void action.run(async () => {
      await write("calendar/" + (row?.key ?? newKey), body, "PUT")
      close()
    })
  }}>
    <fieldset disabled={locked || action.busy} className="grid gap-3 text-sm sm:grid-cols-2">
      <Input aria-label="事件标题" placeholder="事件标题" required name="title" defaultValue={row?.title} />
      <Category value={row?.category} />
      <label>日期 · {zone}<Input required type="date" name="local_date" defaultValue={row?.local_date} /></label>
      <label>时间（可选）<Input type="time" name="local_time" defaultValue={time} /></label>
      <label>重要度<Input type="number" min={1} max={3} required name="importance" defaultValue={row?.importance ?? 2} /></label>
      {row && <label><input type="checkbox" name="cancelled" defaultChecked={row.cancelled} /> 取消事件</label>}
      {!locked && <Button type="submit"><Save />保存事件</Button>}
    </fieldset>
    <p role="status">{action.notice}</p>
  </form>
}

export function Calendar() {
  const [path, edit] = useState<string | null>(null)
  const { watched } = useMarket()
  const [range, setRange] = useState("全部")
  const calendar = useApi<Page<Entry>>("calendar", 60000)
  const history = useApi<Page<{ id: string, title: string, due_at: number, superseded: boolean }>>("calendar-reminders", 60000)
  const now = calendar.data?.as_of ?? 0
  const { preferences, message, save, update } = useReminders()
  const events = (calendar.data?.data ?? []).filter((event) => {
    if (range === "未来 48 小时") return !event.cancelled && event.scheduled_at >= now && event.scheduled_at < now + 48 * 3600000
    if (range === "全部") return true
    return (preferences.macro && event.category === "macro" && event.importance >= 3) ||
      (preferences.watch && watched.some((asset) => asset.asset_id === event.asset_id)) ||
      (preferences.low && !event.scheduled_at)
  })
  const page = useListPage("事件安排", events, range === "偏好" ? JSON.stringify(preferences) : range)
  const remindersPage = useListPage("站内提醒记录", history.data?.data)
  return (
    <>
      <Heading title="事件日历" note={"宏观与市场事件 · " + stamp(now)} action={<Button onClick={() => edit("")}>新建事件</Button>} />
      {path != null && <Panel title={path ? "事件详情" : "新建事件"} action={<Button variant="ghost" onClick={() => edit(null)}>关闭</Button>}>
        <EntryEditor key={path} path={path} close={() => { edit(null); calendar.refresh(); history.refresh() }} />
      </Panel>}
      <div className={split}>
        <Panel title="事件安排" action={<Options label="事件范围" options={["全部", "未来 48 小时", "偏好"]} value={range} onChange={setRange} />}>
          <LoadState source={calendar} empty={!events.length && "当前范围暂无事件"} />
          <div className="divide-y">
            {page.rows.map((event) => (
              <article key={event.source + event.key} className="flex flex-wrap items-center gap-3 py-4">
                <div className="flex-1">
                  <button className="text-left font-medium hover:underline" onClick={() => edit("calendar/" + event.source + "/" + event.key)}>{event.title}</button>
                  <p className="mt-1 text-xs leading-5 text-muted-foreground">{event.source} · {event.scheduled_at ? stamp(event.scheduled_at) : event.local_date + " · " + event.time_zone}</p>
                </div>
                <Status tone={event.cancelled ? "negative" : event.scheduled_at ? "positive" : "warning"}>
                  {event.cancelled ? "已取消" : !event.scheduled_at ? "时间待定" : event.scheduled_at > now ? "已排程" : "已到期"}
                </Status>
              </article>
            ))}
          </div>
          {page.controls}
        </Panel>
        <Panel title="提醒偏好" note="当前浏览器的日历筛选">

          {reminders.map(([key, label]) => (
            <label key={key} className="flex items-center gap-3 py-1.5">
              <Checkbox checked={preferences[key]} onCheckedChange={(checked) => update(key, checked)} />{label}
            </label>
          ))}
          <Button variant="outline" onClick={() => { save(); setRange("偏好") }}><Save />保存偏好</Button>
          <p className="text-xs text-muted-foreground" role="status">{message}</p>
          <h3 className="border-t pt-4 font-medium">站内提醒记录</h3>
          <LoadState source={history} empty={!history.data?.data.length && "暂无提醒"} />
          {remindersPage.rows.map((item) => <p key={item.id}>{item.title} · {item.superseded ? "已变更" : stamp(item.due_at)}</p>)}
          {remindersPage.controls}
        </Panel>
      </div>
    </>
  )
}
