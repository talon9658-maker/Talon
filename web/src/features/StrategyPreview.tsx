import { Bell, ChartColumn, Plus, SlidersHorizontal } from 'lucide-react';
import { Tabs } from 'radix-ui';
import { Button } from '@/components/ui/button';
import { useEffect, useRef, useState, type ChangeEvent, type FormEvent } from 'react';
import { request, type HistoricalSlice } from '../../shared/api/market';
import { StrategyNotifications } from './StrategyNotifications';
import { SignalFeedback, StrategyReview, type ReviewGroup } from './StrategyReview';
import { parseBuilder, StrategyBuilder, type Signatures } from './StrategyBuilder';

type Evidence = { truth: 'TRUE' | 'FALSE' | 'UNKNOWN'; node: string; observation?: { value: string; reason?: string; reference?: string; available_at?: number; news_event_ids?: string[] }; children?: Evidence[] };
type Result = { data: { instrument_id: string; symbol: string; evidence: Evidence; final?: Evidence }[]; as_of: number };
type Rule = { id: string; name: string; state: string; revision: number; version: number; sha256: string; tree: unknown; muted_until: number };
type Version = { version: number; sha256: string; created_at: number; tree: unknown };
type Template = { id: string; name: string; note?: string; tree: unknown };
type Signal = { id: string; name: string; symbol: string; instrument_id: string; asset_id: string; market: HistoricalSlice['kind']; version: number; mode: string; cutoff_at: number; evaluated_at: number; delivery: string; recovered_at: number | null; recovered_cutoff_at: number | null; recovery_evidence: Evidence | null; alert_id: string | null; acknowledged_at: number | null; evidence: Evidence };
type SectorTrack = { version: number; status: string; groups: { tag: string; status: string; universe: number; eligible: number; archive_misses: number; median_return?: string; excess_return?: string }[] };
type Track = { horizon_ms: number; due_at: number; status: string; return_ratio: string; benchmark_return: string; excess_return: string; mfe: string; mae: string; covered_bars: number; expected_bars: number; path_version: number; mfe_bar_open_at: number | null; mae_bar_open_at: number | null; reversal_at: number | null; reversal_direction: '' | 'above' | 'below'; return_issue?: string; path_issue?: string; benchmark_issue?: string; retry_at?: number | null; sector_benchmark?: SectorTrack };
type Delivery = { channel: string; status: string; reason: string; attempts: number };

const template = JSON.stringify({
  schema: 1, scope: 'matched_usdt_spot_perpetual', clock: 'close:1h', mode: 'observation', confirm_windows: 1,
  root: {op: 'AND', children: [
    { indicator: 'I02.range', market: 'spot', window: '1h', cmp: 'lt', value: '0.02', unit: 'ratio' },
    { indicator: 'I26', market: 'perpetual', window: '1h', cmp: 'gte', value: '0.10', unit: 'ratio' },
  ]},
}, null, 2);
const labels = { TRUE: '满足', FALSE: '不满足', UNKNOWN: '未知' };
const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'short' });
const states: Record<string, string> = { draft: '草稿', observation: '观察', enabled: '已启用', paused: '已暂停' };
const delivery: Record<string, string> = { delivered: '站内已送达', pending: '待送达', observation: '观察记录', expired: '已过期', muted: '静默' };

