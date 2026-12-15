import { useState, type FormEvent } from 'react';
import { request } from '../../shared/api/market';

type Verdict = 'independent' | 'syndicated' | 'conflict' | 'unknown';
export type Corroboration = { id: string; compared_revision_id: string; compared_title: string; compared_url: string; verdict: Verdict; note: string; reviewed_at: number; superseded: boolean; bonus: number };
type Candidate = { revision_id: string; title: string };

const verdicts: Record<Verdict, string> = { independent: '独立来源相符', syndicated: '同稿或转引', conflict: '报道事实不一致', unknown: '证据不足' };
const clock = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short', timeZone: 'Asia/Shanghai' });

export function NewsCorroboration({ eventID, revisionID, review, candidates, historical, onSaved }: { eventID: string; revisionID: string; review: Corroboration | null; candidates: Candidate[]; historical: boolean; onSaved: () => void }) {
  const [open, setOpen] = useState(false);
  const [compared, setCompared] = useState(review?.superseded ? '' : review?.compared_revision_id ?? '');
  const [verdict, setVerdict] = useState<Verdict>(review?.superseded ? 'unknown' : review?.verdict ?? 'unknown');
  const [note, setNote] = useState(review?.superseded ? '' : review?.note ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const listID = `news-corroboration-${eventID}`;

  async function save(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError('');
    try {
      await request(`/news-events/${encodeURIComponent(eventID)}/corroboration`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, signal: AbortSignal.timeout(5000),
        body: JSON.stringify({ revision_id: revisionID, compared_revision_id: compared.trim(), review_id: review?.id ?? '', verdict, note }),
      });
      setOpen(false);
      onSaved();
    } catch (failure) { setError(failure instanceof Error ? failure.message : '保存来源核验失败'); }
    finally { setBusy(false); }
  }

  return <section aria-label="新闻来源交叉印证">
    <p className="detail-note">来源交叉印证：{review ? review.superseded ? '对照稿已更正，旧结论失效' : `${verdicts[review.verdict]}${review.bonus ? ` · 可信参考 +${review.bonus}` : ''}` : '当前版本未核验'}</p>
    {review && <p><a href={review.compared_url} target="_blank" rel="noreferrer noopener">{review.compared_title}</a> · 版本 #{review.compared_revision_id} · 北京时间 {clock.format(review.reviewed_at)} · {review.note}</p>}
    {!historical && !open && <button type="button" className="local-action" onClick={() => setOpen(true)}>核验来源</button>}
    {!historical && open && <form className="calendar-editor" onSubmit={(event) => void save(event)}>
      <p className="detail-note">先对照原文，确认不是转载或引用同一份公告。不同域名、相似标题和人工录入链接本身都不能证明独立。核验仅影响来源可信参考，不判断价格方向。</p>
      <label>对照报道版本<input list={listID} inputMode="numeric" pattern="[1-9][0-9]*" maxLength={19} required disabled={busy} value={compared} onChange={(event) => setCompared(event.target.value)} /></label>
      <datalist id={listID}>{candidates.map((candidate) => <option key={candidate.revision_id} value={candidate.revision_id}>{candidate.title}</option>)}</datalist>
      <label>核验结论<select disabled={busy} value={verdict} onChange={(event) => setVerdict(event.target.value as Verdict)}>{Object.entries(verdicts).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
      <label>依据<textarea disabled={busy} required maxLength={480} value={note} onChange={(event) => setNote(event.target.value)} /></label>
      <div><button className="local-action" type="submit" disabled={busy || !compared || !note.trim()}>保存来源核验</button><button className="local-action" type="button" disabled={busy} onClick={() => setOpen(false)}>取消</button></div>
      {error && <p role="alert" className="table-error">{error}</p>}
    </form>}
  </section>;
}
