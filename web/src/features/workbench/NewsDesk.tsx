import { useEffect, useState, type FormEvent } from 'react';
import { request } from '../../shared/api/market';

type Article = { source: string; title: string; url: string; published_at: number; available_at: number };
type Event = { id: string; category: string; first_available_at: number; articles: Article[]; assessment: { credibility: number; importance: number | null; reason: string } };
type Source = { key: string; name: string; status: string; success_at: number; error?: string };
type Alert = { event_id: string; title: string; url: string; importance: number; emitted_at: number };

const categories: Record<string, string> = { '': '全部', macro: '宏观', regulation: '监管', world: '国际', security: '安全', exchange: '交易所', project: '项目' };
const date = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short', timeZone: 'Asia/Shanghai' });

export default function NewsDesk() {
  const [category, setCategory] = useState('');
  const [selectedID, setSelectedID] = useState<string>();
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
    const timer = window.setInterval(() => void read(), 30000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [category, reload]);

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
  const fingerprint = (event: Event) => `${event.id}:${event.articles[0].available_at}:${event.articles.length}`;
  const seen = new Set(events?.map(fingerprint));
  const count = unseen?.filter((event) => !seen.has(fingerprint(event))).length ?? 0;

  return <section className="panel news-desk" aria-labelledby="news-heading">
    <header className="panel-heading"><h2 id="news-heading">新闻情报</h2><button className="local-action" onClick={() => { setManualError(''); setManual({ title: '', url: '', category: 'exchange', published: '' }); }}>录入新闻</button></header>
    {error && <p className="table-error" role="alert">暂时无法读取情报</p>}
    {manual && <form className="calendar-editor" onSubmit={(event) => void submit(event)}>
      <label>标题<input required value={manual.title} onChange={(event) => setManual({ ...manual, title: event.target.value })} /></label>
      <label>原文 HTTPS 链接<input required type="url" value={manual.url} onChange={(event) => setManual({ ...manual, url: event.target.value })} /></label>
      <label>分类<select value={manual.category} onChange={(event) => setManual({ ...manual, category: event.target.value })}>{Object.entries(categories).filter(([value]) => value).map(([value, name]) => <option key={value} value={value}>{name}</option>)}</select></label>
      <label>发布时间（含时区）<input placeholder="2026-12-14T09:30:00+08:00" value={manual.published} onChange={(event) => setManual({ ...manual, published: event.target.value })} /></label>
      <div><button className="local-action" type="submit" disabled={saving}>保存新闻</button><button className="local-action" type="button" disabled={saving} onClick={() => setManual(undefined)}>关闭</button></div>
      {manualError && <p role="alert" className="table-error">{manualError}</p>}
    </form>}
    {alerts.length > 0 && <aside className="calendar-reminders" aria-label="重大情报提醒"><h3>重大情报提醒</h3><ul>{alerts.map((alert) => <li key={alert.event_id}><a href={alert.url} target="_blank" rel="noreferrer noopener">{alert.title}</a> · 重要度 {alert.importance} · {date.format(alert.emitted_at)}</li>)}</ul></aside>}
    <div className="news-layout">
      <aside aria-label="新闻分类与来源">
        <div className="news-filters">
          {Object.entries(categories).map(([key, label]) => <button key={label} aria-pressed={category === key} onClick={() => {
            if (category === key) return;
            setCategory(key); setSelectedID(undefined); setEvents(undefined); setUnseen(undefined);
          }}>{label}</button>)}
        </div>
        <ul className="source-list">{sources.map((source) => <li key={source.key} title={source.error}>
          <strong>{source.name}</strong><span>{source.status === 'ready' ? `已更新 ${date.format(source.success_at)}` : source.status === 'pending' ? '等待采集' : '来源不可用'}</span>
        </li>)}</ul>
      </aside>
      <div className="news-inbox">
        {count > 0 && <button className="news-updates" onClick={() => { setEvents(unseen); setUnseen(undefined); }}>查看 {count} 条更新</button>}
        {!events?.length && !error && <p className="detail-empty">{events ? '尚无已采集事件' : '正在读取事件'}</p>}
        {events?.map((event) => <button className="news-entry" key={event.id} aria-pressed={selected?.id === event.id} onClick={() => setSelectedID(event.id)}>
          <time>{date.format(event.articles[0].published_at || event.articles[0].available_at)}</time>
          <span>{event.articles[0].title}</span>
        </button>)}
      </div>
      <article className="news-detail" aria-label="新闻证据">
        {selected && <>
          <h3>{selected.articles[0].title}</h3>
          <p className="detail-note">首次采集于 {date.format(selected.first_available_at)}</p>
          <p className="detail-note" title={selected.assessment.reason}>来源可信参考 {selected.assessment.credibility} · 重要度 {selected.assessment.importance ?? '待判断'} · 价格方向待判断</p>
          <ul>{selected.articles.map((article) => <li key={`${article.source}:${article.url}:${article.available_at}:${article.title}`}>
            <a href={article.url} target="_blank" rel="noreferrer noopener">{article.title}</a>
            <span>{origin.get(article.source) ?? (article.source === 'manual' ? '手动录入' : article.source)} · {article.published_at ? `发布 ${date.format(article.published_at)}` : '来源未提供有效发布时间'} · 采集 {date.format(article.available_at)}</span>
          </li>)}</ul>
        </>}
      </article>
    </div>
  </section>;
}
