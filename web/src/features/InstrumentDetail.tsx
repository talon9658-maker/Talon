import { Button } from '@/components/ui/button';
import { Tabs } from 'radix-ui';
import { Segmented } from '@/components/ui/segmented';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Switch } from '@/components/ui/switch';
import { useEffect, useRef, useState } from 'react';
import {
  CandlestickSeries, ColorType, createChart, HistogramSeries, LineSeries, type UTCTimestamp,
} from 'lightweight-charts';
import { barWindow, derivatives, intervalMs, monitorPool, setMonitor, type Bar, type ChartInstrument, type Feature, type Interval, type Kind, type Monitor } from '../../shared/api/market';
import { TradeFlow } from './TradeFlow';
import { NewsHeatPanel } from './NewsHeatPanel';
import { SectorTagsEditor } from './SectorTagsEditor';
import { OrderBook } from './OrderBook';

const barIntervals: Interval[] = ['1m', '5m', '15m', '1h', '4h', '1d'];
const beijingDate = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
const displayNumber = new Intl.NumberFormat('zh-CN', { maximumSignificantDigits: 8 });
const timestamp = (millis: number) => Math.floor(millis / 1000) as UTCTimestamp;

type History = { bars: Bar[]; features: Feature[]; missing: number; at: number };

export default function InstrumentDetail({ item, kind, onClose, historical }: { item: ChartInstrument; kind: Kind; onClose: () => void; historical?: { asOf: number; observedAt: number; compareLatest?: boolean } }) {
  const [interval, setInterval] = useState<Interval>('1m');
  const [history, setHistory] = useState<History>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [showAverages, setShowAverages] = useState(true);
  const [reload, setReload] = useState({ number: 0, backfill: false });
  const [contract, setContract] = useState<Awaited<ReturnType<typeof derivatives>>>();
  const [contractError, setContractError] = useState('');
  const [allocation, setAllocation] = useState<Monitor | null>();
  const [monitorError, setMonitorError] = useState('');
  const [savingMonitor, setSavingMonitor] = useState(false);
  const [compareLatest, setCompareLatest] = useState(false);
  const mount = useRef<HTMLDivElement>(null);
  const returnFocus = useRef(document.activeElement);

  useEffect(() => {
    if (historical) return;
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]);
    void monitorPool(signal).then(
      (result) => { if (!controller.signal.aborted) setAllocation(result.data.find((entry) => entry.asset_id === item.asset_id) ?? null); },
      () => { if (!controller.signal.aborted) setMonitorError('读取监控池失败'); },
    );
    return () => controller.abort();
  }, [item.asset_id, historical]);

  async function changeMonitor(level: number) {
    setMonitorError('');
    setSavingMonitor(true);
    try {
      await setMonitor(item, level);
      const result = await monitorPool(AbortSignal.timeout(5000));
      setAllocation(result.data.find((entry) => entry.asset_id === item.asset_id) ?? null);
    } catch (failure) {
      setMonitorError(failure instanceof Error ? failure.message : '保存监控等级失败');
    } finally { setSavingMonitor(false); }
  }

  useEffect(() => {
    if (historical || kind !== 'USDT_PERP') return;
    const controller = new AbortController();
    const read = () => {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]);
      void derivatives(item, signal).then(
        (result) => { if (!controller.signal.aborted) { setContract(result); setContractError(''); } },
        () => { if (!controller.signal.aborted) setContractError('读取合约采样失败'); },
      );
    };
    read();
    const timer = window.setInterval(read, 30000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [item, kind, historical]);

  useEffect(() => {
    const controller = new AbortController();
    const step = intervalMs[interval];
    const anchor = historical?.observedAt ?? Date.now();
    const to = Math.floor(anchor / step) * step + (historical?.compareLatest ? 0 : step);
    const from = Math.max(step, to - 120 * step);
    const asOf = compareLatest ? undefined : historical?.asOf;
    const read = async (backfill: boolean) => {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(14000)]);
      try {
        if (backfill && !historical) await barWindow<Bar>('bars/backfill', item, interval, from, to, signal);
        const [bars, features] = await Promise.all([
          barWindow<Bar>('bars', item, interval, from, to, signal, asOf),
          barWindow<Feature>('features', item, interval, from, to, signal, asOf),
        ]);
        if (controller.signal.aborted) return;
        setHistory({ bars: bars.data, features: features.data, missing: bars.gaps.reduce((total, gap) => total + (gap.to - gap.from) / step, 0), at: bars.as_of });
        setError('');
      } catch (failure) {
        if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : '历史行情读取失败');
      } finally {
        if (!controller.signal.aborted) setBusy(false);
      }
    };
    void read(reload.backfill);
    return () => controller.abort();
  }, [item, interval, reload, historical, compareLatest]);

  useEffect(() => {
    if (!mount.current || !history?.bars.length) return;
    const chart = createChart(mount.current, {
      height: 350, autoSize: true,
      layout: { background: { type: ColorType.Solid, color: '#0b0e11' }, textColor: '#a6b0bf', attributionLogo: true },
      grid: { vertLines: { color: '#1c242e' }, horzLines: { color: '#1c242e' } },
      localization: { timeFormatter: (time: number) => beijingDate.format(time * 1000) },
      timeScale: { timeVisible: true, secondsVisible: false, tickMarkFormatter: (time: number) => beijingDate.format(time * 1000) },
    });
    const candle = chart.addSeries(CandlestickSeries, { upColor: '#0ecb81', downColor: '#f6465d', borderVisible: false, wickUpColor: '#0ecb81', wickDownColor: '#f6465d' });
    const step = intervalMs[interval];
    const candles: Parameters<typeof candle.setData>[0] = [];
    for (const bar of history.bars) {
      const previous = candles.at(-1);
      if (previous && bar.open_at - Number(previous.time) * 1000 > step) {
        const left = Number(previous.time) * 1000 + step;
        for (let missing = left; missing < bar.open_at; missing += step) candles.push({ time: timestamp(missing) });
      }
      candles.push({ time: timestamp(bar.open_at), open: Number(bar.open), high: Number(bar.high), low: Number(bar.low), close: Number(bar.close), ...(bar.closed ? {} : { color: '#8290a1', wickColor: '#8290a1' }) });
    }
    candle.setData(candles);
    const volume = chart.addSeries(HistogramSeries, { priceScaleId: 'volume', priceFormat: { type: 'volume' }, lastValueVisible: false, priceLineVisible: false });
    volume.priceScale().applyOptions({ scaleMargins: { top: 0.82, bottom: 0 } });
    volume.setData(history.bars.map((bar) => ({ time: timestamp(bar.open_at), value: Number(bar.quote_volume), color: bar.closed ? '#375578' : '#4d5868' })));
    if (showAverages) {
      for (const [key, color] of [['ma20', '#f0b90b'], ['ema20', '#5aa5ff']] as const) {
        const series = chart.addSeries(LineSeries, { color, lineWidth: 1, priceLineVisible: false, lastValueVisible: false });
        const values = new Map(history.features.map((row) => [row.open_at, row[key]]));
        series.setData(candles.map(({ time }) => {
          const value = values.get(Number(time) * 1000);
          return value == null ? { time } : { time, value };
        }));
      }
    }
    chart.timeScale().fitContent();
    return () => chart.remove();
  }, [history, interval, showAverages]);

  const last = history?.features.at(-1);
  const lastBar = history?.bars.at(-1);
  const number = (value: number | null | undefined) => value == null ? '—' : displayNumber.format(value);
  const sample = contract?.data[0];

  return <Sheet open onOpenChange={(open) => { if (!open) onClose(); }}>
    <SheetContent side="right" className="instrument-sheet" aria-describedby={undefined} onCloseAutoFocus={(event) => {
      if (returnFocus.current instanceof HTMLElement && returnFocus.current.isConnected) {
        event.preventDefault();
        returnFocus.current.focus();
      }
    }}>
    <SheetHeader><SheetTitle>{`${item.symbol} · ${kind === 'SPOT' ? '现货' : 'USDT 永续'}${historical ? ' · 历史切片' : ''}`}</SheetTitle></SheetHeader>
    <div className="instrument-sheet-body">
    {historical && <p className="detail-note">事件观测：北京时间 {beijingDate.format(historical.observedAt)} · {compareLatest ? '显示同一区间的当前缓存版本' : `显示 ${beijingDate.format(historical.asOf)} 前已可用的闭合行情`}</p>}
    {!historical && <div className="detail-toolbar">
      <Select value={String(allocation?.manual_level || 1)} disabled={savingMonitor || allocation === undefined} onValueChange={(level) => void changeMonitor(Number(level))}>
        <SelectTrigger aria-label="人工监控等级" aria-busy={savingMonitor}><SelectValue /></SelectTrigger>
        <SelectContent position="popper">
          <SelectItem value="1">自动分配</SelectItem>
          {[2, 3, 4].map((level) => <SelectItem key={level} value={String(level)}>固定 L{level}</SelectItem>)}
        </SelectContent>
      </Select>
      {allocation !== undefined && <span className="detail-note">监控池分配 L{allocation?.assigned ?? 1}{allocation && allocation.assigned < allocation.requested ? ` · L${allocation.requested} 等待容量` : ''}{allocation?.sources.includes('news') ? ' · 新闻临时申请' : ''}</span>}
      {monitorError && <span role="alert" className="detail-error">{monitorError}</span>}
    </div>}
    <div className="detail-toolbar">
      <Segmented<Interval> label="K 线周期" value={interval} options={barIntervals} onChange={(value) => {
        setHistory(undefined); setError(''); setBusy(false); setInterval(value); setReload((current) => ({ number: current.number + 1, backfill: false }));
      }} />
      {!historical && <Button disabled={busy} aria-busy={busy} onClick={() => { setBusy(true); setReload((current) => ({ number: current.number + 1, backfill: true })); }}>{busy ? '正在补采…' : '补采区间'}</Button>}
      <Button disabled={busy} onClick={() => setReload((current) => ({ number: current.number + 1, backfill: false }))}>刷新缓存</Button>
      {historical?.compareLatest && <Button onClick={() => { setHistory(undefined); setError(''); setCompareLatest((value) => !value); }}>{compareLatest ? '返回触发时版本' : '对比当前缓存'}</Button>}
    </div>
    {error && <p role="alert" className="detail-error">{error}</p>}
    {!history?.bars.length && !error && <p className="detail-empty">{history ? '这个区间还没有已缓存的 K 线。' : '正在读取历史行情。'}</p>}
    <div ref={mount} aria-label="K 线与成交额" />
    {!!history?.bars.length && <p className="detail-note">TradingView Lightweight Charts™ · Copyright © 2025 <a href="https://www.tradingview.com/" target="_blank" rel="noreferrer">TradingView, Inc.</a></p>}
    {history && <>
      <p className="detail-note">{history.bars.length} 根 K 线 · {history.missing} 根闭合桶缺失 · 北京时间 {beijingDate.format(history.at)}{lastBar && !lastBar.closed ? ' · 灰色 K 线未收盘' : ''}</p>
      <label className="indicator-switch"><Switch checked={showAverages} onCheckedChange={setShowAverages} size="sm" /> MA20 / EMA20</label>
      <dl className="metadata indicator-values">
        <div><dt>MA20</dt><dd>{number(last?.ma20)}</dd></div><div><dt>EMA20</dt><dd>{number(last?.ema20)}</dd></div>
        <div><dt>RSI14</dt><dd>{number(last?.rsi14)}</dd></div><div><dt>MACD</dt><dd>{number(last?.macd_hist)}</dd></div>
        <div><dt>成交额倍数</dt><dd>{number(last?.volume_ratio20)}</dd></div>
      </dl>
    </>}
    {historical ? <NewsHeatPanel assetID={item.asset_id} asOf={historical.asOf} /> :
    <Tabs.Root defaultValue="flow" className="instrument-analysis">
      <Tabs.List className="desk-tabs" aria-label="交易对分析">
        <Tabs.Trigger value="flow">成交</Tabs.Trigger>
        <Tabs.Trigger value="depth">盘口</Tabs.Trigger>
        {kind === 'USDT_PERP' && <Tabs.Trigger value="contract">合约</Tabs.Trigger>}
        <Tabs.Trigger value="news">新闻与板块</Tabs.Trigger>
      </Tabs.List>
      <Tabs.Content value="flow"><TradeFlow instrumentID={item.id} /></Tabs.Content>
      <Tabs.Content value="depth"><OrderBook instrumentID={item.id} kind={kind} /></Tabs.Content>
      <Tabs.Content value="news" forceMount>
        <NewsHeatPanel assetID={item.asset_id} />
        <SectorTagsEditor assetID={item.asset_id} />
      </Tabs.Content>
      {kind === 'USDT_PERP' && <Tabs.Content value="contract">
      <h3>永续合约采样</h3>
      <p className="detail-note">{contractError || (contract?.quality === 'OK' ? '样本新鲜' : contract?.quality === 'STALE' ? '样本已过期' : '等待样本，自选交易对优先采集。')}</p>
      <dl className="metadata indicator-values">
        <div><dt>持仓量（来源数量）</dt><dd>{sample?.open_interest ?? '—'}</dd></div>
        <div><dt>资金费率</dt><dd>{sample ? `${(Number(sample.funding_rate) * 100).toFixed(4)}%` : '—'}</dd></div>
        <div><dt>计划结算时间（北京）</dt><dd>{sample ? beijingDate.format(sample.next_funding_at) : '—'}</dd></div>
      </dl>
      </Tabs.Content>}
    </Tabs.Root>}
    </div>
    </SheetContent>
  </Sheet>;
}
