import { Plus } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { EntrySheet } from './EntrySheet';
import { useEffect, useState, type FormEvent } from 'react';
import { request, type HistoricalSlice, type Kind } from '../../shared/api/market';
import { NewsHeatRankingPanel } from './NewsHeatPanel';
import { NewsCorroboration, type Corroboration } from './NewsCorroboration';

type Article = { revision_id: string; source: string; title: string; url: string; published_at: number; available_at: number };
type Direction = 'positive' | 'negative' | 'neutral' | 'unknown';
type DirectionReview = { id: string; direction: Direction; note: string; reviewed_at: number };
type Event = { id: string; category: string; first_available_at: number; revision_id: string; direction_review: DirectionReview | null; corroboration: Corroboration | null; articles: Article[]; assessment: { credibility: number; importance: number | null; reason: string } };
type Source = { key: string; name: string; status: string; success_at: number; error?: string };
type Alert = { event_id: string; title: string; url: string; importance: number; emitted_at: number; rule: string; monitor_count: number };
type NewsAnomaly = { episode_id: string; asset_id: string; instrument_id: string; symbol: string; market: Kind; direction: string; kind: string; observed_at: number; as_of: number; match: string };
type AnomalyContext = { state: string; window_minutes: number; truncated: boolean; data: NewsAnomaly[] };

const categories: Record<string, string> = { '': '全部', macro: '宏观', regulation: '监管', world: '国际', security: '安全', exchange: '交易所', project: '项目' };
const date = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short', timeZone: 'Asia/Shanghai' });
const directions: Record<Direction, string> = { positive: '正面', negative: '负面', neutral: '中性／更正后不再适用', unknown: '不确定' };

