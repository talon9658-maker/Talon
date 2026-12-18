"use client"

import { Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import { useWorkspace } from "@/hooks/use-workspace"
import { AlertList } from "./alerts"
import { Heading, Panel, split, Status } from "./desk"

export function Strategies() {
  const { rules, setRules, addRule, pending } = useWorkspace()
  const enabledCount = rules.filter((rule) => rule.enabled).length

  function toggle(index: number, enabled: boolean) {
    setRules((items) => items.map((item, i) => i === index ? { ...item, enabled } : item))
  }

  return (
    <>
      <Heading title="策略与告警" note="本地演示规则与待确认提醒" action={
        <Button variant="outline" onClick={() => addRule()}><Plus />添加示例规则</Button>
      } />
      <div className={split}>
        <Panel title="监控规则" action={<Status tone="positive">启用 {enabledCount} / {rules.length}</Status>}>
          <div className="divide-y">
            {rules.map((rule, index) => (
              <article className="flex items-center justify-between gap-3 py-4" key={index}>
                <div className="space-y-1.5">
                  <h3 className="font-semibold">{rule.title}</h3>
                  <p className="text-[13px]">{rule.condition}</p>
                  <p className="text-xs text-muted-foreground">{rule.note}</p>
                </div>
                <Switch aria-label={rule.title} checked={rule.enabled} onCheckedChange={(enabled) => toggle(index, enabled)} />
              </article>
            ))}
          </div>
        </Panel>
        <Panel title="待确认提醒" action={<Status tone="warning">{pending.length} 条</Status>}>
          <AlertList pendingOnly />
        </Panel>
      </div>
    </>
  )
}
