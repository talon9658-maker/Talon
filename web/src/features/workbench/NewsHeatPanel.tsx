import { useEffect, useState } from 'react';
import { request } from '../../shared/api/market';

type Point = { from: number; to: number; status: string; events: number; total: number | null };
type Heat = { version: number; status: string; current: Point; baseline: Point[]; baseline_samples: number; minimum_samples: number; percentile: number | null };
const clock = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short', timeZone: 'Asia/Shanghai' });
const status: Record<string, string> = { ready: '覆盖完整', warmup: '历史样本预热中', coverage_insufficient: '跟踪来源覆盖不足', publication_unknown: '有相关报道缺少可核实的发布时间', scan_limit: '达到扫描上限' };

export function NewsHeatPanel({ assetID, asOf }: { assetID: string; asOf?: number }) {
  const [open, setOpen] = useState(false);
  const [revision, setRevision] = useState(0);
  const [result, setResult] = useState<Heat>();
  const [error, setError] = useState('');
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    const query = new URLSearchParams({ asset_id: assetID });
    if (asOf !== undefined) query.set('as_of', String(asOf));
    void request<Heat>(`/news-heat?${query}`, { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(6000)]) }).then(
      (value) => { if (!controller.signal.aborted) setResult(value); },
      (failure) => { if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : '无法读取新闻热度'); },
    );
    return () => controller.abort();
  }, [assetID, asOf, open, revision]);
  return <details className="news-context" onToggle={(event) => {
    if (event.target !== event.currentTarget) return;
    if (event.currentTarget.open) { setResult(undefined); setError(''); }
    setOpen(event.currentTarget.open);
  }}>
    <summary>关联新闻热度（I38）</summary>
    {open && <>
      <p className="detail-note">近 24 小时内，按资产关联及宏观主题筛选，并按事件去重。仅统计当前跟踪源范围内可见的报道；热度不表示方向或预测涨跌。</p>
      {error ? <p role="alert" className="detail-error">{error} <button type="button" className="local-action" onClick={() => { setError(''); setRevision((value) => value + 1); }}>重试</button></p>
        : !result ? <p role="status">正在计算新闻热度</p> : <>
          <p className="detail-note">北京时间 {clock.format(result.current.from)} 至 {clock.format(result.current.to)} · 模型 v{result.version}</p>
          <dl className="metadata indicator-values">
            <div><dt>去重重要度合计</dt><dd>{result.current.total ?? '—'}</dd></div>
            <div><dt>计入事件</dt><dd>{result.current.total === null ? '—' : result.current.events}</dd></div>
            <div><dt>历史分位</dt><dd>{result.percentile == null ? '—' : `${result.percentile.toFixed(1)}%`}</dd></div>
          </dl>
          <p role="status">{status[result.status] ?? '不可用'}{result.baseline.length > 0 && ` · 历史有效 ${result.baseline_samples}/${result.baseline.length} 窗（至少 ${result.minimum_samples} 窗）`}</p>
          {result.baseline.length > 0 && <details><summary>查看历史窗口</summary><ul>{result.baseline.map((point) => <li key={point.to}>截至 {clock.format(point.to)} · {point.total === null ? status[point.status] : `合计 ${point.total}，${point.events} 个事件`}</li>)}</ul></details>}
        </>}
    </>}
  </details>;
}