export default function NewsDesk({ historical, onHistory, onLatest }: { historical?: { id: string; asOf: number }; onHistory: (slice: HistoricalSlice) => void; onLatest: () => void }) {
  const [category, setCategory] = useState('');
  const [selectedID, setSelectedID] = useState<string>();
  const [detailOpen, setDetailOpen] = useState(false);
  const [events, setEvents] = useState<Event[]>();
  const [sources, setSources] = useState<Source[]>([]);
  const [error, setError] = useState(false);
  const [unseen, setUnseen] = useState<Event[]>();
  const [alerts, setAlerts] = useState<Alert[]>([]);
  const [manual, setManual] = useState<{ title: string; url: string; category: string; published: string }>();
  const [manualError, setManualError] = useState('');
  const [saving, setSaving] = useState(false);
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    let first = true;
    const read = async () => {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]);
      try {
        if (historical) {
          const pinned = await request<{ data: Event }>(`/news-events/${encodeURIComponent(historical.id)}?as_of=${historical.asOf}`, { signal });
          if (!controller.signal.aborted) { setEvents([pinned.data]); setError(false); }
          return;
        }
        const [next, coverage, notices] = await Promise.all([
          request<{ data: Event[] }>(`/news-events?category=${encodeURIComponent(category)}`, { signal }),
          request<{ data: Source[] }>('/news-sources', { signal }),
          request<{ data: Alert[] }>('/news-alerts', { signal }),
        ]);
        if (controller.signal.aborted) return;
        if (first) { setEvents(next.data); setUnseen(undefined); first = false; }
        else setUnseen(next.data);
        setSources(coverage.data);
        setAlerts(notices.data);
        setError(false);
      } catch {
        if (!controller.signal.aborted) setError(true);
      }
    };
    void read();
    const timer = historical ? undefined : window.setInterval(() => void read(), 30000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [category, reload, historical]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!manual) return;
    setSaving(true);
    setManualError('');
    try {
      const published = manual.published ? Date.parse(manual.published) : 0;
      if (!Number.isFinite(published) || (manual.published && !/(?:Z|[+-]\d\d:\d\d)$/.test(manual.published))) throw new Error('发布时间需包含 UTC 或明确的时区偏移');
      await request('/news-events/manual', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ title: manual.title, url: manual.url, category: manual.category, published_at: published }), signal: AbortSignal.timeout(5000) });
      setManual(undefined);
      setReload((count) => count + 1);
    } catch (failure) { setManualError(failure instanceof Error ? failure.message : '录入失败'); }
    finally { setSaving(false); }
  }

  const selected = events?.find((event) => event.id === selectedID) ?? events?.[0];
  const origin = new Map(sources.map((source) => [source.key, source.name]));
  const fingerprint = (event: Event) => `${event.id}:${event.revision_id}:${event.direction_review?.id ?? ''}:${event.corroboration?.id ?? ''}:${event.corroboration?.superseded ?? false}:${event.articles.length}`;
  const candidates = events?.flatMap((event) => event.id === selected?.id ? event.articles.slice(1) : event.articles.slice(0, 1)) ?? [];
  const seen = new Set(events?.map(fingerprint));
  const count = unseen?.filter((event) => !seen.has(fingerprint(event))).length ?? 0;

  return <section className="panel news-desk" aria-label="新闻情报">
    <header className="panel-heading">
      {historical ? <h2 id="news-heading">历史证据</h2> : <div className="news-filters" role="group" aria-label="新闻分类">
        {Object.entries(categories).map(([key, label]) => <button key={label} aria-pressed={category === key} onClick={() => {
          if (category === key) return;
          setCategory(key); setSelectedID(undefined); setDetailOpen(false); setEvents(undefined); setUnseen(undefined);
        }}>{label}</button>)}
      </div>}
      {historical ? <Button variant="outline" onClick={onLatest}>返回最新新闻</Button> :
        <Button onClick={() => { setManualError(''); setManual({ title: '', url: '', category: 'exchange', published: '' }); }}><Plus />录入新闻</Button>}
    </header>
    {historical && <p className="detail-note">按异动时点查看：北京时间 {date.format(historical.asOf)} · 不显示之后采集的版本。</p>}
    {error && <p className="table-error" role="alert">暂时无法读取情报</p>}
    {manual && <EntrySheet title="录入新闻" saving={saving} onClose={() => setManual(undefined)}>
      <form className="calendar-editor" onSubmit={(event) => void submit(event)}>
        <label>标题<input required value={manual.title} onChange={(event) => setManual({ ...manual, title: event.target.value })} /></label>
        <label>原文 HTTPS 链接<input required type="url" value={manual.url} onChange={(event) => setManual({ ...manual, url: event.target.value })} /></label>
        <label>分类<select value={manual.category} onChange={(event) => setManual({ ...manual, category: event.target.value })}>{Object.entries(categories).filter(([value]) => value).map(([value, name]) => <option key={value} value={value}>{name}</option>)}</select></label>
        <label>发布时间（含时区）<input placeholder="2026-12-14T09:30:00+08:00" value={manual.published} onChange={(event) => setManual({ ...manual, published: event.target.value })} /></label>
        {manualError && <p role="alert" className="detail-error">{manualError}</p>}
        <div><Button type="submit" disabled={saving}>保存新闻</Button><Button type="button" variant="ghost" disabled={saving} onClick={() => setManual(undefined)}>取消</Button></div>
      </form>
    </EntrySheet>}
    {alerts.length > 0 && <aside className="calendar-reminders" aria-label="重大情报提醒"><details><summary>重大情报提醒 · {alerts.length} 条 · {alerts[0].title}</summary><ul>{alerts.map((alert) => <li key={alert.event_id}><a href={alert.url} target="_blank" rel="noreferrer noopener">{alert.title}</a>{alert.rule === 'S022' ? ' · S022 官方政策' : ''} · 重要度 {alert.importance} · {date.format(alert.emitted_at)}{alert.monitor_count > 0 ? ` · 已为 ${alert.monitor_count} 个标的申请临时 L3` : ' · 仅事件提醒'}</li>)}</ul></details></aside>}
    <div className="news-layout" data-selected={detailOpen}>
      <div className="news-inbox">
        {count > 0 && <button className="news-updates" onClick={() => { setEvents(unseen); setUnseen(undefined); }}>查看 {count} 条更新</button>}
        {!events?.length && !error && <p className="detail-empty">{events ? '尚无已采集事件' : '正在读取事件'}</p>}
        {events?.map((event) => <button className="news-entry" key={event.id} aria-pressed={selected?.id === event.id} onClick={() => {
          setSelectedID(event.id);
          setDetailOpen(true);
          if (window.matchMedia('(max-width: 960px)').matches) requestAnimationFrame(() => document.getElementById('news-detail')?.scrollIntoView({ block: 'start', behavior: 'smooth' }));
        }}>
          <time>{date.format(event.articles[0].published_at || event.articles[0].available_at)}</time>
          <span>{event.articles[0].title}</span>
        </button>)}
      </div>
      <article id="news-detail" tabIndex={-1} className="news-detail" aria-label="新闻证据">
        {selected && <Button className="news-back" variant="ghost" size="sm" onClick={() => {
          setDetailOpen(false);
          requestAnimationFrame(() => document.querySelector('.news-inbox')?.scrollIntoView({ block: 'start', behavior: 'smooth' }));
        }}>← 返回新闻列表</Button>}
        {selected && <>
          <h3>{selected.articles[0].title}</h3>
          <p className="detail-note">首次采集于 {date.format(selected.first_available_at)}</p>
          <p className="detail-note" title={selected.assessment.reason}>来源可信参考 {selected.assessment.credibility} · 重要度 {selected.assessment.importance ?? '待判断'}</p>
          <ul>{selected.articles.map((article) => <li key={article.revision_id}>
            <a href={article.url} target="_blank" rel="noreferrer noopener">{article.title}</a>
            <span>{origin.get(article.source) ?? (article.source === 'manual' ? '手动录入' : article.source)} · 版本 #{article.revision_id} · {article.published_at ? `发布 ${date.format(article.published_at)}` : '来源未提供有效发布时间'} · 采集 {date.format(article.available_at)}</span>
          </li>)}</ul>
          <NewsCorroboration key={fingerprint(selected)} eventID={selected.id} revisionID={selected.revision_id} review={selected.corroboration} candidates={candidates} historical={!!historical} onSaved={() => setReload((value) => value + 1)} />
          <NewsDirection key={fingerprint(selected)} event={selected} historical={!!historical} onSaved={() => setReload((value) => value + 1)} />
          <NewsAnomalies key={selected.id} eventID={selected.id} asOf={historical?.asOf} onHistory={onHistory} />
        </>}
      </article>
    </div>
    {!historical && <>
      <details className="news-context">
        <summary>新闻来源 · {sources.filter((source) => source.status === 'ready').length} / {sources.length} 已更新</summary>
        <ul className="source-list">{sources.map((source) => <li key={source.key} title={source.error}>
          <strong>{source.name}</strong><span>{source.status === 'ready' ? '已更新 ' + date.format(source.success_at) : source.status === 'pending' ? '等待采集' : '来源不可用'}</span>
        </li>)}</ul>
      </details>
      <NewsHeatRankingPanel />
    </>}
  </section>;
}

