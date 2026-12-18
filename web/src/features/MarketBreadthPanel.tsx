import { useEffect, useState } from 'react';
import { request, type Kind } from '../../shared/api/market';

type Example = { asset_id: string; symbol: string; market: Kind; change: number };
type Sector = { tag: string; observed_at: number; status: string; universe: number; eligible: number; up: number; down: number; median_return: number | null; btc_spread: number | null; volume_change: number | null; volume_members: number; volume_end: number };
type Sample = { version: number; observed_at: number; available_at: number; window_at: number; status: string; universe: number; eligible: number; up: number; down: number; sectors?: Sector[] };
type Report = Sample & { direction: 'up' | 'down'; examples: Example[] };
type SectorReport = Sector & { direction: 'up' | 'down'; examples: Example[] };
type Breadth = { state: string; latest: Sample | null; data: Report[]; sector_reports?: SectorReport[] };

const status: Record<string, string> = { ready: '当前扫描覆盖达标', coverage_insufficient: '扫描覆盖不足，不判断全市场异动', sources_unavailable: '现货或永续来源未就绪，不判断全市场异动', warming_up: '等待首次完整扫描', stale: '最新扫描已过期，不判断当前异动' };
const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'medium' });
const percent = (count: number, base: number) => base > 0 ? `${(count / base * 100).toFixed(1)}%` : '—';
const ratio = (value: number | null) => value == null ? '—' : `${(value * 100).toFixed(2)}%`;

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
  const sectors = latest?.sectors ?? [];
  const current = !failed && (result?.state === 'ready' || result?.state === 'coverage_insufficient');
  return <section aria-label="全市场同向异动" className="news-context">
    <h3>全市场同向异动</h3>
    <p role="status">{failed ? '市场摘要读取失败' : result ? status[result.state] ?? '市场覆盖不可用' : '正在读取市场扫描'}{latest && ` · ${result?.state === 'ready' && !failed ? '有效' : '最近记录'} ${latest.eligible}/${latest.universe} 个资产（${percent(latest.eligible, latest.universe)}） · ${clock.format(latest.observed_at)}`}</p>
    <details><summary>扫描范围与判定条件</summary><p className="detail-note">范围为 Binance 交易中的 USDT 现货及永续。每资产只计一次、现货优先；双源就绪、至少 20 个有效资产且覆盖不低于 80% 才判断。最近 5 分钟已触发且仍越过同向 ±5% 阈值的资产须占有效样本至少 30%。</p></details>
    {!!result?.data.length && <details><summary>历史同向摘要（{result.data.length} 条）</summary>
      <ul>{result.data.map((item) => {
        const affected = item.direction === 'up' ? item.up : item.down;
        return <li key={`${item.window_at}:${item.direction}`}>
          <strong>{item.direction === 'up' ? '同向上涨' : '同向下跌'}</strong> · {affected}/{item.eligible} 个有效资产（{percent(affected, item.eligible)}） · 覆盖 {item.eligible}/{item.universe} · {clock.format(item.observed_at)}
          <p className="detail-note">代表样本：{item.examples.map((example) => `${example.symbol} ${example.market === 'SPOT' ? '现货' : '永续'} ${(example.change * 100).toFixed(2)}%`).join('、')}</p>
        </li>;
      })}</ul>
    </details>}
    <details><summary>板块异动排行</summary>
      <p className="detail-note">按已确认的最高同向占比排序。每板块至少 3 个有效资产且覆盖达 80%，不足不排名。数据不代表因果；同一资产可属于多个板块。</p>
      {!current && <p role="status">{result && !failed ? '实时来源或本次扫描不可用，不显示当前排名。' : '当前排行不可用。'}</p>}
      {current && !sectors.length && <p>暂无有效板块标签。可在交易对详情「维护板块标签」。</p>}
      {current && !!sectors.length && <div className="table-scroll"><table className="quotes-table">
        <thead><tr><th scope="col">板块</th><th scope="col">覆盖</th><th scope="col">涨 / 跌异动</th><th scope="col">5 分钟收益中位数</th><th scope="col">较 BTC 现货</th><th scope="col">闭合成交额变化</th></tr></thead>
        <tbody>{sectors.map((row) => <tr key={row.tag}>
          <th scope="row">{row.tag}{row.status !== 'ready' && ' · 未排名'}</th><td>{row.eligible}/{row.universe}</td>
          <td>{row.status === 'ready' ? `${row.up} / ${row.down}` : '—'}</td><td>{ratio(row.median_return)}</td><td>{ratio(row.btc_spread)}</td>
          <td>{ratio(row.volume_change)} · {row.volume_members}/{row.universe}{row.volume_change !== null && <span> · 截至 {clock.format(row.volume_end)}</span>}</td>
        </tr>)}</tbody>
      </table></div>}
      {!!result?.sector_reports?.length && <details><summary>历史板块摘要（{result.sector_reports.length} 条）</summary><ul>
        {result.sector_reports.map((report) => <li key={`${report.observed_at}:${report.tag}:${report.direction}`}>
          <strong>{report.tag} · {report.direction === 'up' ? '同向上涨' : '同向下跌'}</strong> · {report.direction === 'up' ? report.up : report.down}/{report.eligible} · {clock.format(report.observed_at)}
          <p className="detail-note">代表样本：{report.examples.map((example) => `${example.symbol} ${ratio(example.change)}`).join('、')}</p>
        </li>)}
      </ul></details>}
    </details>
  </section>;
}