export default function StrategyPreview({ onHistory, onNews }: { onHistory: (slice: HistoricalSlice) => void; onNews: (id: string, asOf: number) => void }) {
  const [view, setView] = useState('signals');
  const [text, setText] = useState(template);
  const [result, setResult] = useState<Result>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [name, setName] = useState('');
  const [rules, setRules] = useState<Rule[]>([]);
  const [selected, setSelected] = useState<Rule>();
  const [versions, setVersions] = useState<Version[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [signatures, setSignatures] = useState<Signatures>();
  const [showJSON, setShowJSON] = useState(false);
  const [signals, setSignals] = useState<Signal[]>();
  const [group, setGroup] = useState<ReviewGroup>();
  const [cursor, setCursor] = useState('');
  const [nextCursor, setNextCursor] = useState('');
  const [signalError, setSignalError] = useState(false);
  const [signalRefresh, setSignalRefresh] = useState(0);
  const signalsHeading = useRef<HTMLHeadingElement>(null);
  const [trackBySignal, setTrackBySignal] = useState<Record<string, Track[]>>({});
  const [deliveryBySignal, setDeliveryBySignal] = useState<Record<string, Delivery[]>>({});
  const [pageError, setPageError] = useState('');

  useEffect(() => {
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(8000)]);
    void Promise.all([request<{ data: Rule[] }>('/strategies', { signal }), request<{ data: Template[] }>('/strategy-templates', { signal }), request<{ data: Signatures }>('/strategy-indicators', {signal})]).then(
      ([items, builtin, indicators]) => { if(!controller.signal.aborted){setRules(items.data);setTemplates(builtin.data);setSignatures(indicators.data);} },
      () => { if (!controller.signal.aborted) setPageError('无法读取规则或模板'); },
    );
    return () => controller.abort();
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    const query = new URLSearchParams();
    if (group) {
      query.set('rule_id', group.rule_id);
      query.set('version', String(group.version));
      query.set('mode', group.mode);
    }
    if (cursor) query.set('cursor', cursor);
    const load = () => void request<{ data: Signal[]; next_cursor: string }>(`/strategy-signals?${query}`, { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) }).then(
      (response) => { if (!controller.signal.aborted) { setSignals(response.data); setNextCursor(response.next_cursor); setSignalError(false); } },
      () => { if (!controller.signal.aborted) setSignalError(true); },
    );
    load();
    const timer = !group && !cursor ? window.setInterval(load, 15000) : undefined;
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [group, cursor, signalRefresh]);

  function showSignals(nextGroup?: ReviewGroup, nextPage = '') {
    setGroup(nextGroup);
    setCursor(nextPage);
    setSignals(undefined);
    setSignalError(false);
    setNextCursor('');
    setSignalRefresh((value) => value + 1);
    setView('signals');
    requestAnimationFrame(() => signalsHeading.current?.focus());
  }

  function beginDraft(builtin?: Template) {
    setSelected(undefined); setVersions([]); setName(builtin?.name ?? '');
    setText(builtin ? JSON.stringify(builtin.tree, null, 2) : template); setResult(undefined); setError('');
  }

  async function select(rule: Rule) {
    setSelected(rule); setVersions([]); setText(JSON.stringify(rule.tree, null, 2)); setName(rule.name); setError(''); setResult(undefined);
    try { setVersions((await request<{ data: Version[] }>(`/strategies/${rule.id}/versions`, { signal: AbortSignal.timeout(5000) })).data); }
    catch { setError('无法读取版本历史'); }
  }

  async function change(action: 'save' | 'observation' | 'enabled' | 'paused' | 'restore', version?: number) {
    setBusy(true); setError('');
    try {
      const payload = action === 'save' ? { name, tree: JSON.parse(text), revision: selected?.revision ?? 0 }
        : action === 'restore' ? { restore_version: version, revision: selected?.revision }
          : { state: action, revision: selected?.revision };
      const saved = await request<Rule>(selected ? `/strategies/${selected.id}` : '/strategies', {
        method: selected ? 'PUT' : 'POST', body: JSON.stringify(payload), headers: { 'Content-Type': 'application/json' }, signal: AbortSignal.timeout(8000),
      });
      setRules((current) => current.some((rule) => rule.id === saved.id) ? current.map((rule) => rule.id === saved.id ? saved : rule) : [...current, saved]);
      await select(saved);
    } catch (failure) { setError(failure instanceof SyntaxError ? 'JSON 格式无效' : failure instanceof Error ? failure.message : '策略保存失败'); }
    finally { setBusy(false); }
  }

  async function importStrategy(event: ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = '';
    if (!file) return;
    if (file.size > 65536) { setError('策略文件不能超过 64 KiB'); return; }
    setBusy(true); setError('');
    try {
      const saved = await request<Rule>('/strategies/import', {
        method: 'POST', body: await file.text(), headers: { 'Content-Type': 'application/json' }, signal: AbortSignal.timeout(8000),
      });
      setRules((current) => [...current, saved]);
      await select(saved);
    } catch (failure) { setError(failure instanceof Error ? failure.message : '策略导入失败'); }
    finally { setBusy(false); }
  }

  async function acknowledge(item: Signal) {
    if (!item.alert_id) return;
    try {
      await request(`/strategy-alerts/${item.alert_id}/ack`, { method: 'PUT', signal: AbortSignal.timeout(5000) });
      setSignals((current) => current?.map((row) => row.id === item.id ? { ...row, acknowledged_at: Date.now() } : row));
    } catch { setPageError('确认提醒失败'); }
  }

  async function mute(minutes: number) {
    if (!selected) return;
    try {
      const response = await request<{ muted_until: number }>(`/strategies/${selected.id}/mute/${minutes}`, { method: 'PUT', signal: AbortSignal.timeout(5000) });
      setSelected({ ...selected, muted_until: response.muted_until });
      setRules((current) => current.map((rule) => rule.id === selected.id ? { ...rule, muted_until: response.muted_until } : rule));
    } catch { setError('设置静默失败'); }
  }

  async function tracks(id: string) {
    try {
      const response = await request<{ data: Track[] }>(`/strategy-signals/${id}/tracks`, { signal: AbortSignal.timeout(5000) });
      setTrackBySignal((current) => ({ ...current, [id]: response.data }));
    } catch { setPageError('无法读取追踪窗口'); }
  }
  async function deliveries(id: string) {
    try {
      const response = await request<{ data: Delivery[] }>(`/strategy-signals/${id}/deliveries`, { signal: AbortSignal.timeout(5000) });
      setDeliveryBySignal((current) => ({ ...current, [id]: response.data }));
    } catch { setPageError('无法读取外部投递状态'); }
  }
  async function run(event: FormEvent) {
    event.preventDefault();
    setError('');
    setResult(undefined);
    setBusy(true);
    try {
      const tree: unknown = JSON.parse(text);
      const evaluated = await request<Result>('/strategies/preview', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ tree }), signal: AbortSignal.timeout(12000),
      });
      setResult(evaluated);
    } catch (failure) { setError(failure instanceof SyntaxError ? 'JSON 格式无效' : failure instanceof Error ? failure.message : '预览失败'); }
    finally { setBusy(false); }
  }
  const tree = parseBuilder(text);
  return <Tabs.Root value={view} onValueChange={setView}>
    <header className="desk-heading">
      <Tabs.List className="desk-tabs" aria-label="策略工作区">
        <Tabs.Trigger value="signals"><Bell />信号与提醒</Tabs.Trigger>
        <Tabs.Trigger value="editor"><SlidersHorizontal />策略编辑</Tabs.Trigger>
        <Tabs.Trigger value="review"><ChartColumn />策略复盘</Tabs.Trigger>
      </Tabs.List>
      <Button type="button" onClick={() => { beginDraft(); setView('editor'); }} disabled={busy}><Plus />新建策略</Button>
    </header>
    {pageError && <p className="detail-error" role="alert">{pageError}</p>}
    <Tabs.Content value="editor" forceMount className="panel strategy-preview">
      <div className="detail-toolbar">
        <label>已保存策略 <select aria-label="已保存策略" value={selected?.id ?? ''} disabled={busy} onChange={(event) => { const rule = rules.find((item) => item.id === event.target.value); if (rule) void select(rule); else beginDraft(); }}><option value="">新草稿</option>{rules.map((rule) => <option key={rule.id} value={rule.id}>{rule.name} · {states[rule.state]}</option>)}</select></label>
        <label>模板 <select aria-label="策略模板" value="" disabled={busy} onChange={(event) => { const builtin = templates.find((item) => item.id === event.target.value); if (builtin) beginDraft(builtin); }}><option value="">选择模板</option>{templates.map((item) => <option key={item.id} value={item.id}>{item.id} · {item.name}</option>)}</select></label>
      </div>
      <details className="strategy-evidence">
        <summary>导入与导出</summary>
        <div className="detail-toolbar">
          <label>导入为新草稿 <input aria-label="导入为新草稿" type="file" accept=".json,application/json" disabled={busy} onChange={(event) => void importStrategy(event)} /></label>
          {selected && <a href={`/api/v1/strategies/${selected.id}/export`} download>导出已保存策略</a>}
        </div>
        <p className="detail-note">文件包含名称、条件和范围。导入会新建草稿，启用状态、历史信号和通知配置由本机管理。</p>
      </details>
      <form onSubmit={(event) => void run(event)}>
        <label>策略名称<input value={name} onChange={(event) => setName(event.target.value)} maxLength={60} /></label>
        <button className="local-action" type="button" onClick={() => setShowJSON(!showJSON)}>{showJSON ? '表单编辑' : '编辑 JSON'}</button>
        {!showJSON && tree && signatures && <StrategyBuilder tree={tree} signatures={signatures} disabled={busy} onChange={(next) => setText(JSON.stringify(next, null, 2))} />}
        {!showJSON && !tree && <p className="detail-note">当前内容无法显示为表单。请检查 JSON 格式或重新选择模板。</p>}
        {showJSON && <label>条件树 JSON<textarea value={text} onChange={(event) => setText(event.target.value)} spellCheck={false} rows={17} /></label>}
        <Button type="submit" disabled={busy}>{busy ? '求值中…' : '运行预览'}</Button>
        <button className="local-action" type="button" disabled={busy || !name.trim()} onClick={() => void change('save')}>{selected ? '保存新版本' : '保存草稿'}</button>
        {selected && <><button className="local-action" type="button" disabled={busy} onClick={() => void change('observation')}>观察</button><button className="local-action" type="button" disabled={busy} onClick={() => void change('enabled')}>启用站内告警</button><button className="local-action" type="button" disabled={busy} onClick={() => void change('paused')}>暂停</button></>}
      </form>
      {error && <p className="detail-error" role="alert">{error}</p>}
      {selected && <details className="strategy-evidence"><summary>版本 {selected.version} · {states[selected.state]} · 历史版本</summary><ul>{versions.map((version) => <li key={version.version}>v{version.version} · {clock.format(version.created_at)} · <code>{version.sha256.slice(0, 10)}</code> {version.version !== selected.version && <button className="local-action" disabled={busy} onClick={() => void change('restore', version.version)}>恢复为新草稿</button>}</li>)}</ul></details>}
      {selected && <p><button className="local-action" onClick={() => void mute(selected.muted_until > Date.now() ? 0 : 60)}>{selected.muted_until > Date.now() ? '解除静默' : '静默 1 小时'}</button>{selected.muted_until > Date.now() ? ` · 截止 ${clock.format(selected.muted_until)}` : ''}</p>}
      {result && <p className="detail-note">北京时间 {clock.format(result.as_of)} · 本批 {result.data.length} 个交易对</p>}
      {result?.data.map((row) => <details className="strategy-evidence" key={row.instrument_id}>
        <summary>{row.symbol} · {labels[row.evidence.truth]}</summary><EvidenceNode evidence={row.evidence} />{row.final && <><strong>末窗口门槛</strong><EvidenceNode evidence={row.final} /></>}
      </details>)}
    </Tabs.Content>
    <Tabs.Content value="signals" className="panel strategy-preview" forceMount>
      <h3 ref={signalsHeading} tabIndex={-1}>站内提醒</h3>
      <details className="strategy-evidence"><summary>通知渠道与声音</summary><StrategyNotifications /></details>
      {group && <div className="detail-toolbar"><span>{group.name} v{group.version} · {group.mode === 'strict' ? '正式' : '观察'}</span><button className="local-action" onClick={() => showSignals()}>返回全部信号</button></div>}
      {signalError ? <p role="status" className="detail-error">暂时无法读取信号 <button className="local-action" onClick={() => showSignals(group, cursor)}>重试</button></p> : !signals?.length && <p className="detail-empty">{signals ? '暂无信号' : '正在读取信号'}</p>}
      {signals?.map((item) => <details className="strategy-evidence" key={item.id}><summary>{item.name} · {item.symbol} · v{item.version} · {delivery[item.delivery]} · {clock.format(item.cutoff_at)}</summary>
        <p className="detail-note">触发证据截止 · 北京时间 {clock.format(item.evaluated_at)}</p>
        {item.recovered_at && <p>规则首次确认失效 · {item.recovered_cutoff_at ? `收盘 ${clock.format(item.recovered_cutoff_at)} · ` : '旧记录无收盘窗口 · '}判定 {clock.format(item.recovered_at)}</p>}
        {item.recovery_evidence && <details className="strategy-evidence"><summary>查看首次失效证据</summary><EvidenceNode evidence={item.recovery_evidence} /></details>}
        <EvidenceNode evidence={item.evidence} onNews={(id) => onNews(id, item.evaluated_at)} />
        <button className="local-action" onClick={() => onHistory({ item: { id: item.instrument_id, asset_id: item.asset_id, symbol: item.symbol }, kind: item.market, observedAt: item.cutoff_at, asOf: item.evaluated_at, compareLatest: true })}>查看触发时 K 线</button>
        {item.alert_id && <button className="local-action" disabled={!!item.acknowledged_at} onClick={() => void acknowledge(item)}>{item.acknowledged_at ? '已确认' : '确认提醒'}</button>}
        <button className="local-action" onClick={() => void tracks(item.id)}>查看追踪窗口</button>
        <button className="local-action" onClick={() => void deliveries(item.id)}>查看外部投递</button>
        {deliveryBySignal[item.id] && (deliveryBySignal[item.id].length ? <ul>{deliveryBySignal[item.id].map((entry) => <li key={entry.channel}>
          {entry.channel === 'feishu' ? '飞书' : 'Webhook'} · {{ pending: '待发送', sending: '发送中', delivered: '已送达', expired: '已过期', failed: '失败', uncertain: '结果未知', muted: '静默', unconfigured: '渠道已停用或变更' }[entry.status] ?? entry.status} · {entry.attempts} 次尝试
        </li>)}</ul> : <p className="detail-note">该信号无外部投递</p>)}
        {trackBySignal[item.id] && <ul>{trackBySignal[item.id].map((track) => <li key={track.horizon_ms}>
          {track.horizon_ms / 60000} 分钟 · {clock.format(track.due_at)} · {track.status === 'pending' && track.retry_at ? `等待重试 · ${clock.format(track.retry_at)}` : ({pending:'待评估',missing:'收益不可用',partial:'极值覆盖不足',covered:'已评估'}[track.status] ?? track.status)} · {track.covered_bars}/{track.expected_bars} 根
          {track.return_ratio && ` · 收益 ${(Number(track.return_ratio) * 100).toFixed(2)}%`}{track.excess_return && ` · 相对 BTC ${(Number(track.excess_return) * 100).toFixed(2)}%`}{track.mfe && ` · MFE ${(Number(track.mfe) * 100).toFixed(2)}% · MAE ${(Number(track.mae) * 100).toFixed(2)}%`}
          {track.status === 'covered' && <TrackPath track={track} />}
          <TrackQuality track={track} />
          {track.sector_benchmark && <SectorTrackDetails benchmark={track.sector_benchmark} />}
        </li>)}</ul>}
        <SignalFeedback id={item.id} />
      </details>)}
      {(nextCursor || cursor) && <div className="detail-toolbar">
        {nextCursor && <button className="local-action" onClick={() => showSignals(group, nextCursor)}>更早的信号</button>}
        {cursor && <button className="local-action" onClick={() => showSignals(group)}>回到最新信号</button>}
      </div>}
    </Tabs.Content>
    <Tabs.Content value="review" className="panel strategy-preview">
      <StrategyReview onSignals={showSignals} />
    </Tabs.Content>
  </Tabs.Root>;
}

