"use client"

import Link from "next/link"
import { usePathname } from "next/navigation"
import {
  Activity, AlignLeft, BellRing, CalendarDays, ChartNoAxesCombined, Database, ListChecks,
  Diamond, Mountain, Newspaper, Radar, Settings, SlidersHorizontal,
} from "lucide-react"
import { ThemeToggle } from "@/components/theme-toggle"
import { Badge } from "@/components/ui/badge"
import {
  Sidebar, SidebarContent, SidebarFooter, SidebarGroup, SidebarGroupLabel,
  SidebarHeader, SidebarInset, SidebarMenu, SidebarMenuButton, SidebarMenuItem,
  SidebarProvider, SidebarTrigger, useSidebar,
} from "@/components/ui/sidebar"
import { useWorkspace, useMarket } from "@/hooks/use-workspace"
import { useApi } from "@/hooks/use-api"

const groups = [
  { title: "监控", items: [
    { label: "工作台", href: "/", icon: Activity },
    { label: "市场监控", href: "/markets", icon: AlignLeft },
    { label: "市场雷达", href: "/radar", icon: Radar },
    { label: "币种分析", href: "/assets", icon: Diamond },
  ] },
  { title: "情报中心", items: [
    { label: "新闻中心", href: "/news", icon: Newspaper },
    { label: "事件日历", href: "/calendar", icon: CalendarDays },
  ] },
  { title: "分析与预警", items: [
    { label: "指标配置", href: "/strategy-center", icon: SlidersHorizontal },
    { label: "预警中心", href: "/strategies", icon: ListChecks },
    { label: "告警中心", href: "/alerts", icon: BellRing },
    { label: "研究中心", href: "/research", icon: ChartNoAxesCombined },
  ] },
  { title: "数据与管理", items: [
    { label: "数据中心", href: "/data", icon: Database },
    { label: "系统管理", href: "/system", icon: Settings },
  ] },
]

interface WorkbenchShellProps {
  readonly children: React.ReactNode
}

export function WorkbenchShell({ children }: WorkbenchShellProps) {
  return (
    <SidebarProvider style={{ "--sidebar-width": "14.75rem", "--sidebar-width-icon": "4rem" } as React.CSSProperties}>
      <WorkbenchNavigation>{children}</WorkbenchNavigation>
    </SidebarProvider>
  )
}

function WorkbenchNavigation({ children }: WorkbenchShellProps) {
  const pathname = usePathname()
  const active = pathname.startsWith("/assets/") ? "/assets" : pathname
  const page = groups.flatMap((group) => group.items).find((item) => item.href === active)
  const { pending } = useWorkspace()
  const { current, lastAnalysis, connected, fresh, error } = useMarket()
  const sources = useApi<{ingestion_enabled: boolean, markets: Record<string, {stream: string, catalog: string, enabled?: boolean}>, feeds: {status: string}[]}>("sources", 30000)
  const snapshot = sources.data
  const activeMarkets = Object.values(snapshot?.markets ?? {}).filter(item => item.enabled !== false)
  const online = activeMarkets.filter(item => item.stream === "online" && item.catalog === "ready").length
  const partial = snapshot && (online < activeMarkets.length || snapshot.feeds?.some(item => !["ready", "ok", "disabled"].includes(item.status)))
  const availability = error || sources.error ? "采集异常" : !snapshot ? "连接中" : !snapshot.ingestion_enabled ? "离线"
    : !activeMarkets.length ? "行情已暂停" : !online || !connected ? "采集异常" : partial || !fresh ? "部分可用" : "全部正常"
  const { setOpenMobile, isMobile, open } = useSidebar()
  const closeMenu = () => setOpenMobile(false)
  const analysis = lastAnalysis ?? current
  const assetHref = analysis ? "/assets?instrument=" + analysis.id : "/assets"

  return (
    <>
      <Sidebar collapsible="icon">
        <SidebarHeader className="px-4 pt-5 pb-4">
          <Link href="/" aria-label="TALON 工作台" onClick={closeMenu} className="flex items-center gap-3 text-foreground">
            <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-primary text-primary-foreground">
              <Mountain className="size-5" />
            </span>
            <span className="text-sm font-bold group-data-[collapsible=icon]:hidden">
              TALON
              <span className="block text-xs font-normal text-muted-foreground">市场情报工作台</span>
            </span>
          </Link>
        </SidebarHeader>
        <SidebarContent className="group-data-[collapsible=icon]:overflow-y-auto">
          <nav aria-label="主菜单" className="space-y-3 px-2">
            {groups.map((group) => (
              <SidebarGroup key={group.title} className="py-1">
                <SidebarGroupLabel>{group.title}</SidebarGroupLabel>
                <SidebarMenu>
                  {group.items.map(({ label, href, icon: Icon }) => (
                    <SidebarMenuItem key={href}>
                      <SidebarMenuButton
                        render={<Link href={href === "/assets" ? assetHref : href} />}
                        isActive={active === href}
                        aria-current={active === href ? "page" : undefined}
                        aria-label={label}
                        tooltip={label}
                        onClick={closeMenu}
                        className="h-9 gap-3 rounded-lg text-[13px]"
                      >
                        <Icon />
                        <span className="group-data-[collapsible=icon]:hidden">{label}</span>
                        {href === "/alerts" && pending.length > 0 && (
                          <Badge variant="secondary" className="ml-auto group-data-[collapsible=icon]:hidden">{pending.length}</Badge>
                        )}
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  ))}
                </SidebarMenu>
              </SidebarGroup>
            ))}
          </nav>
        </SidebarContent>
        <SidebarFooter className="m-4 gap-1 border-t px-1 pt-3 text-xs group-data-[collapsible=icon]:hidden">
          <strong>本机工作区</strong>
          <span className="text-muted-foreground">本地优先 · Binance</span>
        </SidebarFooter>
      </Sidebar>
      <SidebarInset className="min-w-0 tabular-nums">
        <header className="sticky top-0 z-10 flex h-14 items-center gap-2 border-b bg-background/95 px-3 text-xs backdrop-blur sm:h-15 sm:gap-3 sm:px-6 sm:text-sm">
          <SidebarTrigger aria-label={isMobile ? "打开导航" : open ? "收起侧栏" : "展开侧栏"} />
          <Link className="text-muted-foreground hover:text-foreground" href="/">工作台</Link>
          <span className="text-muted-foreground">/</span>
          <strong className="font-medium">{active === "/" ? "行情分析" : page?.label}</strong>
          <div className="ml-auto flex items-center gap-2 sm:gap-4">
            <Link href="/system" className="hidden items-center gap-2 text-xs text-muted-foreground hover:text-foreground sm:flex">
              <Activity className="size-3.5" />系统状态
            </Link>
            <Link href="/data" title="查看来源健康与采集缺口"><Badge variant="secondary" className="text-[11px]">{availability}</Badge></Link>
            <ThemeToggle />
          </div>
        </header>
        <div className="mx-auto grid w-full max-w-[1480px] min-w-0 grid-cols-1 gap-4 px-3 py-5 sm:p-6 lg:px-7">
          {children}
        </div>
      </SidebarInset>
    </>
  )
}
