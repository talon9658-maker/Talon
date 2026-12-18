"use client";

import { domAnimation, LazyMotion, MotionConfig, useReducedMotion } from "motion/react";
import * as m from "motion/react-m";
import { lazy, Suspense, useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import type { HistoricalSlice, Kind } from "@/shared/api/market";
import { BrowserNotificationListener } from "./StrategyNotifications";
import { useWorkbenchContext } from "@/components/workbench-context";

const NewsDesk = lazy(() => import("./NewsDesk"));
const CalendarDesk = lazy(() => import("./CalendarDesk"));
const RadarDesk = lazy(() => import("./RadarDesk"));
const StrategyPreview = lazy(() => import("./StrategyPreview"));
const SystemDesk = lazy(() => import("./SystemDesk"));
const InstrumentDetail = lazy(() => import("./InstrumentDetail"));
const AnomalyFeed = lazy(() => import("./AnomalyFeed").then((module) => ({ default: module.AnomalyFeed })));

type Page = "market" | "radar" | "news" | "calendar" | "strategy" | "system";

const title: Record<Page, string> = {
  market: "市场工作台",
  radar: "市场雷达",
  news: "新闻中心",
  calendar: "事件日历",
  strategy: "策略与告警",
  system: "系统",
};

export function WorkbenchPage({ page }: { page: Page }) {
  const [kind, setKind] = useState<Kind>("SPOT");
  const [historical, setHistorical] = useState<HistoricalSlice>();
  const { news, setNews } = useWorkbenchContext();
  const router = useRouter();
  const pathname = usePathname();
  const reduceMotion = useReducedMotion();

  function openHistoricalNews(id: string, asOf: number) {
    setNews({ id, asOf });
    router.push("/news/");
  }

  return (
    <LazyMotion features={domAnimation} strict>
      <MotionConfig reducedMotion="user">
        <BrowserNotificationListener />
        <m.div
          key={pathname}
          initial={reduceMotion ? false : { opacity: 0, y: 5 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.16 }}
        >
          <Suspense fallback={<p className="detail-empty" role="status">正在加载{title[page]}</p>}>
            {page === "market" && (
              <AnomalyFeed kind={kind} onKindChange={setKind} onHistory={setHistorical} onNews={openHistoricalNews} />
            )}
            {page === "radar" && <RadarDesk />}
            {page === "news" && (
              <NewsDesk
                key={news ? String(news.id) + ":" + news.asOf : "current"}
                historical={news}
                onHistory={setHistorical}
                onLatest={() => setNews(undefined)}
              />
            )}
            {page === "calendar" && <CalendarDesk />}
            {page === "strategy" && <StrategyPreview onHistory={setHistorical} onNews={openHistoricalNews} />}
            {page === "system" && <SystemDesk />}
          </Suspense>
        </m.div>
        {historical && (
          <Suspense fallback={<p className="detail-empty" role="status">正在加载历史切片</p>}>
            <InstrumentDetail
              key={[historical.item.id, historical.asOf, historical.observedAt].join(":")}
              item={historical.item}
              kind={historical.kind}
              historical={historical}
              onClose={() => setHistorical(undefined)}
            />
          </Suspense>
        )}
      </MotionConfig>
    </LazyMotion>
  );
}
