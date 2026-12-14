import { Button, Segmented } from 'antd';
import { lazy, Suspense, useEffect, useState } from 'react';
import { loadHealth, type Health } from '../../shared/api/health';
import type { Kind } from '../../shared/api/market';
import { MarketTable } from './MarketTable';
import { AnomalyFeed } from './AnomalyFeed';
import { BrowserNotificationListener } from './StrategyNotifications';

const NewsDesk = lazy(() => import('./NewsDesk'));
const CalendarDesk = lazy(() => import('./CalendarDesk'));
const RadarDesk = lazy(() => import('./RadarDesk'));
const StrategyPreview = lazy(() => import('./StrategyPreview'));
const SystemDesk = lazy(() => import('./SystemDesk'));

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

  useEffect(() => {
    const controller = new AbortController();
    const timeout = AbortSignal.timeout(5000);
    const signal = AbortSignal.any([controller.signal, timeout]);

    void loadHealth(signal).then(
      (data) => {
        if (!controller.signal.aborted) setStatus({ kind: 'online', data });
      },
      () => {
        if (!controller.signal.aborted) setStatus({ kind: 'offline' });
      },
    );
    return () => controller.abort();
  }, [check]);

  const label = status.kind === 'online' ? '后端在线' : status.kind === 'offline' ? '连接失败' : '正在检查';

  return (
    <div className="workbench">
      <BrowserNotificationListener />
      <header className="topbar">
        <a className="wordmark" href="/" aria-label="TALON 工作台">
          <span className="wordmark-icon" aria-hidden="true">T</span>
          TALON
        </a>
        <span className="connection" data-state={status.kind} role="status">
          <span aria-hidden="true" />{label}
        </span>
      </header>

      <main>
        <header className="page-heading">
          <h1>{{market:'工作台',news:'新闻中心',calendar:'事件日历',radar:'市场雷达',strategy:'策略与告警',system:'系统'}[page]}</h1>
          <Segmented<'market' | 'news' | 'calendar' | 'radar' | 'strategy' | 'system'> value={page} options={[{ label: '市场', value: 'market' }, { label: '雷达', value: 'radar' }, { label: '新闻', value: 'news' }, { label: '日历', value: 'calendar' }, { label: '策略', value: 'strategy' }, { label: '系统', value: 'system' }]} onChange={setPage} />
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

        <AnomalyFeed /></> : <Suspense fallback={<p className="detail-empty">正在加载</p>}>{page === 'news' ? <NewsDesk /> : page === 'calendar' ? <CalendarDesk /> : page === 'radar' ? <RadarDesk /> : page === 'strategy' ? <StrategyPreview /> : <SystemDesk />}</Suspense>}
        <dl className="metadata">
          <div><dt>构建版本</dt><dd>{status.kind === 'online' ? status.data.version : '—'}</dd></div>
          <div><dt>最近检查 · 北京时间</dt><dd>{status.kind === 'online' ? formatTime.format(status.data.as_of) : '—'}</dd></div>
        </dl>
      </main>
    </div>
  );
}
