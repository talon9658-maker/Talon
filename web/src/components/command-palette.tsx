"use client";

import { useCallback, useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { ActivityIcon, CalendarDaysIcon, ChartCandlestickIcon, CommandIcon, NewspaperIcon, RadarIcon, Settings2Icon } from "lucide-react";
import { Command, CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";

const pages = [
  { label: "市场", icon: ChartCandlestickIcon, href: "/" },
  { label: "雷达", icon: RadarIcon, href: "/radar/" },
  { label: "新闻", icon: NewspaperIcon, href: "/news/" },
  { label: "事件日历", icon: CalendarDaysIcon, href: "/calendar/" },
  { label: "策略与告警", icon: ActivityIcon, href: "/strategy/" },
  { label: "系统", icon: Settings2Icon, href: "/system/" },
];

export function CommandPalette() {
  const [open, setOpen] = useState(false);
  const router = useRouter();

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setOpen((value) => !value);
      }
    }
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, []);

  const select = useCallback((href: string) => {
    setOpen(false);
    router.push(href);
  }, [router]);

  return (
    <>
      <button className="command-shortcut" type="button" onClick={() => setOpen(true)} aria-label="搜索页面">
        <CommandIcon aria-hidden="true" /><span>⌘ K</span>
      </button>
      <CommandDialog open={open} onOpenChange={setOpen} title="前往页面" description="搜索 Talon 工作台页面">
        <Command>
          <CommandInput placeholder="搜索市场、雷达、新闻…" />
          <CommandList>
            <CommandEmpty>没有匹配的页面</CommandEmpty>
            <CommandGroup heading="工作台">
              {pages.map(({ label, href, icon: Icon }) => (
                <CommandItem key={href} onSelect={() => select(href)}>
                  <Icon className="mr-2 size-4" />{label}
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </CommandDialog>
    </>
  );
}
