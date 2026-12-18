import { Activity, ArrowRight, LayoutGrid, List, Radio } from 'lucide-react';
import { Tabs } from 'radix-ui';
import { Button } from '@/components/ui/button';
import { Segmented } from '@/components/ui/segmented';
import { MarketTable } from './MarketTable';
import { useEffect, useRef, useState } from 'react';
import { anomalies, request, type Anomaly, type Episode, type HistoricalSlice, type Kind } from '../../shared/api/market';
import { MarketBreadthPanel } from './MarketBreadthPanel';

const labels: Record<string, string> = {
  price_up: '价格急涨', price_down: '价格急跌', volume_spike: '成交额放大', oi_change: '持仓量变化', funding_extreme: '资金费率偏高或偏低',
  scan_price_up: '全市场扫描 · 5 分钟上涨', scan_price_down: '全市场扫描 · 5 分钟下跌',
};
const datetime = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'medium' });
const direction = { up: '上涨侧', down: '下跌侧', neutral: '成交活跃' };

function formatValue(event: Anomaly, value: number) {
  return event.kind === 'volume_spike' ? `${value.toFixed(2)} 倍` : `${(value * 100).toFixed(event.kind === 'funding_extreme' ? 4 : 2)}%`;
}

type ContextActions = { onHistory: (slice: HistoricalSlice) => void; onNews: (id: string, asOf: number) => void };

const markets = [{ label: '现货', value: 'SPOT' }, { label: 'USDT 永续', value: 'USDT_PERP' }] as const;

export function AnomalyFeed({ onHistory, onNews, kind, onKindChange }: ContextActions & {
  kind: Kind; onKindChange: (kind: Kind) => void;
}) {
  const [view, setView] = useState('quotes');
  const recordsTab = useRef<HTMLButtonElement>(null);
  const [batchSaving, setBatchSaving] = useState(false);
  const [state, setState] = useState<Awaited<ReturnType<typeof anomalies>>>();
  const [error, setError] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    const read = () => {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]);
      void anomalies(signal).then(
        (result) => { if (!controller.signal.aborted) { setState(result); setError(false); } },
        () => { if (!controller.signal.aborted) setError(true); },
      );
    };
    read();
    const timer = window.setInterval(read, 10000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, []);

  const grouped = new Set(state?.episodes.flatMap((episode) => episode.members.map((event) => event.id)));
  const ungrouped = state?.events.filter((event) => !grouped.has(event.id)) ?? [];
  const recent = (state?.events ?? []).filter((event) => event.phase === 'triggered')
    .sort((left, right) => right.observed_at - left.observed_at).slice(0, 5);
  return <Tabs.Root value={view} onValueChange={setView}>
    <header className="desk-heading">
      <Tabs.List className="desk-tabs" aria-label="市场视图">
        <Tabs.Trigger value="quotes"><List />行情表</Tabs.Trigger>
        <Tabs.Trigger value="heatmap" disabled={batchSaving}><LayoutGrid />热力图</Tabs.Trigger>
        <Tabs.Trigger value="records" ref={recordsTab}><Activity />异动记录</Tabs.Trigger>
      </Tabs.List>
      {view !== 'records' && <Segmented label="交易市场" value={kind} options={markets} onChange={onKindChange} disabled={batchSaving} />}
    </header>
    <div hidden={view === 'records'}>
      <MarketTable key={kind} kind={kind} heatmap={view === 'heatmap'} batchSaving={batchSaving} onSavingChange={setBatchSaving}>
        <section className="panel anomaly-summary" aria-labelledby="anomaly-summary-heading">
          <header className="panel-heading">
            <h2 id="anomaly-summary-heading"><Radio />最新异动</h2>
            <Button variant="link" size="sm" onClick={() => {
              setView('records');
              recordsTab.current?.focus();
              window.scrollTo(0, 0);
            }}>全部记录<ArrowRight /></Button>
          </header>
          {error && <p className="anomaly-summary-status" role="status">更新失败{recent.length > 0 && ' · 显示上次记录'}</p>}
          {!error && !recent.length && <p className="anomaly-summary-status" role="status">{state ? '暂无触发记录' : '正在读取异动'}</p>}
          {recent.length > 0 && <ul className="anomaly-summary-list">
            {recent.map((event) => <li key={event.id}>
              <button type="button" className="anomaly-summary-item" title="查看历史切片" onClick={() => onHistory(historicalSlice(event))}>
                <span className="anomaly-summary-symbol">{event.symbol}</span>
                <span className="anomaly-summary-value">{formatValue(event, event.value)}</span>
                <span className="anomaly-summary-type">{event.market === 'SPOT' ? '现货' : '永续'} · {labels[event.kind] ?? event.kind}</span>
                <time className="anomaly-summary-time" dateTime={new Date(event.observed_at).toISOString()}>{datetime.format(event.observed_at)}</time>
              </button>
            </li>)}
          </ul>}
        </section>
      </MarketTable>
    </div>
    <Tabs.Content value="records" className="panel records-panel">
      <MarketBreadthPanel />
      {error && <p className="table-error" role="status">异动记录暂时无法更新</p>}
      {!error && !state?.events.length && <p className="detail-empty">{state ? '暂无异动记录' : '正在读取异动记录'}</p>}
      {state?.episodes.map((episode) => <EpisodeDetails key={episode.id} episode={episode} onHistory={onHistory} onNews={onNews} />)}
      {ungrouped.length > 0 && <EventTable events={ungrouped} onHistory={onHistory} />}
    </Tabs.Content>
  </Tabs.Root>;
}

