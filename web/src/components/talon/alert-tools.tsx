import { useCursorPage } from "./filters"
import { Power } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useApi, useAction } from "@/hooks/use-api"
import { write, stamp } from "@/lib/talon"
import { LoadState, Panel, Status } from "./desk"

interface Channels {
  states: Record<string, {enabled: boolean, revision: number}>
  configured: Record<string, boolean>
}

export function NotificationChannels() {
  const channels = useApi<Channels>("notification-channels")
  const action = useAction()
  return <Panel title="通知渠道">
    <LoadState source={channels} />
    {Object.entries(channels.data?.states ?? {}).map(([id, state]) => {
      const ready = channels.data?.configured[id]
      return <div key={id} className="flex items-center gap-3">
        <strong>{id === "feishu" ? "飞书" : id}</strong>
        <Status>{ready ? state.enabled ? "已启用" : "已停用" : "未配置"}</Status>
        <Button className="ml-auto" size="sm" variant="outline" disabled={!ready || action.busy} onClick={() => action.run(async () => {
          await write("channels/" + id, { enabled: !state.enabled, revision: state.revision }, "PUT").finally(channels.refresh)
        })}><Power />{state.enabled ? "停用" : "启用"}</Button>
      </div>
    })}
    <span role="status">{action.notice}</span>
  </Panel>
}

export function AlertHistory({id}: Readonly<{id: string}>) {
  const path = "alerts/" + id
  const detail = useApi<{signal: {evidence: unknown}}>(path)
  const history = useCursorPage<{id: string, action: string, occurred_at: number}>("告警操作", path + "/actions")
  return <div className="w-full space-y-2 text-sm">
    <LoadState source={detail} />
    {detail.data && <pre className="max-h-48 overflow-auto text-xs">{JSON.stringify(detail.data.signal?.evidence, null, 2)}</pre>}
    <LoadState source={history} empty={!history.data?.data.length && "暂无操作"} />
    {history.data?.data.map(item => <p key={item.id}>{stamp(item.occurred_at)} · {item.action}</p>)}
    {history.controls}
  </div>
}