const trackIssues: Record<string, string> = {
  anchor_missing: '起点价格在信号时不可见', endpoint_missing: '到期价格在结算时不可见', both_missing: '起点与到期价格均不可见',
  archive_unavailable: '归档缺失或未通过校验', no_full_minutes: '信号可见后无完整分钟', minutes_missing: '缺少完整闭合分钟',
  target_return_missing: '标的收益不可用', market_missing: '缺少同市场 BTC 交易对',
};

function TrackQuality({ track }: { track: Track }) {
  const evidence = [
    ['收益', track.return_issue],
    ['极值与反转', track.path_issue !== track.return_issue ? track.path_issue : undefined],
    ['BTC 对照', track.benchmark_issue !== 'target_return_missing' ? track.benchmark_issue : undefined],
  ].flatMap(([label, issue]) => issue && trackIssues[issue] ? [`${label}：${trackIssues[issue]}`] : []);
  return evidence.length > 0 ? <p className="detail-note">{evidence.join('；')}</p> : null;
}

function SectorTrackDetails({ benchmark }: { benchmark: SectorTrack }) {
  const reasons: Record<string, string> = { coverage_insufficient: '有效标的不足', target_return_missing: '标的收益不可用', sample_limit: '超出采样上限，未截断计算' };
  const pct = (value?: string) => value ? `${(Number(value) * 100).toFixed(2)}%` : '—';
  return <details className="strategy-evidence">
    <summary>板块收益对照</summary>
    <p className="detail-note">同市场、信号时点冻结成员，排除标的自身；相对收益是百分点差，不替代 BTC 对照。</p>
    {benchmark.status === 'catalog_unavailable' && <p>信号时点没有新鲜且可用的交易目录，未计算板块基准。</p>}
    {benchmark.groups.length > 0 && <ul>{benchmark.groups.map((group) => <li key={group.tag}>
      <strong>{group.tag}</strong> · 有效 {group.eligible}/{group.universe}
      {group.status === 'ready' ? ` · 板块中位收益 ${pct(group.median_return)} · 相对板块 ${pct(group.excess_return)}` : ` · ${reasons[group.status] ?? '不可用'}`}
      {group.archive_misses > 0 && ` · 归档不可用 ${group.archive_misses} 项`}
    </li>)}</ul>}
  </details>;
}

