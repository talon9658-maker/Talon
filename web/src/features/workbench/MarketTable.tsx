import { Button, Checkbox, Input, Segmented } from 'antd';
import { lazy, Suspense, useEffect, useState } from 'react';
import { instruments, saveWatch, saveWatchBatch, type Instrument, type Kind } from '../../shared/api/market';
import { useQuotes } from './useQuotes';
import { MarketHeatmap } from './MarketHeatmap';

const sourceText: Record<string, string> = {
  initializing: '等待目录', connecting: '连接中', online: '实时行情', ready: '目录已更新',
  paused: '外部采集已暂停', offline: '数据源离线', restricted: '数据源访问受限', rate_limited: '数据源限流',
};

const tradingText: Record<string, string> = {
  TRADING: '交易中', PENDING: '待上线', HALTED: '暂停', DELISTING: '即将下架', DELISTED: '已下架', UNKNOWN: '待核实',
};

const compact = new Intl.NumberFormat('zh-CN', { notation: 'compact', maximumFractionDigits: 2 });
const clock = new Intl.DateTimeFormat('zh-CN', { timeStyle: 'medium', timeZone: 'Asia/Shanghai' });
const pageSize = 30;
const batchLimit = 50;
const InstrumentDetail = lazy(() => import('./InstrumentDetail'));