function NewsDirection({ event, historical, onSaved }: { event: Event; historical: boolean; onSaved: () => void }) {
  const review = event.direction_review;
  const [open, setOpen] = useState(false);
  const [direction, setDirection] = useState<Direction>(review?.direction ?? 'unknown');
  const [note, setNote] = useState(review?.note ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  async function submit(submission: FormEvent) {
    submission.preventDefault();
    setBusy(true);
    setError('');
    try {
      await request(`/news-events/${encodeURIComponent(event.id)}/direction-review`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, signal: AbortSignal.timeout(5000),
        body: JSON.stringify({ revision_id: event.revision_id, review_id: review?.id ?? '', direction, note }),
      });
      setOpen(false);
      onSaved();
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : '保存核验失败');
    } finally { setBusy(false); }
  }
  return <section aria-label="新闻方向核验">
    <p className="detail-note">人工方向：{review ? `${directions[review.direction]} · 北京时间 ${date.format(review.reviewed_at)}` : '当前版本未核验'}</p>
    {review && <p>{review.note}</p>}
    {!historical && !open && <button type="button" className="local-action" onClick={() => setOpen(true)}>核验当前版本方向</button>}
    {!historical && open && <form className="calendar-editor" onSubmit={(submission) => void submit(submission)}>
      <p className="detail-note">标签是本地分析，不预测价格。保存后可参与新闻因子和策略门禁；报道更正后须重新核验。</p>
      <label>影响方向<select value={direction} disabled={busy} onChange={(change) => setDirection(change.target.value as Direction)}>{Object.entries(directions).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
      <label>核验依据<textarea required maxLength={480} value={note} disabled={busy} onChange={(change) => setNote(change.target.value)} /></label>
      <div><button type="submit" className="local-action" disabled={busy || !note.trim()}>保存方向核验</button><button type="button" className="local-action" disabled={busy} onClick={() => setOpen(false)}>关闭</button></div>
      {error && <p role="alert" className="table-error">{error}</p>}
    </form>}
  </section>;
}

function NewsAnomalies({ eventID, asOf, onHistory }: { eventID: string; asOf?: number; onHistory: (slice: HistoricalSlice) => void }) {
  const [result, setResult] = useState<AnomalyContext>();
  const [error, setError] = useState(false);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    const query = asOf === undefined ? '' : `?as_of=${asOf}`;
    void request<AnomalyContext>(`/news-events/${encodeURIComponent(eventID)}/anomalies${query}`, { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) }).then(
      (context) => { if (!controller.signal.aborted) { setResult(context); setError(false); } },
      () => { if (!controller.signal.aborted) setError(true); },
    );
    return () => controller.abort();
  }, [open, eventID, asOf]);

  return <details className="news-context" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary>关联市场异动</summary>
    <p className="detail-note">只筛新闻已发布且入库后、发布时间起 24 小时内的已记录异动；相关不等于因果。</p>
    {error ? <p role="alert">关联异动读取失败</p> : !result ? <p>正在读取关联异动</p> : <>
      {result.data.length ? <ul>{result.data.map((item) => <li key={item.episode_id}>
        <strong>{item.symbol} · {item.market === 'SPOT' ? '现货' : '永续'}</strong>
        <span>{item.match === 'asset' ? '标的匹配' : '宏观主题'} · {item.direction === 'up' ? '上涨侧' : item.direction === 'down' ? '下跌侧' : '成交活跃'} · 北京时间 {date.format(item.observed_at)}</span>
        <button className="local-action" onClick={() => onHistory({ item: { id: item.instrument_id, asset_id: item.asset_id, symbol: item.symbol }, kind: item.market, asOf: item.as_of, observedAt: item.observed_at })}>查看历史切片</button>
      </li>)}</ul> : <p>{result.state === 'published_time_unknown' ? '缺少有效发布时间，无法按时间关联。' : '已保存的异动中未检出匹配记录；不代表市场没有波动。'}</p>}
      {result.truncated && <p className="detail-note">结果达到展示或扫描上限，不代表已穷尽关联。</p>}
    </>}
  </details>;
}
