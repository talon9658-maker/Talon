"use client"

import { useEffect, useState } from "react"
import { Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { events } from "@/data/mockData"
import { Heading, Panel, split, Status } from "./desk"

const reminders = [
  ["macro", "高关注宏观事件"], ["watch", "关注资产相关事件"], ["low", "低覆盖事件"],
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

export function Calendar() {
  const { preferences, message, save, update } = useReminders()
  return (
    <>
      <Heading title="事件日历" note="宏观与市场事件" tag="北京时间 · 静态样例" />
      <div className={split}>
        <Panel title="未来 48 小时" action={<Status>{events.length} 个样例事件</Status>}>
          <div className="divide-y">
            {events.map((event) => (
              <article key={event.time} className="flex items-center gap-3 py-4 sm:gap-6">
                <div className="text-xs text-muted-foreground">{event.day}<time className="mt-1 block font-semibold text-foreground">{event.time}</time></div>
                <div className="flex-1">
                  <h3 className="font-medium">{event.title}</h3>
                  <p className="mt-1 text-xs leading-5 text-muted-foreground">{event.detail}</p>
                </div>
                <Status tone={event.status === "已覆盖" ? "positive" : event.status === "已排程" ? "neutral" : "warning"}>{event.status}</Status>
              </article>
            ))}
          </div>
        </Panel>
        <Panel title="提醒偏好" note="仅保存在当前浏览器">
          {reminders.map(([key, label]) => (
            <label key={key} className="flex items-center gap-3 py-1.5">
              <Checkbox checked={preferences[key]} onCheckedChange={(checked) => update(key, checked)} />{label}
            </label>
          ))}
          <Button variant="outline" onClick={save}><Save />保存偏好</Button>
          <p className="text-xs text-muted-foreground" role="status">{message}</p>
        </Panel>
      </div>
    </>
  )
}
