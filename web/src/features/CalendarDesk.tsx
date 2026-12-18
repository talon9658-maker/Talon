import { Plus } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { EntrySheet } from './EntrySheet';
import { useEffect, useState, type FormEvent } from 'react';
import { request } from '../../shared/api/market';

type Input = {
  title: string; category: string; url: string; time_zone: string; local_date: string; local_time: string;
  prior: string; forecast: string; actual: string; importance: number; asset_id: string; cancelled: boolean; revision: number;
};
type Entry = Omit<Input, 'local_time'> & { key: string; source: string; scheduled_at: number };
type Reminder = { id: string; title: string; offset_minutes: number; due_at: number; superseded: boolean };

const china = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Shanghai' });
const initial: Input = { title: '', category: 'macro', url: '', time_zone: 'America/New_York', local_date: '', local_time: '', prior: '', forecast: '', actual: '', importance: 2, asset_id: '', cancelled: false, revision: 0 };
const categories = { macro: '宏观', regulation: '监管', world: '国际', exchange: '交易所', security: '安全', project: '项目' };

function localTime(entry: Entry) {
  return entry.scheduled_at ? new Intl.DateTimeFormat('en-GB', { timeZone: entry.time_zone, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(entry.scheduled_at) : '';
}

export default function CalendarDesk() {
  const [entries, setEntries] = useState<Entry[]>();
  const [reminders, setReminders] = useState<Reminder[]>([]);
  const [editor, setEditor] = useState<{ key: string; input: Input }>();
  const [loadError, setLoadError] = useState(false);
  const [error, setError] = useState('');
  const [working, setWorking] = useState(false);
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    const read = async () => {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]);
      try {
        const [calendar, alerts] = await Promise.all([request<{ data: Entry[] }>('/calendar', { signal }), request<{ data: Reminder[] }>('/calendar-reminders', { signal })]);
        if (!controller.signal.aborted) { setEntries(calendar.data); setReminders(alerts.data); setLoadError(false); }
      } catch { if (!controller.signal.aborted) setLoadError(true); }
    };
    void read();
    const timer = window.setInterval(() => void read(), 30000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [reload]);

  function edit(entry: Entry) {
    setError('');
    const { title, category, url, time_zone, local_date, prior, forecast, actual, importance, asset_id, cancelled, revision } = entry;
    setEditor({ key: entry.key, input: { title, category, url, time_zone, local_date, local_time: localTime(entry), prior, forecast, actual, importance, asset_id, cancelled, revision } });
  }

  function update<K extends keyof Input>(key: K, value: Input[K]) {
    setEditor((current) => current ? { ...current, input: { ...current.input, [key]: value } } : current);
  }

  async function save(event: FormEvent) {
    event.preventDefault();
    if (!editor) return;
    setWorking(true);
    setError('');
    try {
      await request(`/calendar/${editor.key}`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(editor.input), signal: AbortSignal.timeout(5000) });
      setEditor(undefined);
      setReload((current) => current + 1);
    } catch (failure) { setError(failure instanceof Error ? failure.message : '保存失败'); }
    finally { setWorking(false); }
  }

  const hasIndicators = entries?.some((entry) => entry.prior || entry.forecast || entry.actual);
  return <section className="panel" aria-labelledby="calendar-heading">
    <header className="panel-heading"><h2 id="calendar-heading">宏观与市场事件</h2>
      <Button onClick={() => { setError(''); setEditor({ key: crypto.randomUUID(), input: { ...initial } }); }}><Plus />录入事件</Button>
    </header>
    {loadError && <p className="table-error" role="alert">暂时无法更新日历</p>}
    {editor && <EntrySheet title={editor.input.revision ? '修订事件' : '录入事件'} saving={working} onClose={() => setEditor(undefined)}>
      <form className="calendar-editor" onSubmit={(event) => void save(event)}>
        <label>标题<input required maxLength={256} value={editor.input.title} onChange={(event) => update('title', event.target.value)} /></label>
        <label>分类<select value={editor.input.category} onChange={(event) => update('category', event.target.value)}>{Object.entries(categories).map(([key, label]) => <option key={key} value={key}>{label}</option>)}</select></label>
        <label>来源地区日期<input required type="date" value={editor.input.local_date} onChange={(event) => update('local_date', event.target.value)} /></label>
        <label>来源地区时间<input type="time" value={editor.input.local_time} onChange={(event) => update('local_time', event.target.value)} /></label>
        <label>IANA 时区<input required value={editor.input.time_zone} onChange={(event) => update('time_zone', event.target.value)} /></label>
        <label>重要度<select value={editor.input.importance} onChange={(event) => update('importance', Number(event.target.value))}><option value={1}>普通</option><option value={2}>重要</option><option value={3}>重大</option></select></label>
        <label>来源链接<input type="url" value={editor.input.url} onChange={(event) => update('url', event.target.value)} /></label>
        <label>关联资产 ID<input inputMode="numeric" value={editor.input.asset_id} onChange={(event) => update('asset_id', event.target.value)} /></label>
        {(['prior', 'forecast', 'actual'] as const).map((key) => <label key={key}>{{ prior: '前值', forecast: '预期', actual: '实际' }[key]}<input maxLength={80} value={editor.input[key]} onChange={(event) => update(key, event.target.value)} /></label>)}
        <label className="calendar-check"><input type="checkbox" checked={editor.input.cancelled} onChange={(event) => update('cancelled', event.target.checked)} />已取消</label>
        {error && <p className="detail-error" role="alert">{error}</p>}
        <div><Button type="submit" disabled={working}>保存事件</Button><Button variant="ghost" type="button" disabled={working} onClick={() => setEditor(undefined)}>取消</Button></div>
      </form>
    </EntrySheet>}
    {!entries?.length && !loadError && <p className="detail-empty">{entries ? '暂无日历事件' : '正在读取日历'}</p>}
    {!!entries?.length && <div className="table-scroll"><table className="quotes-table calendar-table">
      <thead><tr><th>日期与时间</th><th>事件</th>{hasIndicators && <th>前值 / 预期 / 实际</th>}<th>状态</th></tr></thead>
      <tbody>{entries.map((entry) => <tr key={`${entry.source}:${entry.key}`}>
        <td>
          {entry.scheduled_at ? <>
            {china.format(entry.scheduled_at)} 北京
            <small>{entry.local_date} {localTime(entry)} · {entry.time_zone}</small>
          </> : <>
            {entry.local_date} · 时间待定
            <small>{entry.time_zone}</small>
          </>}
        </td>
        <th scope="row">{entry.url ? <a href={entry.url} target="_blank" rel="noreferrer noopener">{entry.title}</a> : entry.title}</th>
        {hasIndicators && <td>{entry.prior || '—'} / {entry.forecast || '—'} / {entry.actual || '—'}</td>}
        <td>{entry.cancelled ? '已取消' : entry.source === 'fomc' ? '美联储' : '手动录入'}{entry.source === 'manual' && <button className="local-action" onClick={() => edit(entry)}>修订</button>}</td>
      </tr>)}</tbody>
    </table></div>}
    <details className="calendar-reminders"><summary>站内提醒 · {reminders.length} 条</summary>{reminders.length === 0 ? <p className="detail-note">暂无到期提醒</p> : <ul>{reminders.map((item) => <li key={item.id}>{china.format(item.due_at)} · {item.title} · {item.offset_minutes === 0 ? '计划时间' : `${Math.abs(item.offset_minutes)} 分钟${item.offset_minutes < 0 ? '前' : '后'}`}{item.superseded ? ' · 原计划已变更' : ''}</li>)}</ul>}</details>
  </section>;
}
