import { ChartNoAxesColumn, ChartPie } from 'lucide-react';
import type { ReactNode } from 'react';
import type { Instrument, Quote } from '../../shared/api/market';

const compact = new Intl.NumberFormat('zh-CN', { notation: 'compact', maximumFractionDigits: 2 });
const time = new Intl.DateTimeFormat('zh-CN', { timeStyle: 'medium', timeZone: 'Asia/Shanghai' });

interface MarketOverviewProps {
  items: Instrument[];
  quotes: Map<string, Quote>;
  connected: boolean;
  onSelect: (item: Instrument) => void;
  children: ReactNode;
}

export function MarketOverview({ items, quotes, connected, onSelect, children }: MarketOverviewProps) {
  const trading = items.filter((item) => item.status === 'TRADING');
  const fresh = trading.flatMap((item) => {
    const quote = quotes.get(item.id);
    if (!connected || quote?.quality !== 'OK') return [];
    const change = Number(quote.change_24h);
    const volume = Number(quote.quote_volume);
    if (!Number.isFinite(change) || !Number.isFinite(volume)) return [];
    return [{ item, change, volume, observed: quote.observed_at }];
  });
  const rising = fresh.filter((row) => row.change > 0).length;
  const falling = fresh.filter((row) => row.change < 0).length;
  const flat = fresh.length - rising - falling;
  const latest = fresh.reduce((stamp, row) => Math.max(stamp, row.observed), 0);
  const leaders = fresh.sort((a, b) => b.volume - a.volume || a.item.symbol.localeCompare(b.item.symbol)).slice(0, 5);

  return <aside className="market-overview" aria-label="市场概览" id="market-overview" tabIndex={-1}>
    <section className="panel distribution">
      <header className="panel-heading"><h2><ChartPie />24h 涨跌分布</h2>
        {latest > 0 && <time title="最新报价 · 北京时间">{time.format(latest)}</time>}
      </header>
      {fresh.length ? <>
        <dl className="distribution-stats">
          <div><dt>上涨</dt><dd className="rise">{rising}</dd></div>
          <div><dt>持平</dt><dd>{flat}</dd></div>
          <div><dt>下跌</dt><dd className="fall">{falling}</dd></div>
        </dl>
        <div className="direction-bar" aria-hidden="true">
          <span style={{ flex: rising }} /><span style={{ flex: flat }} /><span style={{ flex: falling }} />
        </div>
        <p className="overview-note">有效报价 {fresh.length} / {trading.length} · 未知 {trading.length - fresh.length}</p>
      </> : <p className="anomaly-summary-status">{connected ? '等待有效报价' : '行情连接恢复中'}</p>}
    </section>
    {children}
    {leaders.length > 0 && <section className="panel leaders">
      <header className="panel-heading"><h2><ChartNoAxesColumn />24h 成交额排行</h2><span>USDT</span></header>
      <ol>{leaders.map(({ item, volume }) => <li key={item.id}>
        <button type="button" onClick={() => onSelect(item)}>
          <strong>{item.symbol}</strong><span>{compact.format(volume)}</span>
          <span className="volume-track" aria-hidden="true"><span style={{ width: leaders[0].volume ? (volume / leaders[0].volume * 100) + '%' : 0 }} /></span>
        </button>
      </li>)}</ol>
    </section>}
  </aside>;
}
