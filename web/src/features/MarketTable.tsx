import { ListChecks, LoaderCircle, Search, Star, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Tabs } from 'radix-ui';
import { MarketOverview } from './MarketOverview';
import { lazy, Suspense, useEffect, useState, type ReactNode } from 'react';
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

interface MarketTableProps {
  kind: Kind;
  heatmap: boolean;
  batchSaving: boolean;
  onSavingChange: (saving: boolean) => void;
  children: ReactNode;
}

export function MarketTable({ kind, heatmap, batchSaving, onSavingChange, children }: MarketTableProps) {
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
  const [tradingOnly, setTradingOnly] = useState(true);
  const [notice, setNotice] = useState('');
  const [selected, setSelected] = useState<Instrument | null>(null);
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
    onSavingChange(true);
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
      onSavingChange(false);
    }
  }

  const search = query.trim().toLowerCase();
  const filtered = items.filter((item) => (heatmap || !tradingOnly || item.status === 'TRADING') &&
    (!watchedOnly || item.watched) && item.symbol.toLowerCase().includes(search));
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
    <div className="market-layout">
      <section className="panel market-panel" aria-label="市场行情">
        <header className="market-toolbar">
          <div className="market-search">
            <Search size={15} aria-hidden="true" />
            <Input type="search" aria-label="搜索交易对" placeholder="搜索交易对" value={query}
              onChange={(event) => { setQuery(event.target.value); setPage(0); }} />
            {query && <Button type="button" variant="ghost" size="icon-xs" aria-label="清除搜索"
              onClick={() => { setQuery(''); setPage(0); }}><X aria-hidden="true" /></Button>}
          </div>
          {!heatmap && <Select value={tradingOnly ? 'trading' : 'all'} onValueChange={(value) => { setTradingOnly(value === 'trading'); setPage(0); }}>
            <SelectTrigger aria-label="交易状态"><SelectValue /></SelectTrigger>
            <SelectContent position="popper">
              <SelectItem value="trading">交易中</SelectItem>
              <SelectItem value="all">全部状态</SelectItem>
            </SelectContent>
          </Select>}
          <Button variant={watchedOnly ? 'secondary' : 'ghost'} aria-pressed={watchedOnly}
            onClick={() => { setWatchedOnly(!watchedOnly); setPage(0); }}>
            <Star className={watchedOnly ? 'watch-star' : undefined} />自选
          </Button>
          {!heatmap && <Button variant={batchMode ? 'secondary' : 'ghost'} disabled={batchSaving || pending !== null}
            aria-pressed={batchMode} onClick={() => { setBatchMode(!batchMode); setChecked(new Map()); setNotice(''); }}>
            <ListChecks />{batchMode ? '退出批量' : '批量自选'}
          </Button>}
          <span className="source-status" role="status">Binance · {status}</span>
          <a className="overview-jump" href="#market-overview">市场概览 ↓</a>
        </header>
        {sourceError && <p className="table-error" role="status">{sourceError}</p>}
        {batchMode && !heatmap && <div className="market-toolbar" aria-label="批量自选操作">
          <span>已选 {checked.size} / {batchLimit} 个资产</span>
          <Button variant="outline" disabled={batchSaving || !thisPage.length || (!pageSelected && !pageFits)} onClick={() => setChecked((previous) => {
            const next = new Map(previous);
            for (const item of thisPage) { if (pageSelected) next.delete(item.asset_id); else next.set(item.asset_id, item); }
            return next;
          })}>{pageSelected ? '取消本页选择' : '选择本页'}</Button>
          <Button disabled={batchSaving || !checked.size} onClick={() => void commitBatch(true)}>加入所选自选</Button>
          <Button variant="outline" disabled={batchSaving || !checked.size} onClick={() => void commitBatch(false)}>移除所选自选</Button>
        </div>}
        {notice && <p className="table-notice" role="status">{notice}</p>}
        {error && <div className="table-error" role="alert">{error}</div>}
        {catalogError && <div className="table-error" role="alert">暂时无法刷新交易目录：{catalogError}</div>}
        <Tabs.Content value="heatmap">
          <MarketHeatmap items={filtered} quotes={feed.quotes} connected={feed.connected} onSelect={setSelected} />
        </Tabs.Content>
        <Tabs.Content value="quotes">
          {filtered.length === 0 ? (
            <div className="market-state"><p>{loading ? '正在加载目录' : catalogError ? '交易目录暂不可用' : items.length > 0 ? '没有匹配的交易对' : '暂无交易对目录'}</p>
              {items.length > 0 && <Button variant="link" onClick={() => { setPage(0); setQuery(''); setWatchedOnly(false); setTradingOnly(false); }}>重置筛选</Button>}
            </div>
          ) : (
            <div className="table-scroll" key={currentPage}>
              <table className="quotes-table market-quotes">
                <thead><tr>
                  <th scope="col">交易对</th><th scope="col">最新价 <small>USDT</small><span className="mobile-metric">更新 · 北京</span></th>
                  <th scope="col">24h 涨跌<span className="mobile-metric">成交额 USDT</span></th><th scope="col">24h 成交额 <small>USDT</small></th>
                  <th scope="col">更新时间 <small>北京</small></th>
                </tr></thead>
                <tbody>{rows.map((item) => {
                  const quote = feed.quotes.get(item.id);
                  const change = quote ? Number(quote.change_24h) * 100 : undefined;
                  const stale = quote && (!feed.connected || quote.quality === 'STALE');
                  const turnover = quote ? compact.format(Number(quote.quote_volume)) : '—';
                  const updatedAt = quote ? clock.format(quote.observed_at) : '—';
                  return (
                    <tr key={item.id} data-stale={stale}>
                      <th scope="row"><div className="instrument-cell">
                        {batchMode ? (
                          <Checkbox aria-label={`选择 ${item.symbol}`} checked={checked.has(item.asset_id)}
                            disabled={batchSaving || (!checked.has(item.asset_id) && checked.size >= batchLimit)}
                            onCheckedChange={() => toggleBatchRow(item)} />
                        ) : (
                          <Button type="button" variant="ghost" size="icon-sm" aria-label={`${item.watched ? '取消' : '加入'}自选 ${item.symbol}`}
                            aria-pressed={item.watched} disabled={pending !== null} aria-busy={pending === item.asset_id} onClick={() => void toggle(item)}>
                            {pending === item.asset_id ? <LoaderCircle aria-hidden="true" className="motion-safe:animate-spin" /> : <Star aria-hidden="true" className={item.watched ? 'watch-star' : undefined} />}
                          </Button>
                        )}
                        <div className="instrument-name">
                          <button className="instrument-link" onClick={() => setSelected(item)}>{item.symbol}</button>
                          <span className="quote-state">
                            {item.status !== 'TRADING' && <span>{tradingText[item.status] ?? item.status}</span>}
                            {stale ? <span className="attention">已过期</span> : !quote && <span>无行情</span>}
                          </span>
                        </div>
                      </div></th>
                      <td>{quote?.last ?? '—'}<span className="mobile-metric">{updatedAt}</span></td>
                      <td className={change === undefined || change === 0 ? '' : change > 0 ? 'rise' : 'fall'}>
                        {change === undefined ? '—' : `${change > 0 ? '+' : ''}${change.toFixed(2)}%`}
                        <span className="mobile-metric" title={quote?.quote_volume}>{turnover}</span>
                      </td>
                      <td title={quote?.quote_volume}>{turnover}</td>
                      <td>{updatedAt}</td>
                    </tr>
                  );
                })}</tbody>
              </table>
            </div>
          )}
          <div className="table-footer">
            <span>{filtered.length} 个交易对</span>
            {maxPage > 0 && <div><Button variant="outline" disabled={currentPage === 0} onClick={() => setPage(currentPage - 1)}>上一页</Button><span>{currentPage + 1} / {maxPage + 1}</span><Button variant="outline" disabled={currentPage === maxPage} onClick={() => setPage(currentPage + 1)}>下一页</Button></div>}
          </div>
        </Tabs.Content>
      </section>
      <MarketOverview items={items} quotes={feed.quotes} connected={feed.connected} onSelect={setSelected}>
        {children}
      </MarketOverview>
      {selected && <Suspense fallback={<div className="market-state">正在加载行情详情</div>}>
        <InstrumentDetail key={selected.id} item={selected} kind={kind} onClose={() => setSelected(null)} />
      </Suspense>}
    </div>
  );
}
