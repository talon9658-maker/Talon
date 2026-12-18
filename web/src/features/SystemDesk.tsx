import { Cpu, Database, Radio } from 'lucide-react';
import { Tabs } from 'radix-ui';
import { Button } from '@/components/ui/button';
import { useEffect, useState } from 'react';
import { request, type Kind } from '../../shared/api/market';
import { QuoteQualityPanel } from './QuoteQualityPanel';

type Backup = { state: string; name: string; files: number; scope?: 'full' | 'core'; error?: string };
type ArchiveCompaction = { source_interval_ms: number; target_interval_ms: number; removed_rows: number; saved_bytes: number; from_at: number; to_at: number; completed_at: number; pending_cleanup: boolean };
type QuotePipeline = { state: string; latency_samples: number; p99_ms: number | null; applied: number; ignored_stale: number; ignored_unlisted: number; interruptions: number };
type FragmentPreview = { state: 'evaluated' | 'unreadable'; from_at: number; to_at: number; source_bytes: number; rows: number; candidate_rows: number; retained_rows: number; new_coarse_rows: number; keep_reasons: Record<string, number> | null };
type ArchivePreview = { as_of: number; space_limited: boolean; tiers: { source_interval_ms: number; target_interval_ms: number; standard_days: number; focused_days: number; sample: FragmentPreview | null }[] };
type Research = { paused: boolean; revision: number; updated_at: number };
type Status = {
  heap_bytes: number; go_memory_bytes: number; goroutines: number; gc_count: number; gc_pause_total_ns: number;
  disk: { total_bytes: number; sqlite_bytes: number; archive_bytes: number; backup_bytes: number; budget_bytes: number; available_bytes: number; reserve_bytes: number; protected: boolean; history_paused: boolean; quarantine_bytes: number };
  disk_growth_24h: { bytes: number; since_at: number; window_ms: number } | null;
  process: { working_set_bytes: number | null; private_bytes: number | null; cpu_percent_of_host_capacity: number | null; cpu_window_ms: number | null };
  websocket: { connections: number; subscribed: number; limit: number; rejected_at_capacity: number };
  quote_pipeline: Record<Kind, QuotePipeline>;
  queues: { station_pending: number; external_pending: number; external_sending: number; tracking_due: number };
  backup: Backup;
  research: Research;
  archive_compaction: ArchiveCompaction | null;
};
const size = (value: number) => value >= 2 ** 30 ? `${(value / 2 ** 30).toFixed(2)} GiB` : value >= 2 ** 20 || value === 0 ? `${(value / 2 ** 20).toFixed(2)} MiB` : `${(value / 1024).toFixed(2)} KiB`;
const processMemory = (value: number | null) => value === null ? '不可用' : size(value);
const intervalName = (ms: number) => ms >= 3600000 ? `${ms / 3600000}h` : `${ms / 60000}m`;
const quoteKinds = [{ kind: 'SPOT', label: '现货' }, { kind: 'USDT_PERP', label: 'USDT 永续' }] as const;
const archiveReasons: Record<string, string> = {
  manual_lock: '人工锁定', focused_retention: '重点保留期未满', signal_evidence: '信号或追踪取证', overlapping_data: '同粒度数据重叠', incomplete_or_revised_bucket: '缺桶或有修订', coarse_bucket_conflict: '粗粒度已有不同值',
};
const archiveDate = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'short' });

