import { useEffect, useState } from 'react';
import { anomalies, request, type Anomaly, type Episode } from '../../shared/api/market';

const labels: Record<string, string> = {
  price_up: '价格急涨', price_down: '价格急跌', volume_spike: '成交额放大', oi_change: '持仓量变化', funding_extreme: '资金费率偏高或偏低',
  scan_price_up: '全市场扫描 · 5 分钟上涨', scan_price_down: '全市场扫描 · 5 分钟下跌',
};
const datetime = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'medium' });
const direction = { up: '上涨侧', down: '下跌侧', neutral: '成交活跃' };

function formatValue(event: Anomaly, value: number) {
  return event.kind === 'volume_spike' ? `${value.toFixed(2)} 倍` : `${(value * 100).toFixed(event.kind === 'funding_extreme' ? 4 : 2)}%`;
}

export function AnomalyFeed() {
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
  return <section className="panel" aria-labelledby="anomaly-heading">
    <div className="panel-heading"><h2 id="anomaly-heading">市场异动</h2></div>
    {error && <p className="table-error" role="status">异动记录暂时无法更新</p>}
    {!error && !state?.events.length && <p className="detail-empty">{state ? '暂无异动记录' : '正在读取异动记录'}</p>}
    {state?.episodes.map((episode) => <EpisodeDetails key={episode.id} episode={episode} />)}
    {ungrouped.length > 0 && <EventTable events={ungrouped} />}
  </section>;
}

function EpisodeDetails({ episode }: { episode: Episode }) {
  const triggers = episode.members.filter((event) => event.phase === 'triggered').length;
  const [expanded, setExpanded] = useState(false);
  return <details className="anomaly-episode" onToggle={(event) => setExpanded(event.currentTarget.open)}>
    <summary><strong>{episode.ticker}</strong> · {direction[episode.direction]} · {triggers} 项触发 · {datetime.format(episode.start_at)}</summary>
    <EventTable events={episode.members} />
    {expanded && <RelatedNews episodeID={episode.id} />}
  </details>;
}

type NewsWindow = { minutes: number; state: string; articles: { event_id: string; title: string; url: string; source: string; match: string; published_at: number; assessment: { credibility: number; importance: number | null } }[] };

function RelatedNews({ episodeID }: { episodeID: string }) {
  const [windows, setWindows] = useState<NewsWindow[]>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    void request<{ data: NewsWindow[] }>(`/anomaly-episodes/${encodeURIComponent(episodeID)}/news`, { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) }).then(
      (result) => setWindows(result.data),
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
      </li>)}</ul> : <p className="detail-note">{window.state === 'no_match_in_tracked_sources' ? '已覆盖的订阅中未检出匹配记录' : '未检出匹配记录，来源覆盖不足'}</p>}
    </section>)}
  </div>;
}

function EventTable({ events }: { events: Anomaly[] }) {
  const [evidence,setEvidence] = useState<{ id: string; text: string }>();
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
        <td>{event.phase === 'triggered' && <button className="local-action" onClick={() => void read(event)}>查看冻结证据</button>}</td>
      </tr>)}</tbody>
    </table>{evidence && <p className="news-context detail-note" role="status">{evidence.text}</p>}</div>;
}
