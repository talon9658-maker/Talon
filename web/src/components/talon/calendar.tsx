"use client"

import { useEffect, useState } from "react"
import { Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useApi } from "@/hooks/use-api"
import { useMarket } from "@/hooks/use-workspace"
import { stamp, type Page } from "@/lib/talon"
import { Options } from "./filters"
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
}

export function Calendar() {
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
  return (
    <>
      <Heading title="事件日历" note="宏观与市场事件" tag={stamp(now)} />
      <div className={split}>
        <Panel title="事件安排" action={<Options label="事件范围" options={["全部", "未来 48 小时", "偏好"]} value={range} onChange={setRange} />}>
          <LoadState source={calendar} empty={!events.length && "当前范围暂无事件"} />
          <div className="divide-y">
            {events.map((event) => (
              <article key={event.source + event.key} className="flex flex-wrap items-center gap-3 py-4">
                <div className="flex-1">
                  <h3 className="font-medium">{event.title}</h3>
                  <p className="mt-1 text-xs leading-5 text-muted-foreground">{event.source} · {event.scheduled_at ? stamp(event.scheduled_at) : event.local_date + " · " + event.time_zone}</p>
                </div>
                <Status tone={event.cancelled ? "negative" : event.scheduled_at ? "positive" : "warning"}>
                  {event.cancelled ? "已取消" : !event.scheduled_at ? "时间待定" : event.scheduled_at > now ? "已排程" : "已到期"}
                </Status>
              </article>
            ))}
          </div>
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
          {history.data?.data.map((item) => <p key={item.id}>{item.title} · {item.superseded ? "已变更" : stamp(item.due_at)}</p>)}
        </Panel>
      </div>
    </>
  )
}