export default function SystemDesk() {
  const [status, setStatus] = useState<Status>();
  const [backup, setBackup] = useState<Backup>();
  const [busy, setBusy] = useState(false);
  const [readError, setReadError] = useState('');
  const [backupError, setBackupError] = useState('');
  const [researchBusy, setResearchBusy] = useState(false);
  const [researchError, setResearchError] = useState('');
  const [scope, setScope] = useState<'full' | 'core'>('full');
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    const read = async () => {
      try {
        const next = await request<Status>('/system', { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) });
        if (!controller.signal.aborted) {
          setStatus((previous) => previous && previous.research.revision > next.research.revision ? { ...next, research: previous.research } : next);
          setReadError('');
        }
      } catch { if (!controller.signal.aborted) setReadError('暂时无法读取资源状态；已有读数可能过期'); }
      finally { if (!controller.signal.aborted) timer = window.setTimeout(() => void read(), 15000); }
    };
    void read();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, []);

  async function create() {
    setBusy(true); setBackupError(''); setBackup(undefined);
    try { setBackup(await request<Backup>(`/system/backups?scope=${scope}`, { method: 'POST', signal: AbortSignal.timeout(125000) })); }
    catch (failure) { setBackupError(failure instanceof Error ? failure.message : '本地备份失败'); }
    finally { setBusy(false); }
  }

  async function setResearch(research: Research) {
    setResearchBusy(true); setResearchError('');
    try {
      const result = await request<Research>('/system/research', {
        method: 'PUT', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ paused: !research.paused, revision: research.revision }), signal: AbortSignal.timeout(5000),
      });
      setStatus((previous) => previous && previous.research.revision <= result.revision ? { ...previous, research: result } : previous);
    } catch (failure) { setResearchError(failure instanceof Error ? failure.message : '保存研究状态失败'); }
    finally { setResearchBusy(false); }
  }

  const current = backup ?? status?.backup;
  const compaction = status?.archive_compaction;
  const cpu = status?.process.cpu_percent_of_host_capacity;
  const cpuWindow = status?.process.cpu_window_ms;
  const growing = status?.disk_growth_24h;
  return <Tabs.Root defaultValue="resources" className="system-desk">
    <header className="desk-heading">
      <Tabs.List className="desk-tabs" aria-label="系统管理">
        <Tabs.Trigger value="resources"><Cpu />运行概况</Tabs.Trigger>
        <Tabs.Trigger value="pipeline"><Radio />行情质量</Tabs.Trigger>
        <Tabs.Trigger value="backup"><Database />存储与备份</Tabs.Trigger>
      </Tabs.List>
    </header>
    {readError && <p className="detail-error" role="alert">{readError}</p>}
    {!status && !readError && <p className="detail-empty" role="status">正在读取资源状态</p>}
    {status?.disk.protected && <p className="detail-error">已达到备份保护水位</p>}
    {status?.disk.history_paused && <p className="detail-error">空间受保护，历史补采已暂停</p>}
    {status && <Tabs.Content value="resources" className="panel system-content">
      <h3>进程资源</h3>
      <dl className="metadata">
        <div><dt>TALON CPU · 占本机容量</dt><dd>{cpu == null || cpuWindow == null ? '暂无采样' : `${cpu.toFixed(2)}% · ${(cpuWindow / 1000).toFixed(1)} 秒`}</dd></div>
        <div><dt>进程工作集</dt><dd>{processMemory(status.process.working_set_bytes)}</dd></div>
        <div><dt>进程私有提交</dt><dd>{processMemory(status.process.private_bytes)}</dd></div>
        <div><dt>Go 堆</dt><dd>{size(status.heap_bytes)}</dd></div>
        <div><dt>Go 运行时内存</dt><dd>{size(status.go_memory_bytes)}</dd></div>
        <div><dt>协程</dt><dd>{status.goroutines}</dd></div>
        <div><dt>GC 次数 / 累计暂停</dt><dd>{status.gc_count} / {(status.gc_pause_total_ns / 1e6).toFixed(1)} ms</dd></div>
      </dl>
      <h3>连接与队列</h3>
      <dl className="metadata">
        <div><dt>工作台 WS · 已连接 / 上限</dt><dd>{status.websocket.connections} / {status.websocket.limit}</dd></div>
        <div><dt>行情订阅 / 超限拒绝</dt><dd>{status.websocket.subscribed} / {status.websocket.rejected_at_capacity}</dd></div>
        <div><dt>站内待送 / 外部待送 / 发送中</dt><dd>{status.queues.station_pending} / {status.queues.external_pending} / {status.queues.external_sending}</dd></div>
        <div><dt>到期待追踪</dt><dd>{status.queues.tracking_due}</dd></div>
      </dl>
      <section aria-label="后台研究控制">
        <div className="detail-toolbar"><h3>后台研究</h3><button type="button" className="local-action" disabled={researchBusy || !!readError} onClick={() => void setResearch(status.research)}>{researchBusy ? '正在保存…' : status.research.paused ? '恢复研究采样' : '暂停研究采样'}</button></div>
        <p role="status">{status.research.paused ? '附加研究已暂停' : '允许附加研究'}{status.research.updated_at > 0 && ` · 北京时间 ${archiveDate.format(status.research.updated_at)}`}</p>
        <p className="detail-note">仅控制异动后续附加采样和雷达扩展小时历史。不关闭实时行情、规则评估、信号追踪、告警或数据保留。恢复时仍受磁盘与来源状态限制。</p>
        {researchError && <p role="alert" className="detail-error">{researchError}</p>}
      </section>
    </Tabs.Content>}
    {status && <Tabs.Content value="pipeline" className="panel system-content">
      <h3>行情处理延迟</h3>
      <dl className="metadata pipeline-metrics">
        {quoteKinds.map(({ kind, label }) => {
          const feed = status.quote_pipeline[kind];
          return <div key={kind}><dt>{label}行情接收至更新 P99</dt><dd>{feed.p99_ms === null ? '暂无行情样本' : `≤ ${Math.ceil(feed.p99_ms * 1000) / 1000} ms · ${feed.latency_samples} 批`}</dd><dd>状态：{feed.state} · 已更新 {feed.applied} · 忽略旧数据 {feed.ignored_stale} · 非目录 {feed.ignored_unlisted} · 断开 {feed.interruptions}</dd></div>;
        })}
      </dl>
      <p className="detail-note">P99 按最近约 1 分钟的批次估算，统计本机收到行情帧至更新内存的耗时。</p>
      <QuoteQualityPanel />
    </Tabs.Content>}
    <Tabs.Content value="backup" forceMount className="panel system-content">
      <h3>存储占用</h3>
      {status && <dl className="metadata">
        <div><dt>数据目录与预算</dt><dd>{size(status.disk.total_bytes)} / {size(status.disk.budget_bytes)}</dd></div>
        <div><dt>SQLite 与 WAL</dt><dd>{size(status.disk.sqlite_bytes)}</dd></div>
        <div><dt>归档</dt><dd>{size(status.disk.archive_bytes)}</dd></div>
        <div><dt>备份</dt><dd>{size(status.disk.backup_bytes)}</dd></div>
        <div><dt>磁盘空余</dt><dd>{size(status.disk.available_bytes)}</dd></div>
        <div><dt>隔离归档</dt><dd>{size(status.disk.quarantine_bytes)}</dd></div>
        <div><dt>近 24 小时磁盘净变化</dt><dd>{growing ? `${growing.bytes > 0 ? '+' : growing.bytes < 0 ? '−' : ''}${size(Math.abs(growing.bytes))} · ${(growing.window_ms / 3600000).toFixed(1)} 小时` : '等待基准样本'}</dd></div>
      </dl>}
      <h3>数据备份</h3>
      <div className="detail-toolbar">
        <label>备份范围 <select value={scope} disabled={busy} onChange={(event) => setScope(event.target.value as 'full' | 'core')}><option value="full">含历史归档</option><option value="core">核心数据（不含历史归档）</option></select></label>
        <Button type="button" disabled={busy || !status || !!readError || status.disk.protected || status.backup.state === 'running'} onClick={() => void create()}>{busy ? '正在备份…' : '创建一致性备份'}</Button>
      </div>
      {backupError && <p className="detail-error" role="alert">{backupError}</p>}
      {current?.state === 'ready' && <p role="status">备份 <code>backups/{current.name}</code> · {current.files} 个校验文件 · {current.scope === 'core' ? '核心数据' : '含归档'}</p>}
      {current?.state === 'error' && <p className="detail-error">{current.error}</p>}
      <p className="detail-note">使用 <code>-restore-from</code> 将备份还原至新数据目录。</p>
      <ArchiveCleanerPreview />
      {status && <p className="detail-note">{compaction ? <>最近 {intervalName(compaction.source_interval_ms)} → {intervalName(compaction.target_interval_ms)} 降采样：{new Date(compaction.completed_at).toLocaleString()} · 移除 {compaction.removed_rows.toLocaleString()} 行 · {compaction.pending_cleanup ? '旧文件待清理' : `释放 ${size(compaction.saved_bytes)} 归档空间`}</> : '尚无归档降采样记录'}</p>}
    </Tabs.Content>
  </Tabs.Root>;
}

