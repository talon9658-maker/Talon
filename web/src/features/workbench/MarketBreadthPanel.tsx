import { useEffect, useState } from 'react';
import { request, type Kind } from '../../shared/api/market';

type Sample = { version: number; observed_at: number; available_at: number; window_at: number; status: string; universe: number; eligible: number; up: number; down: number };
type Report = Sample & { direction: 'up' | 'down'; examples: { asset_id: string; symbol: string; market: Kind; change: number }[] };
type Breadth = { state: string; latest: Sample | null; data: Report[] };

const status: Record<string, string> = { ready: '当前扫描覆盖达标', coverage_insufficient: '扫描覆盖不足，不判断全市场异动', sources_unavailable: '现货或永续来源未就绪，不判断全市场异动', warming_up: '等待首次完整扫描', stale: '最新扫描已过期，不判断当前异动' };
const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'medium' });
const percent = (count: number, base: number) => base > 0 ? `${(count / base * 100).toFixed(1)}%` : '—';

export function MarketBreadthPanel() {
  const [result, setResult] = useState<Breadth>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    const read = () => void request<Breadth>('/market-breadth', { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) }).then(
      (value) => { if (!controller.signal.aborted) { setResult(value); setFailed(false); } },
      () => { if (!controller.signal.aborted) setFailed(true); },
    );
    read();
    const timer = window.setInterval(read, 30000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, []);
  const latest = result?.latest;
  return <section aria-label="全市场同向异动" className="news-context">
    <h3>全市场同向异动</h3>
    <p role="status">{failed ? '市场摘要读取失败' : result ? status[result.state] ?? '市场覆盖不可用' : '正在读取市场扫描'}{latest && ` · ${result?.state === 'ready' && !failed ? '有效' : '最近记录'} ${latest.eligible}/${latest.universe} 个资产（${percent(latest.eligible, latest.universe)}） · ${clock.format(latest.observed_at)}`}</p>
    <p className="detail-note">范围为 Binance 交易中的 USDT 现货及永续。每资产只计一次、现货优先；双源就绪、至少 20 个有效资产且覆盖不低于 80% 才判断。最近 5 分钟已触发且仍越过同向 ±5% 阈值的资产须占有效样本至少 30%。</p>
    {!!result?.data.length && <details><summary>历史同向摘要（{result.data.length} 条）</summary>
      <ul>{result.data.map((item) => {
        const affected = item.direction === 'up' ? item.up : item.down;
        return <li key={`${item.window_at}:${item.direction}`}>
          <strong>{item.direction === 'up' ? '同向上涨' : '同向下跌'}</strong> · {affected}/{item.eligible} 个有效资产（{percent(affected, item.eligible)}） · 覆盖 {item.eligible}/{item.universe} · {clock.format(item.observed_at)}
          <p className="detail-note">代表样本：{item.examples.map((example) => `${example.symbol} ${example.market === 'SPOT' ? '现货' : '永续'} ${(example.change * 100).toFixed(2)}%`).join('、')}</p>
        </li>;
      })}</ul>
    </details>}
  </section>;
}
