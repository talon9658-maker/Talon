import { Button, Segmented } from 'antd';
import { lazy, Suspense, useEffect, useState } from 'react';
import { loadHealth, type Health } from '../../shared/api/health';
import type { HistoricalSlice, Kind } from '../../shared/api/market';
import { MarketTable } from './MarketTable';
import { AnomalyFeed } from './AnomalyFeed';
import { BrowserNotificationListener } from './StrategyNotifications';

const NewsDesk = lazy(() => import('./NewsDesk'));
const CalendarDesk = lazy(() => import('./CalendarDesk'));
const RadarDesk = lazy(() => import('./RadarDesk'));
const StrategyPreview = lazy(() => import('./StrategyPreview'));
const SystemDesk = lazy(() => import('./SystemDesk'));
const InstrumentDetail = lazy(() => import('./InstrumentDetail'));

type HealthState =
  | { kind: 'loading' }
  | { kind: 'online'; data: Health }
  | { kind: 'offline' };

const formatTime = new Intl.DateTimeFormat('zh-CN', {
  dateStyle: 'short',
  timeStyle: 'medium',
  timeZone: 'Asia/Shanghai',
});

export function Workbench() {
  const [status, setStatus] = useState<HealthState>({ kind: 'loading' });
  const [check, setCheck] = useState(0);
  const [kind, setKind] = useState<Kind>('SPOT');
  const [page, setPage] = useState<'market' | 'news' | 'calendar' | 'radar' | 'strategy' | 'system'>('market');
  const [newsContext, setNewsContext] = useState<{ id: string; asOf: number }>();
  const [historical, setHistorical] = useState<HistoricalSlice>();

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

  const label = status.kind === 'online' ? status.data.ready ? '后端在线' : '后端未就绪' : status.kind === 'offline' ? '后端连接失败' : '正在检查';
  function openHistoricalNews(id: string, asOf: number) {
    setNewsContext({ id, asOf });
    setPage('news');
  }

  return (
    <div className="workbench">
      <BrowserNotificationListener />
      <header className="topbar">
        <a className="wordmark" href="/" aria-label="TALON 工作台">
          <span className="wordmark-icon" aria-hidden="true">T</span>
          TALON
        </a>
        <span className="connection" data-state={status.kind === 'online' && !status.data.ready ? 'loading' : status.kind} role="status">
          <span aria-hidden="true" />{label}
        </span>
      </header>

      <main>
        <header className="page-heading">
          <h1>{{market:'工作台',news:'新闻中心',calendar:'事件日历',radar:'市场雷达',strategy:'策略与告警',system:'系统'}[page]}</h1>
          <Segmented<'market' | 'news' | 'calendar' | 'radar' | 'strategy' | 'system'> value={page} options={[{ label: '市场', value: 'market' }, { label: '雷达', value: 'radar' }, { label: '新闻', value: 'news' }, { label: '日历', value: 'calendar' }, { label: '策略', value: 'strategy' }, { label: '系统', value: 'system' }]} onChange={(next) => { setNewsContext(undefined); setPage(next); }} />
          <Button
            loading={status.kind === 'loading'}
            onClick={() => { setStatus({ kind: 'loading' }); setCheck((current) => current + 1); }}
          >
            检查连接
          </Button>
        </header>

        {page === 'market' ? <><section className="panel" aria-labelledby="market-heading">
          <div className="panel-heading">
            <h2 id="market-heading">市场行情</h2>
            <Segmented<Kind> value={kind} options={[{ label: '现货', value: 'SPOT' }, { label: 'USDT 永续', value: 'USDT_PERP' }]} onChange={setKind} />
          </div>
          <MarketTable key={kind} kind={kind} />
        </section>

        <AnomalyFeed onHistory={setHistorical} onNews={openHistoricalNews} /></> : <Suspense fallback={<p className="detail-empty">正在加载</p>}>{page === 'news' ? <NewsDesk key={newsContext ? `${newsContext.id}:${newsContext.asOf}` : 'now'} historical={newsContext} onHistory={setHistorical} onLatest={() => setNewsContext(undefined)} /> : page === 'calendar' ? <CalendarDesk /> : page === 'radar' ? <RadarDesk /> : page === 'strategy' ? <StrategyPreview onHistory={setHistorical} onNews={openHistoricalNews} /> : <SystemDesk />}</Suspense>}
        {historical && <Suspense fallback={<p className="detail-empty">正在加载历史切片</p>}>
          <InstrumentDetail key={`${historical.item.id}:${historical.asOf}:${historical.observedAt}`} item={historical.item} kind={historical.kind} historical={historical} onClose={() => setHistorical(undefined)} />
        </Suspense>}
        <dl className="metadata">
          <div><dt>构建版本</dt><dd>{status.kind === 'online' ? status.data.version : '—'}</dd></div>
          <div><dt>最近检查 · 北京时间</dt><dd>{status.kind === 'online' ? formatTime.format(status.data.as_of) : '—'}</dd></div>
        </dl>
      </main>
    </div>
  );
}
