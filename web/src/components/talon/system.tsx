import Link from "next/link"
import { ArrowRight, CircleAlert, CircleCheck } from "lucide-react"
import { gain, Heading, Metrics, Panel, split } from "./desk"

const services = [
  { name: "本地 API", state: "正常 · 42 ms" },
  { name: "行情连接", state: "正常 · 现货" },
  { name: "新闻采集", state: "部分覆盖 · 2 个来源待更新", warning: true },
  { name: "历史缓存", state: "可用 · 最近 120 根 K 线" },
]

export function System() {
  return (
    <>
      <Heading title="系统状态" note="本地服务与数据质量摘要" tag="演示快照 · 12:40" />
      <Metrics items={[["报价新鲜度", "98.2%"], ["新闻来源", 2, "待更新"], ["历史缺口", 4, "个桶"], ["本地缓存", 120, "根 K 线"]]} />
      <div className={split}>
        <Panel title="服务概览" note="静态示例">
          <dl className="divide-y">
            {services.map((service) => (
              <div key={service.name} className="flex items-center justify-between gap-3 py-4">
                <dt className="flex shrink-0 items-center gap-2">
                  {service.warning ? <CircleAlert className="size-4 text-amber-500" /> : <CircleCheck size={16} className={gain} />}
                  {service.name}
                </dt>
                <dd className="text-right text-xs text-muted-foreground">{service.state}</dd>
              </div>
            ))}
          </dl>
        </Panel>
        <Panel title="数据说明">
          <p className="leading-6 text-muted-foreground">服务状态和报价新鲜度来自演示快照。当前设备的实时检测结果暂未接入。</p>
          <Link href="/data" className="flex items-center gap-2 text-sm hover:underline">查看数据来源与缺口<ArrowRight className="size-4" /></Link>
        </Panel>
      </div>
    </>
  )
}