function historicalSlice(event: Anomaly): HistoricalSlice {
  return {
    item: { id: event.instrument_id, asset_id: event.asset_id, symbol: event.symbol },
    kind: event.market,
    asOf: event.available_at,
    observedAt: event.observed_at,
  };
}

function EpisodeDetails({ episode, onHistory, onNews }: ContextActions & { episode: Episode }) {
  const triggers = episode.members.filter((event) => event.phase === 'triggered').length;
  const [expanded, setExpanded] = useState(false);
  return <details className="anomaly-episode" onToggle={(event) => { if (event.target === event.currentTarget) setExpanded(event.currentTarget.open); }}>
    <summary><strong>{episode.ticker}</strong> · {direction[episode.direction]} · {triggers} 项触发 · {datetime.format(episode.start_at)}</summary>
    <EventTable events={episode.members} onHistory={onHistory} />
    {expanded && <RelatedNews episodeID={episode.id} asOf={episode.start_at} onNews={onNews} />}
  </details>;
}

type RelatedArticle = { event_id: string; title: string; url: string; source: string; match: string; published_at: number; available_at: number; assessment: { credibility: number; importance: number | null } };
type NewsWindow = { minutes: number; state: string; articles: RelatedArticle[]; unplaced?: RelatedArticle[]; matches: number; truncated?: boolean };

