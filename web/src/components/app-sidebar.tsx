"use client";

import Link from "next/link";
import {
  ActivityIcon,
  CalendarDaysIcon,
  ChartCandlestickIcon,
  FeatherIcon,
  NewspaperIcon,
  RadarIcon,
  Settings2Icon,
} from "lucide-react";
import { NavMain } from "@/components/nav-main";
import { Sidebar, SidebarContent, SidebarFooter, SidebarHeader, SidebarMenu, SidebarMenuButton, SidebarMenuItem } from "@/components/ui/sidebar";
import { NavSecondary } from "@/components/nav-secondary";

const monitoring = [
  { title: "市场", url: "/", icon: <ChartCandlestickIcon /> },
  { title: "雷达", url: "/radar/", icon: <RadarIcon /> },
];

const intelligence = [
  { title: "新闻", url: "/news/", icon: <NewspaperIcon /> },
  { title: "事件日历", url: "/calendar/", icon: <CalendarDaysIcon /> },
];

const administration = [
  { title: "策略与告警", url: "/strategy/", icon: <ActivityIcon /> },
  { title: "系统", url: "/system/", icon: <Settings2Icon /> },
];

export function AppSidebar(props: React.ComponentProps<typeof Sidebar>) {
  return (
    <Sidebar variant="inset" {...props}>
      <SidebarHeader className="pt-3">
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton size="lg" render={<Link href="/" aria-label="Talon 市场工作台" />}>
              <div className="flex size-8 items-center justify-center rounded-lg bg-sidebar-primary text-sidebar-primary-foreground">
                <FeatherIcon className="size-4" />
              </div>
              <div className="grid flex-1 text-left leading-tight">
                <span className="truncate text-sm font-semibold tracking-[0.14em]">TALON</span>
                <span className="truncate text-xs text-muted-foreground">市场情报工作台</span>
              </div>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent className="gap-1">
        <NavMain items={monitoring} label="监控" />
        <NavMain items={intelligence} label="情报" />
        <NavMain items={administration} label="管理" />
      </SidebarContent>
      <SidebarFooter>
        <NavSecondary />
      </SidebarFooter>
    </Sidebar>
  );
}