function ArchiveCleanerPreview() {
  const [preview, setPreview] = useState<ArchivePreview>();
  const [error, setError] = useState('');
  const [check, setCheck] = useState(0);
  const [loading, setLoading] = useState(false);
  useEffect(() => {
    if (check === 0) return;
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(8000)]);
    void request<ArchivePreview>('/system/archive-preview', { signal }).then(
      (result) => { if (!controller.signal.aborted) setPreview(result); },
      (reason) => { if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : '无法读取归档预览'); },
    ).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [check]);
  return <section aria-labelledby="archive-preview-heading">
    <div className="detail-toolbar">
      <h3 id="archive-preview-heading">归档保留与清理预览</h3>
      <button type="button" className="local-action" disabled={loading} onClick={() => { setPreview(undefined); setError(''); setLoading(true); setCheck((value) => value + 1); }}>{loading ? '正在检查分片…' : '查看清理预览'}</button>
    </div>
    <p className="detail-note">只读检查每档的一个到期样本，不执行清理。候选行需要在正式写入时重新校验，并且新分片更小才会回收。</p>
    {error && <p role="alert" className="detail-error">{error}</p>}
    {preview && <><p className="detail-note">预览时间（北京）{archiveDate.format(preview.as_of)} · 4h 和 1d 长期保留。{preview.space_limited ? '当前空间不足，后台暂缓归档降采样。' : ''}</p>
      <div className="table-scroll"><table className="quotes-table">
        <thead><tr><th scope="col">降采样</th><th scope="col">普通 / 重点保留</th><th scope="col">样本结果</th></tr></thead>
        <tbody>{preview.tiers.map((tier) => {
          const fragment = tier.sample;
          return <tr key={tier.source_interval_ms}>
            <th scope="row">{intervalName(tier.source_interval_ms)} → {intervalName(tier.target_interval_ms)}</th>
            <td>{tier.standard_days} / {tier.focused_days} 天</td>
            <td>{!fragment ? '未发现到期分片' : <>
              <div>{archiveDate.format(fragment.from_at)} 至 {archiveDate.format(fragment.to_at)} · 原分片 {size(fragment.source_bytes)}</div>
              {fragment.state === 'unreadable' ? <span className="detail-error">校验失败，不推荐清理</span> : <>
                <div>候选 {fragment.candidate_rows} 行 · 保留 {fragment.retained_rows} 行 · 拟新增 {fragment.new_coarse_rows} 个粗粒度桶</div>
                {Object.entries(fragment.keep_reasons ?? {}).length > 0 && <div className="detail-note">{Object.entries(fragment.keep_reasons ?? {}).map(([reason, count]) => `${archiveReasons[reason] ?? reason} ${count} 行`).join(' · ')}</div>}
              </>}
            </>}</td>
          </tr>;
        })}</tbody>
      </table></div></>}
  </section>;
}
