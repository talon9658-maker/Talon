import { useEffect, useState } from 'react';
import { request } from '../../shared/api/market';

type Review = { rule_id: string; name: string; version: number; mode: string; horizon_ms: number; total: number; pending: number; due_unmeasured: number;
  missing: number; partial: number; covered: number; overlap: number; false_positive: number; return_count: number; benchmark_count: number; average_return: number | null; average_excess: number | null };
export type ReviewGroup = Pick<Review, 'rule_id' | 'name' | 'version' | 'mode'>;
type Feedback = { verdict: 'unreviewed' | 'useful' | 'false_positive'; note: string; updated_at: number };
const percent = (value: number | null) => value == null ? '—' : `${(100 * value).toFixed(2)}%`;

export function StrategyReview({ onSignals }: { onSignals: (group: ReviewGroup) => void }) {
  const [rows, setRows] = useState<Review[]>();
  const [error, setError] = useState(false);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    void request<{ data: Review[] }>('/strategy-review', { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) }).then(
      (response) => { if (!controller.signal.aborted) { setRows(response.data); setError(false); } },
      () => { if (!controller.signal.aborted) setError(true); },
    );
    return () => controller.abort();
  }, [revision]);

  return <section className="strategy-review" aria-label="策略复盘统计">
    <h3>策略复盘</h3>
    <button className="local-action" onClick={() => setRevision((value) => value + 1)}>刷新复盘</button>
    {error && <p className="detail-error">复盘暂时不可读</p>}
    {!error && !rows?.length && <p className="detail-note">{rows ? '暂无可复盘信号' : '正在读取'}</p>}
    {!!rows?.length && <div className="table-scroll"><table className="quotes-table"><thead><tr>
      <th>策略</th><th>期限（分钟）</th><th>待到期 / 待处理</th><th>缺价 / 部分 / 覆盖</th><th>重叠</th><th>误报</th><th>平均收益</th><th>平均超额</th><th>信号</th>
    </tr></thead><tbody>{rows.map((row) => <tr key={`${row.rule_id}:${row.version}:${row.mode}:${row.horizon_ms}`}>
      <td>{row.name} v{row.version} · {row.mode === 'strict' ? '正式' : '观察'}</td><td>{row.horizon_ms / 60000}</td>
      <td>{row.pending} / {row.due_unmeasured}</td><td>{row.missing} / {row.partial} / {row.covered}</td><td>{row.overlap}</td><td>{row.false_positive}</td>
      <td>{percent(row.average_return)} · {row.return_count}/{row.total}</td><td>{percent(row.average_excess)} · {row.benchmark_count}/{row.total}</td>
      <td><button className="local-action" onClick={() => onSignals(row)}>查看信号</button></td>
    </tr>)}</tbody></table></div>}
  </section>;
}

export function SignalFeedback({ id }: { id: string }) {
  const [feedback, setFeedback] = useState<Feedback>();
  const [message, setMessage] = useState('');
  const [busy, setBusy] = useState(false);
  async function load() {
    setBusy(true); setMessage('');
    try { setFeedback(await request<Feedback>(`/strategy-signals/${id}/feedback`, { signal: AbortSignal.timeout(5000) })); }
    catch { setMessage('读取标记失败'); }
    finally { setBusy(false); }
  }
  async function save() {
    if (!feedback) return;
    setBusy(true); setMessage('');
    try {
      setFeedback(await request<Feedback>(`/strategy-signals/${id}/feedback`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, signal: AbortSignal.timeout(5000), body: JSON.stringify({ verdict: feedback.verdict, note: feedback.note }) }));
      setMessage('已保存人工标记');
    } catch { setMessage('保存标记失败'); }
    finally { setBusy(false); }
  }
  return <div className="detail-toolbar">
    {feedback ? <><label>标记 <select disabled={busy} value={feedback.verdict} onChange={(event) => setFeedback({ ...feedback, verdict: event.target.value as Feedback['verdict'] })}>
      <option value="unreviewed">未评估</option><option value="useful">有用</option><option value="false_positive">误报</option>
    </select></label><label>备注 <input disabled={busy} maxLength={360} value={feedback.note} onChange={(event) => setFeedback({ ...feedback, note: event.target.value })} /></label><button className="local-action" disabled={busy} onClick={() => void save()}>保存人工标记</button></>
      : <button className="local-action" disabled={busy} onClick={() => void load()}>人工标记</button>}
    {message && <span className="detail-note" role="status">{message}</span>}
  </div>;
}