export function MarketTable({ kind }: { kind: Kind }) {
  const [items, setItems] = useState<Instrument[]>([]);
  const [query, setQuery] = useState('');
  const [watchedOnly, setWatchedOnly] = useState(false);
  const [page, setPage] = useState(0);
  const [revision, setRevision] = useState(0);
  const [pending, setPending] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [catalogError, setCatalogError] = useState('');
  const [batchMode, setBatchMode] = useState(false);
  const [checked, setChecked] = useState<Map<string, Instrument>>(new Map());
  const [batchSaving, setBatchSaving] = useState(false);
  const [notice, setNotice] = useState('');
  const [selected, setSelected] = useState<Instrument | null>(null);
  const [view, setView] = useState<'quotes' | 'heatmap'>('quotes');
  const feed = useQuotes(kind);
  const catalogAt = feed.source?.catalog_at;

  useEffect(() => {
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(10000)]);
    void instruments(kind, signal).then(
      (rows) => { if (!controller.signal.aborted) { setItems(rows); setLoading(false); setCatalogError(''); } },
      (failure: Error) => { if (!controller.signal.aborted) { setCatalogError(failure.message); setLoading(false); } },
    );
    return () => controller.abort();
  }, [kind, catalogAt, feed.connected, revision]);

  async function toggle(item: Instrument) {
    setPending(item.asset_id);
    setError('');
    try {
      const result = await saveWatch(item);
      setItems((previous) => previous.map((row) => row.asset_id === item.asset_id
        ? { ...row, watched: result.watched, watch_revision: result.revision } : row));
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : '保存自选失败');
    } finally {
      setPending(null);
      setRevision((current) => current + 1);
    }
  }

  function toggleBatchRow(item: Instrument) {
    setNotice('');
    setChecked((previous) => {
      const next = new Map(previous);
      if (!next.delete(item.asset_id) && next.size < batchLimit) next.set(item.asset_id, item);
      return next;
    });
  }

  async function commitBatch(watched: boolean) {
    if (!checked.size || batchSaving) return;
    setBatchSaving(true);
    setError('');
    setNotice('');
    try {
      const result = await saveWatchBatch([...checked.values()], watched);
      const updates = new Map(result.data.map((row) => [row.asset_id, row]));
      setItems((previous) => previous.map((row) => {
        const update = updates.get(row.asset_id);
        return update ? { ...row, watched: update.watched, watch_revision: update.revision } : row;
      }));
      setNotice(`已保存 ${result.data.length} 个资产的自选状态`);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : '批量自选保存失败');
    } finally {
      setChecked(new Map());
      setRevision((current) => current + 1);
      setBatchSaving(false);
    }
  }

  const filtered = items.filter((item) => (!watchedOnly || item.watched) && item.symbol.toLowerCase().includes(query.trim().toLowerCase()));
  const maxPage = Math.max(Math.ceil(filtered.length / pageSize) - 1, 0);
  const currentPage = Math.min(page, maxPage);
  const rows = filtered.slice(currentPage * pageSize, (currentPage + 1) * pageSize);
  const thisPage = [...new Map(rows.map((row) => [row.asset_id, row])).values()];
  const pageSelected = thisPage.length > 0 && thisPage.every((item) => checked.has(item.asset_id));
  const pageFits = checked.size + thisPage.filter((item) => !checked.has(item.asset_id)).length <= batchLimit;
  const status = !feed.connected ? '工作台实时连接恢复中'
    : feed.source?.catalog === 'restricted' || feed.source?.catalog === 'rate_limited' || feed.source?.catalog === 'offline'
      ? sourceText[feed.source.catalog]
      : feed.source?.stream === 'online' && !feed.quoteFresh ? '已连接，等待新鲜报价'
        : sourceText[feed.source?.stream ?? 'initializing'];
  const sourceError = feed.source?.catalog_error ?? feed.source?.stream_error;

  return (
    <>
      <div className="market-toolbar">
        <Input.Search aria-label="搜索交易对" placeholder="搜索交易对" value={query} allowClear onChange={(event) => { setQuery(event.target.value); setPage(0); }} />
        <Checkbox checked={watchedOnly} onChange={(event) => { setWatchedOnly(event.target.checked); setPage(0); }}>仅自选</Checkbox>
        <Segmented<'quotes' | 'heatmap'> value={view} options={[{label: '行情表', value: 'quotes'}, {label: '热力图', value: 'heatmap'}]} disabled={batchSaving} onChange={(next) => { setView(next); if (next === 'heatmap') { setBatchMode(false); setChecked(new Map()); } }} />
        {view === 'quotes' && <Button disabled={batchSaving || pending !== null} aria-pressed={batchMode} onClick={() => { setBatchMode(!batchMode); setChecked(new Map()); setNotice(''); }}>{batchMode ? '退出批量修改' : '批量自选'}</Button>}
        <span className="source-status" role="status">Binance · {status}{sourceError ? ` · ${sourceError}` : ''}</span>
      </div>
      {batchMode && <div className="market-toolbar" aria-label="批量自选操作">
        <span>已选 {checked.size} / {batchLimit} 个资产</span>
        <Button disabled={batchSaving || !thisPage.length || (!pageSelected && !pageFits)} onClick={() => setChecked((previous) => {
          const next = new Map(previous);
          for (const item of thisPage) { if (pageSelected) next.delete(item.asset_id); else next.set(item.asset_id, item); }
          return next;
        })}>{pageSelected ? '取消本页选择' : '选择本页'}</Button>
        <Button disabled={batchSaving || !checked.size} onClick={() => void commitBatch(true)}>加入所选自选</Button>
        <Button disabled={batchSaving || !checked.size} onClick={() => void commitBatch(false)}>移除所选自选</Button>
      </div>}
      {notice && <p className="market-state" role="status">{notice}</p>}
      {error && <div className="table-error" role="alert">{error}</div>}
      {catalogError && <div className="table-error" role="alert">暂时无法刷新交易目录：{catalogError}</div>}
      {view === 'heatmap' ? <MarketHeatmap items={filtered} quotes={feed.quotes} connected={feed.connected} onSelect={setSelected} /> : filtered.length === 0 ? (
        <div className="market-state"><p>{loading ? '正在加载目录' : items.length > 0 ? '没有匹配的交易对' : '暂无交易对目录'}</p></div>
      ) : (
        <div className="table-scroll">
          <table className="quotes-table">
            <thead><tr>{batchMode && <th scope="col">选择</th>}<th scope="col">自选</th><th scope="col">交易对</th><th scope="col">最新价（USDT）</th><th scope="col">24h 涨跌</th><th scope="col">24h 成交额（USDT）</th><th scope="col">行情时间（北京）</th><th scope="col">状态</th></tr></thead>
            <tbody>{rows.map((item) => {
              const quote = feed.quotes.get(item.id);
              const change = quote ? Number(quote.change_24h) * 100 : undefined;
              const stale = quote && (!feed.connected || quote.quality === 'STALE');
              return (
                <tr key={item.id}>
                  {batchMode && <td><Checkbox aria-label={`选择 ${item.symbol}`} checked={checked.has(item.asset_id)} disabled={batchSaving || (!checked.has(item.asset_id) && checked.size >= batchLimit)} onChange={() => toggleBatchRow(item)} /></td>}
                  <td><Button type="text" aria-label={`${item.watched ? '取消' : '加入'}自选 ${item.symbol}`} aria-pressed={item.watched} disabled={batchMode || pending !== null} loading={pending === item.asset_id} onClick={() => void toggle(item)}>{item.watched ? '★' : '☆'}</Button></td>
                  <th scope="row"><button className="instrument-link" onClick={() => setSelected(item)}>{item.symbol}</button></th>
                  <td>{quote?.last ?? '—'}</td>
                  <td className={change === undefined || change === 0 ? '' : change > 0 ? 'rise' : 'fall'}>{change === undefined ? '—' : `${change > 0 ? '+' : ''}${change.toFixed(2)}%`}</td>
                  <td title={quote?.quote_volume}>{quote ? compact.format(Number(quote.quote_volume)) : '—'}</td>
                  <td>{quote ? clock.format(quote.observed_at) : '—'}</td>
                  <td>{tradingText[item.status] ?? item.status}{stale ? ' · 已过期' : !quote ? ' · 无行情' : ''}</td>
                </tr>
              );
            })}</tbody>
          </table>
        </div>
      )}
      {view === 'quotes' && <div className="table-footer">
        <span>{filtered.length} 个交易对</span>
        {maxPage > 0 && <div><Button disabled={currentPage === 0} onClick={() => setPage(currentPage - 1)}>上一页</Button><span>{currentPage + 1} / {maxPage + 1}</span><Button disabled={currentPage === maxPage} onClick={() => setPage(currentPage + 1)}>下一页</Button></div>}
      </div>}
      {selected && <Suspense fallback={<div className="market-state">正在加载行情详情</div>}>
        <InstrumentDetail key={selected.id} item={selected} kind={kind} onClose={() => setSelected(null)} />
      </Suspense>}
    </>
  );
}
