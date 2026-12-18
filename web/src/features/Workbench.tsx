import { Feather, Menu, PanelLeft, RotateCw } from 'lucide-react';
import { useReducedMotion } from 'motion/react';
import * as m from 'motion/react-m';
import { lazy, Suspense, useEffect, useState } from 'react';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetTrigger } from '@/components/ui/sheet';
import { loadHealth, type Health } from '../../shared/api/health';
import type { HistoricalSlice, Kind } from '../../shared/api/market';
import { AnomalyFeed } from './AnomalyFeed';
import { BrowserNotificationListener } from './StrategyNotifications';
import { pageTitles, WorkbenchNavigation, type WorkbenchPage } from './WorkbenchNavigation';

const NewsDesk = lazy(() => import('./NewsDesk'));
const CalendarDesk = lazy(() => import('./CalendarDesk'));
const RadarDesk = lazy(() => import('./RadarDesk'));
const StrategyPreview = lazy(() => import('./StrategyPreview'));
const SystemDesk = lazy(() => import('./SystemDesk'));
const InstrumentDetail = lazy(() => import('./InstrumentDetail'));

const formatTime = new Intl.DateTimeFormat('zh-CN', {
  dateStyle: 'short', timeStyle: 'medium', timeZone: 'Asia/Shanghai',
});

type HealthState = { kind: 'loading' } | { kind: 'online'; data: Health } | { kind: 'offline' };

export function Workbench() {
  const [status, setStatus] = useState<HealthState>({ kind: 'loading' });
  const [check, setCheck] = useState(0);
  const [kind, setKind] = useState<Kind>('SPOT');
  const [page, setPage] = useState<WorkbenchPage>('market');
  const [collapsed, setCollapsed] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [newsContext, setNewsContext] = useState<{ id: string; asOf: number }>();
  const [historical, setHistorical] = useState<HistoricalSlice>();
  const reduceMotion = useReducedMotion();

  useEffect(() => {
    const controller = new AbortController();
    let timer: number | undefined;
    const refresh = async () => {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]);
      try {
        const data = await loadHealth(signal);
        if (!controller.signal.aborted) setStatus({ kind: 'online', data });
      } catch {
        if (!controller.signal.aborted) setStatus({ kind: 'offline' });
      } finally {
        if (!controller.signal.aborted) timer = window.setTimeout(() => void refresh(), 15000);
      }
    };
    void refresh();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [check]);

  const serviceState = status.kind === 'online' && !status.data.ready ? 'waiting' : status.kind;
  const statusLabel = { online: '后端在线', waiting: '后端未就绪', offline: '后端连接失败', loading: '正在检查' }[serviceState];

  function navigate(next: WorkbenchPage) {
    setNewsContext(undefined);
    setPage(next);
    setMenuOpen(false);
    if (next !== page) window.scrollTo(0, 0);
  }

  function openHistoricalNews(id: string, asOf: number) {
    setNewsContext({ id, asOf });
    setPage('news');
    window.scrollTo(0, 0);
  }

  return (
    <div className="workbench" data-collapsed={collapsed}>
      <BrowserNotificationListener />
      <aside className="workbench-sidebar" id="workbench-sidebar">
        <a className="wordmark" href="/" aria-label="TALON 工作台" onClick={(event) => {
          if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
          event.preventDefault();
          navigate('market');
        }}>
          <span className="wordmark-icon" aria-hidden="true"><Feather size={19} /></span>
          <span className="wordmark-label">TALON</span>
        </a>
        <WorkbenchNavigation page={page} onNavigate={navigate} collapsed={collapsed} />
      </aside>

      <div className="workspace">
        <header className="topbar">
          <div className="topbar-title">
            <Button variant="ghost" size="icon" className="desktop-nav-trigger" aria-label={collapsed ? '展开侧栏' : '收起侧栏'}
              aria-expanded={!collapsed} aria-controls="workbench-sidebar" onClick={() => setCollapsed(!collapsed)}>
              <PanelLeft aria-hidden="true" />
            </Button>
            <Sheet open={menuOpen} onOpenChange={setMenuOpen}>
              <SheetTrigger asChild>
                <Button variant="ghost" size="icon-lg" className="mobile-nav-trigger" aria-label="打开导航"><Menu aria-hidden="true" /></Button>
              </SheetTrigger>
              <SheetContent side="left" className="navigation-sheet" aria-describedby={undefined}>
                <SheetHeader><SheetTitle>TALON 导航</SheetTitle></SheetHeader>
                <WorkbenchNavigation page={page} onNavigate={navigate} />
              </SheetContent>
            </Sheet>
            <h1>{pageTitles[page]}</h1>
          </div>
          <div className="topbar-status">
            <span className="connection" data-state={serviceState} role="status"><span aria-hidden="true" />{statusLabel}</span>
            <Button variant="outline" size="icon" aria-label="检查连接" title="检查连接" disabled={status.kind === 'loading'}
              onClick={() => { setStatus({ kind: 'loading' }); setCheck((current) => current + 1); }}>
              <RotateCw className={status.kind === 'loading' ? 'motion-safe:animate-spin' : undefined} aria-hidden="true" />
            </Button>
          </div>
        </header>

        <main>
          <m.div key={page} initial={reduceMotion ? false : { opacity: 0, y: 5 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.16 }}>
            {page === 'market' ? (
              <AnomalyFeed kind={kind} onKindChange={setKind} onHistory={setHistorical} onNews={openHistoricalNews} />
            ) : (
              <Suspense fallback={<p className="detail-empty" role="status">正在加载</p>}>
                {page === 'news' ? <NewsDesk key={newsContext ? [newsContext.id, newsContext.asOf].join(':') : 'now'} historical={newsContext} onHistory={setHistorical} onLatest={() => setNewsContext(undefined)} />
                  : page === 'calendar' ? <CalendarDesk />
                    : page === 'radar' ? <RadarDesk />
                      : page === 'strategy' ? <StrategyPreview onHistory={setHistorical} onNews={openHistoricalNews} />
                        : <SystemDesk />}
              </Suspense>
            )}
          </m.div>
          {historical && <Suspense fallback={<p className="detail-empty" role="status">正在加载历史切片</p>}>
            <InstrumentDetail key={[historical.item.id, historical.asOf, historical.observedAt].join(':')} item={historical.item} kind={historical.kind} historical={historical} onClose={() => setHistorical(undefined)} />
          </Suspense>}
          {page === 'system' && <dl className="metadata build-metadata">
            <div><dt>构建版本</dt><dd>{status.kind === 'online' ? status.data.version : '—'}</dd></div>
            <div><dt>最近检查 · 北京时间</dt><dd>{status.kind === 'online' ? formatTime.format(status.data.as_of) : '—'}</dd></div>
          </dl>}
        </main>
      </div>
    </div>
  );
}