function TrackPath({ track }: { track: Track }) {
  if (!track.path_version) return <p className="detail-note">旧结果未记录极值及反转时点</p>;
  const bar = (time: number | null) => time === null ? '锚点' : `${clock.format(time)} 分钟桶`;
  return <p className="detail-note">MFE 首次：{bar(track.mfe_bar_open_at)} · MAE 首次：{bar(track.mae_bar_open_at)} · {track.reversal_at ? `首次收盘穿越锚点：${clock.format(track.reversal_at)}（${track.reversal_direction === 'below' ? '由上转下' : '由下转上'}）` : '未观察到收盘穿越锚点'}</p>;
}

function EvidenceNode({ evidence, onNews }: { evidence: Evidence; onNews?: (id: string) => void }) {
  return <ul><li><strong>{evidence.node}</strong> · {labels[evidence.truth]}{evidence.observation ? ` · ${evidence.observation.reason || evidence.observation.value}` : ''}
    {evidence.observation?.reference && <span> · {evidence.observation.reference}</span>}
    {!!evidence.observation?.available_at && onNews && <span> · 可用时间 {clock.format(evidence.observation.available_at)}</span>}
    {evidence.observation?.news_event_ids?.length ? <span> · {onNews ? [...new Set(evidence.observation.news_event_ids)].map((id) => <button key={id} className="local-action" onClick={() => onNews(id)}>查看当时情报 #{id}</button>) : `情报编号：${evidence.observation.news_event_ids.join('、')}`}</span> : null}
    {evidence.children?.map((child, index) => <EvidenceNode key={`${child.node}-${index}`} evidence={child} onNews={onNews} />)}
  </li></ul>;
}