function RelatedNews({ episodeID, asOf, onNews }: Pick<ContextActions, 'onNews'> & { episodeID: string; asOf: number }) {
  const [windows, setWindows] = useState<NewsWindow[]>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    void request<{ data: NewsWindow[] }>(`/anomaly-episodes/${encodeURIComponent(episodeID)}/news`, { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) }).then(
      (result) => { if (!controller.signal.aborted) setWindows(result.data); },
      () => { if (!controller.signal.aborted) setFailed(true); },
    );
    return () => controller.abort();
  }, [episodeID]);
  return <div className="news-context">
    <h3>异动触发时已知的相关新闻</h3>
    {!windows && <p>{failed ? '关联新闻读取失败' : '正在读取关联新闻'}</p>}
    {windows?.map((window) => <section key={window.minutes}>
      <h4>{window.minutes === 30 ? '前 30 分钟' : window.minutes === 120 ? '前 2 小时' : '前 24 小时'}</h4>
      {window.articles.length ? <ul>{window.articles.map((article) => <li key={article.event_id}>
        <a href={article.url} target="_blank" rel="noreferrer noopener">{article.title}</a> · {article.match === 'asset' ? '资产匹配' : '宏观主题'} · {datetime.format(article.published_at)}{article.assessment.importance != null ? ` · 重要度 ${article.assessment.importance}` : ''}
        {' '}<button className="local-action" onClick={() => onNews(article.event_id, asOf)}>查看当时新闻</button>
      </li>)}</ul> : <p className="detail-note">{window.state === 'no_match_in_tracked_sources' ? '已覆盖的订阅中未检出匹配记录' : window.state === 'publication_unknown' ? '有相关报道，但无法确定是否在该窗口发布' : '未检出匹配记录，来源覆盖不足'}</p>}
      {!!window.unplaced?.length && <ul aria-label="发布时间待确认的报道">{window.unplaced.map((article) => <li key={article.event_id}>
        <a href={article.url} target="_blank" rel="noreferrer noopener">{article.title}</a> · 发布时间待确认 · 采集 {datetime.format(article.available_at)}
        {' '}<button className="local-action" onClick={() => onNews(article.event_id, asOf)}>查看当时新闻</button>
      </li>)}</ul>}
      {window.truncated ? <p className="detail-note">扫描达到上限，不能据此确认无相关报道。</p> : window.matches > window.articles.length && <p className="detail-note">匹配 {window.matches} 个事件，展示最近 {window.articles.length} 个。</p>}
    </section>)}
  </div>;
}

function EventTable({ events, onHistory }: Pick<ContextActions, 'onHistory'> & { events: Anomaly[] }) {
  const [evidence,setEvidence] = useState<{ id: string; text: string }>();
  const [followup, setFollowup] = useState<string>();
  async function read(event: Anomaly) {
    setEvidence({ id: event.id, text: '读取冻结证据…' });
    type Snapshot = { trade_coverage: number; trade_net?: string; large_net?: string; oi_quantity?: string; funding_rate?: string; depth_status: string; depth?: { spread?: number } };
    try {
      const { data } = await request<{ data: Snapshot }>(`/anomalies/${event.id}/analysis`, { signal: AbortSignal.timeout(4000) });
      const text = `覆盖 ${data.trade_coverage}/5 分钟 · 主动成交净额 ${data.trade_net ?? '—'} · 大额净额 ${data.large_net ?? '—'} · OI 数量 ${data.oi_quantity ?? '—'} · 盘口 ${data.depth_status === 'OK' && data.depth ? `价差 ${((data.depth.spread ?? 0) * 100).toFixed(3)}%` : '未采到'}`;
      setEvidence((current) => current?.id === event.id ? { id: event.id, text } : current);
    } catch { setEvidence((current) => current?.id === event.id ? { id: event.id, text: '该记录没有可读的冻结样本' } : current); }
  }
  return <div className="table-scroll"><table className="quotes-table">
      <thead><tr><th scope="col">阶段</th><th scope="col">交易对</th><th scope="col">类型</th><th scope="col">观测值</th><th scope="col">触发阈值</th><th scope="col">观测时间（北京）</th><th scope="col">样本</th></tr></thead>
      <tbody>{events.map((event) => <tr key={event.id}>
        <td className={event.phase === 'triggered' ? 'attention' : ''}>{event.phase === 'triggered' ? '已触发' : '已恢复'}</td>
        <th scope="row">{event.symbol} · {event.market === 'SPOT' ? '现货' : '永续'}</th>
        <td title={`规则版本 ${event.rule_version} · 系统可见 ${datetime.format(event.available_at)}`}>{labels[event.kind] ?? event.kind}</td>
        <td title={event.kind === 'oi_change' ? `基线持仓量 ${event.baseline}` : undefined}>{formatValue(event, event.value)}</td>
        <td>{formatValue(event, event.threshold)}</td>
        <td>{datetime.format(event.observed_at)}</td>
        <td>{event.phase === 'triggered' && <><button className="local-action" onClick={() => void read(event)}>查看冻结证据</button>{' '}
          <button className="local-action" onClick={() => onHistory(historicalSlice(event))}>查看历史切片</button>{' '}
          <button className="local-action" onClick={() => setFollowup(event.id)}>查看后续样本</button></>}</td>
      </tr>)}</tbody>
    </table>{evidence && <p className="news-context detail-note" role="status">{evidence.text}</p>}
    {followup && <AnomalyFollowupPanel eventID={followup} onClose={() => setFollowup(undefined)} key={followup} />}</div>;
}

