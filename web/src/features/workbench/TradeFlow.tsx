import { Segmented } from 'antd';
import { useEffect, useState } from 'react';
import { request } from '../../shared/api/market';

type TradeWindow = {
  status: string; expected: number; complete: number; buy?: string; sell?: string; net?: string;
  buy_share?: number; large_share?: number; large_net?: string; small_net?: string; diverges: boolean;
  profile_status: string; bin_width?: string; vwap?: number; poc?: number; w70?: number;
  va70?: { low: number; high: number; coverage: number }; va90?: { low: number; high: number; coverage: number };
  bins?: { index: number; amount: string }[];
};
type Result = { data: TradeWindow; session_cvd: string | null };
const format = new Intl.NumberFormat('zh-CN', { maximumSignificantDigits: 7 });
const measure = (value: string | number | undefined | null) => value == null ? '—' : format.format(Number(value));
const percent = (value: number | undefined) => value == null ? '—' : `${(value * 100).toFixed(2)}%`;

export function TradeFlow({ instrumentID }: { instrumentID: string }) {
  const [span, setSpan] = useState<'1h' | '4h' | '24h'>('1h');
  const [result, setResult] = useState<Result>();
  const [failure, setFailure] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    const read = () => void request<Result>(`/trade-flow?instrument_id=${encodeURIComponent(instrumentID)}&window=${span}`, {
      signal: AbortSignal.any([controller.signal, AbortSignal.timeout(7000)]),
    }).then((response) => { if (!controller.signal.aborted) { setResult(response); setFailure(false); } }, () => { if (!controller.signal.aborted) setFailure(true); });
    read();
    const timer = window.setInterval(read, 60000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [instrumentID, span]);

  const data = result?.data;
  const bins = data?.bins ?? [];
  const topBins = [...bins].sort((left, right) => Number(right.amount) - Number(left.amount)).slice(0, 10).sort((left, right) => right.index - left.index);
  const maximum = Math.max(1e-30, ...topBins.map((bin) => Number(bin.amount)));
  return <section className="trade-flow" aria-label="主动成交与价格分布">
    <div className="detail-toolbar"><h3>主动成交与价格分布</h3><Segmented<'1h' | '4h' | '24h'> options={['1h', '4h', '24h']} value={span} onChange={(value) => { if (value !== span) { setResult(undefined); setSpan(value); } }} /></div>
    {failure && <p className="detail-error" role="alert">暂时无法读取成交汇总</p>}
    <p className="detail-note">Binance 聚合成交 · {data ? `${data.complete} / ${data.expected} 个分钟桶连续可用` : '正在读取'}{data?.status === 'GAP' ? ' · L3 及以上采集，完整窗口就绪后计算汇总' : ''}</p>
    <dl className="metadata indicator-values">
      <div><dt>主动买入额</dt><dd>{measure(data?.buy)}</dd></div><div><dt>主动卖出额</dt><dd>{measure(data?.sell)}</dd></div>
      <div><dt>窗口净额</dt><dd>{measure(data?.net)}</dd></div><div><dt>日内 CVD（UTC）</dt><dd>{measure(result?.session_cvd)}</dd></div>
      <div><dt>主动买入占比</dt><dd>{percent(data?.buy_share)}</dd></div><div><dt>大额占比</dt><dd>{percent(data?.large_share)}</dd></div>
      <div><dt>大额净额</dt><dd>{measure(data?.large_net)}</dd></div><div><dt>小额净额</dt><dd>{measure(data?.small_net)}</dd></div>
    </dl>
    {data?.diverges && <p className="detail-note">大额与小额主动成交方向相反</p>}
    {data?.status === 'OK' && data.large_share == null && <p className="detail-note">大单阈值等待 24 小时完整历史和尾部样本</p>}
    {data?.profile_status === 'OK' && <>
      <dl className="metadata indicator-values">
        <div><dt>VWAP</dt><dd>{measure(data.vwap)}</dd></div><div><dt>POC</dt><dd>{measure(data.poc)}</dd></div>
        <div><dt>VA70</dt><dd>{measure(data.va70?.low)}–{measure(data.va70?.high)}</dd></div>
        <div><dt>VA90</dt><dd>{measure(data.va90?.low)}–{measure(data.va90?.high)}</dd></div><div><dt>W70</dt><dd>{percent(data.w70)}</dd></div>
      </dl>
      <p className="detail-note">成交量最大的 {topBins.length} 个价格箱</p>
      <ul className="trade-bins">{topBins.map((bin) => <li key={bin.index}><span>{measure(bin.index * Number(data.bin_width))}</span><meter min={0} max={maximum} value={Number(bin.amount)} aria-label="箱内基础资产成交量" /><span>{measure(bin.amount)}</span></li>)}</ul>
    </>}
  </section>;
}
