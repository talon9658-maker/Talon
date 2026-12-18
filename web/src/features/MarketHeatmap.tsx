import { Checkbox } from '@/components/ui/checkbox';
import { useState } from 'react';
import type { Instrument, Quote } from '../../shared/api/market';

const volume = new Intl.NumberFormat('zh-CN', { notation: 'compact', maximumFractionDigits: 2 });

export function MarketHeatmap({ items, quotes, connected, onSelect }: {
  items: Instrument[]; quotes: Map<string, Quote>; connected: boolean; onSelect: (item: Instrument) => void;
}) {
  const [includeStale, setIncludeStale] = useState(false);
  const tiles = items.flatMap((item) => {
    if (item.status !== 'TRADING') return [];
    const quote = quotes.get(item.id);
    if (!quote) return [];
    const fresh = connected && quote.quality === 'OK';
    if (!fresh && !includeStale) return [];
    const percent = Number(quote.change_24h) * 100;
    const turnover = Number(quote.quote_volume);
    if (!Number.isFinite(percent) || !Number.isFinite(turnover)) return [];
    return [{ item, percent, turnover, fresh }];
  }).sort((left, right) => right.turnover - left.turnover || left.item.symbol.localeCompare(right.item.symbol));

  return <section className="heatmap" aria-labelledby="heatmap-heading">
    <div className="market-toolbar">
      <h3 id="heatmap-heading">24h 涨跌热力图</h3>
      <label className="inline-control"><Checkbox checked={includeStale} onCheckedChange={(checked) => setIncludeStale(checked === true)} />包含过期行情</label>
      <span className="source-status">显示按成交额排序的前 {Math.min(48, tiles.length)} 项，共 {tiles.length} 项可用</span>
    </div>
    {tiles.length === 0 && <p className="detail-empty">{connected ? '暂无符合条件的行情' : '等待实时连接'}</p>}
    <div className="heatmap-grid">{tiles.slice(0, 48).map(({ item, percent, turnover, fresh }) => {
      const change = `${percent > 0 ? '+' : ''}${percent.toFixed(2)}%`;
      const intensity = Math.min(Math.abs(percent) / 12, 1);
      const color = !fresh ? '#252f3a' : percent > 0 ? `rgba(15, 146, 96, ${0.20 + intensity * 0.60})`
        : percent < 0 ? `rgba(207, 54, 77, ${0.20 + intensity * 0.60})` : '#253440';
      return <button key={item.id} style={{ backgroundColor: color }} onClick={() => onSelect(item)}
        title={`${item.symbol} · ${change} · ${volume.format(turnover)} USDT${fresh ? '' : ' · 已过期'}`}>
        <strong>{item.symbol}</strong><span>{change}{fresh ? '' : ' · 已过期'}</span><small>{volume.format(turnover)} USDT</small>
      </button>;
    })}</div>
  </section>;
}
