"use client"

import * as React from "react"
import Link from "next/link"
import { NavMain } from "@/components/nav-main"
import { NavSecondary } from "@/components/nav-secondary"
import { NavUser } from "@/components/nav-user"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar"
import {
  SettingsIcon,
  LifeBuoyIcon,
  LandmarkIcon,
  BellIcon,
  ChartNoAxesCombined,
  Radar,
  Newspaper,
  CalendarDays,
  Activity,
  Settings2,
} from "lucide-react"

const data = {
  user: {
    name: "Abderrahim G.",
    email: "abderrahim@fintech.com",
    avatar: "/avatars/user.jpg",
  },
  navMarket: [
    { title: "行情分析", url: "/crypto", icon: <ChartNoAxesCombined /> },
    { title: "市场雷达", url: "/crypto?view=radar", icon: <Radar /> },
    { title: "新闻中心", url: "/crypto?view=news", icon: <Newspaper /> },
    { title: "事件日历", url: "/crypto?view=calendar", icon: <CalendarDays /> },
  ],
  navOperations: [
    { title: "策略与告警", url: "/crypto?view=strategy", icon: <Activity /> },
    { title: "系统状态", url: "/crypto?view=system", icon: <Settings2 /> },
  ],
  navSecondary: [
    { title: "通知", url: "/notifications", icon: <BellIcon /> },
    { title: "Settings", url: "/settings", icon: <SettingsIcon /> },
    { title: "Help & Support", url: "/support", icon: <LifeBuoyIcon /> },
  ],
}

export function AppSidebar({ ...props }: React.ComponentProps<typeof Sidebar>) {
  return (
    <Sidebar variant="inset" {...props}>
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton size="lg" render={<Link href="/crypto" />}>
              <div className="flex aspect-square size-8 items-center justify-center rounded-lg bg-sidebar-primary text-sidebar-primary-foreground">
                <LandmarkIcon className="size-4" />
              </div>
              <div className="grid flex-1 text-left text-sm leading-tight">
                <span className="truncate font-semibold">Talon</span>
                <span className="truncate text-xs text-muted-foreground">
                  Market Intelligence
                </span>
              </div>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        <NavMain items={data.navMarket} label="市场工作台" />
        <NavMain items={data.navOperations} label="管理" />
        <NavSecondary items={data.navSecondary} className="mt-auto" />
      </SidebarContent>
      <SidebarFooter>
        <NavUser user={data.user} />
      </SidebarFooter>
    </Sidebar>
  )
}