type Followup = { status: string; from?: number; to?: number; as_of?: number; bar_coverage: number; trade_coverage: number; first_open?: string; last_close?: string; return_ratio?: string; trade_net?: string; large_net?: string; poc?: number; w70?: number; oi_quantity?: string; oi_at?: number; funding_rate?: string; funding_at?: number; depth?: { spread: number; available_at: number } };

function AnomalyFollowupPanel({ eventID, onClose }: { eventID: string; onClose: () => void }) {
  const [result, setResult] = useState<Followup>();
  const [failed, setFailed] = useState(false);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    void request<{ data: Followup }>(`/anomalies/${encodeURIComponent(eventID)}/followup`, { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) }).then(
      (next) => { if (!controller.signal.aborted) { setResult(next.data); setFailed(false); } },
      () => { if (!controller.signal.aborted) setFailed(true); },
    );
    return () => controller.abort();
  }, [eventID, revision]);
  const stamp = (value?: number) => value ? datetime.format(value) : '—';
  const ratio = (value?: string | number) => value === undefined ? '—' : `${(Number(value) * 100).toFixed(2)}%`;
  return <section className="news-context" aria-label="异动后续样本">
    <h3>异动后续样本 · #{eventID}</h3>
    <p className="detail-note">触发可见后的首个完整 5 分钟窗口，不是触发时证据，也不代表因果。</p>
    {result?.from && <p className="detail-note">北京时间 {stamp(result.from)} 至 {stamp(result.to)} · 数据水位 {stamp(result.as_of)}</p>}
    {failed ? <p role="alert">后续样本读取失败</p> : !result ? <p role="status">正在读取后续样本</p>
      : result.status === 'sealed' ? <>
        <p role="status">已冻结 · K 线覆盖 {result.bar_coverage}/5 · 主动成交覆盖 {result.trade_coverage}/5</p>
        <dl className="metadata indicator-values">
          <div><dt>窗口涨跌</dt><dd>{ratio(result.return_ratio)}（{result.first_open ?? '—'} → {result.last_close ?? '—'}）</dd></div>
          <div><dt>主动／大额净额（USDT）</dt><dd>{result.trade_net ?? '—'}／{result.large_net ?? '—'}</dd></div>
          <div><dt>成交重心／W70</dt><dd>{result.poc ?? '—'}／{ratio(result.w70)}</dd></div>
          <div><dt>永续 OI 数量</dt><dd>{result.oi_quantity ?? '—'} {result.oi_at ? `· ${stamp(result.oi_at)}` : ''}</dd></div>
          <div><dt>资金费率</dt><dd>{result.funding_rate === undefined ? '—' : `${(Number(result.funding_rate) * 100).toFixed(4)}% · ${stamp(result.funding_at)}`}</dd></div>
          <div><dt>结算附近盘口价差</dt><dd>{result.depth ? `${ratio(result.depth.spread)} · ${stamp(result.depth.available_at)}` : '未采到，不回填'}</dd></div>
        </dl>
      </> : <p role="status">{result.status === 'pending' ? '等待窗口结算' : result.status === 'awaiting_capture' ? '等待后台采样（离线或资源受限时暂缓）' : '无已保存的后续样本（旧记录、队列已满或已过保留期）'}</p>}
    {(failed || result?.status === 'pending' || result?.status === 'awaiting_capture') && <button type="button" className="local-action" onClick={() => setRevision((value) => value + 1)}>刷新样本</button>}
    <button type="button" className="local-action" onClick={onClose}>关闭后续样本</button>
  </section>;
}
