import { useEffect, useState } from 'react';
import { request } from '../../shared/api/market';

type Backup = { state: string; name: string; files: number; error?: string };
type Status = { heap_bytes: number; go_memory_bytes: number; goroutines: number; gc_count: number; disk: { total_bytes: number; sqlite_bytes: number; archive_bytes: number; backup_bytes: number; budget_bytes: number; available_bytes: number; reserve_bytes: number; protected: boolean }; backup: Backup };
const size = (value: number) => value >= 2 ** 30 ? `${(value / 2 ** 30).toFixed(2)} GiB` : `${(value / 2 ** 20).toFixed(2)} MiB`;

export default function SystemDesk() {
  const [status, setStatus] = useState<Status>();
  const [backup, setBackup] = useState<Backup>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    const read = async () => {
      try {
        const next = await request<Status>('/system', { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) });
        if (!controller.signal.aborted) setStatus(next);
      } catch { if (!controller.signal.aborted) setError('暂时无法读取资源状态'); }
      finally { if (!controller.signal.aborted) timer = window.setTimeout(() => void read(), 15000); }
    };
    void read();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, []);

  async function create() {
    setBusy(true); setError(''); setBackup(undefined);
    try { setBackup(await request<Backup>('/system/backups', { method: 'POST', signal: AbortSignal.timeout(125000) })); }
    catch (failure) { setError(failure instanceof Error ? failure.message : '本地备份失败'); }
    finally { setBusy(false); }
  }

  const current = backup ?? status?.backup;
  return <section className="panel" aria-labelledby="system-heading">
    <header className="panel-heading"><h2 id="system-heading">资源与恢复</h2><button className="local-action" type="button" disabled={busy || !status || status.disk.protected || status.backup.state === 'running'} onClick={() => void create()}>{busy ? '正在备份…' : '创建一致性备份'}</button></header>
    <div className="strategy-preview">
      {error && <p className="detail-error" role="alert">{error}</p>}
      {status && <><dl className="metadata indicator-values">
        <div><dt>Go 堆</dt><dd>{size(status.heap_bytes)}</dd></div><div><dt>Go 运行时内存</dt><dd>{size(status.go_memory_bytes)}</dd></div><div><dt>协程</dt><dd>{status.goroutines}</dd></div><div><dt>GC 次数</dt><dd>{status.gc_count}</dd></div>
      </dl><dl className="metadata indicator-values">
        <div><dt>数据目录与预算</dt><dd>{size(status.disk.total_bytes)} / {size(status.disk.budget_bytes)}</dd></div><div><dt>SQLite 与 WAL</dt><dd>{size(status.disk.sqlite_bytes)}</dd></div><div><dt>归档</dt><dd>{size(status.disk.archive_bytes)}</dd></div><div><dt>备份</dt><dd>{size(status.disk.backup_bytes)}</dd></div><div><dt>磁盘空余</dt><dd>{size(status.disk.available_bytes)}</dd></div>
      </dl>{status.disk.protected && <p className="detail-error">已达到备份保护水位</p>}</>}
      {current?.state === 'ready' && <p role="status">备份 <code>backups/{current.name}</code> · {current.files} 个校验文件</p>}
      {current?.state === 'error' && <p className="detail-error">{current.error}</p>}
      <p className="detail-note">使用 <code>-restore-from</code> 将备份还原至新数据目录。</p>
    </div>
  </section>;
}
