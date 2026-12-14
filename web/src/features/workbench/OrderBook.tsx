import { useEffect, useState } from 'react';
import { request, type Kind } from '../../shared/api/market';

type Band = { basis_points: number; covered: boolean; bid?: number; ask?: number; imbalance?: number; bid_drop_5m?: number };
type Book = { status: string; sequence?: number; observed_at?: number; continuous_since?: number; mid?: number; bid?: number; ask?: number; spread?: number; lowest_bid?: number; highest_ask?: number; bands?: Band[] };
type Ratio = { kind: string; value: string; observed_at: number };
type Contract = { spot: Book; perpetual: Book; basis?: number; oi_change_5m?: number; ratios: Ratio[]; ratio_disagreement?: number; spot_taker_balance?: number; perpetual_taker_balance?: number; flow_divergence?: boolean };

const ratios: Record<string, string> = { top_account: '大户账户多空比', top_position: '大户仓位多空比', global_account: '全体账户多空比' };
const quality: Record<string, string> = { OK: '已同步', WARMUP: '等待快照与增量同步', GAP: '序列中断，等待重建', STALE: '盘口过期', UNAVAILABLE: '该市场未配对' };
const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', timeStyle: 'medium' });
const display = new Intl.NumberFormat('zh-CN', { maximumSignificantDigits: 7 });
const format = (value: number | undefined) => value == null ? '—' : display.format(value);
const percent = (value: number | undefined) => value == null ? '—' : `${(value * 100).toFixed(3)}%`;

export function OrderBook({ instrumentID, kind }: { instrumentID: string; kind: Kind }) {
  const [view, setView] = useState<Contract>();
  const [receivedAt, setReceivedAt] = useState(0);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    const load = async () => {
      try {
        const response = await request<{ data: Contract }>(`/contract-analysis?instrument_id=${encodeURIComponent(instrumentID)}`, { signal: AbortSignal.any([AbortSignal.timeout(4000), controller.signal]) });
        if (!controller.signal.aborted) { setView(response.data); setReceivedAt(Date.now()); setFailed(false); }
      } catch { if (!controller.signal.aborted) setFailed(true); }
      finally { if (!controller.signal.aborted) timer = window.setTimeout(() => void load(), 3000); }
    };
    void load();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [instrumentID]);
  const book = kind === 'SPOT' ? view?.spot : view?.perpetual;
  const ready = book?.status === 'OK' && !failed;
  return <section className="trade-flow" aria-label="盘口与合约联动">
    <h3>盘口与合约联动</h3>
    <p className="detail-note">{failed ? '读取盘口失败' : quality[book?.status ?? 'WARMUP']}{ready && book?.observed_at ? ` · 北京时间 ${clock.format(book.observed_at)} · 序列 ${book.sequence}` : ''}</p>
    {ready && <>
      <dl className="metadata indicator-values"><div><dt>最优买价</dt><dd>{format(book.bid)}</dd></div><div><dt>最优卖价</dt><dd>{format(book.ask)}</dd></div><div><dt>相对价差</dt><dd>{percent(book.spread)}</dd></div><div><dt>连续同步起点</dt><dd>{book.continuous_since ? clock.format(book.continuous_since) : '—'}</dd></div></dl>
      <div className="table-scroll"><table className="quotes-table compact-depth">
        <thead><tr><th>价格范围</th><th>买盘额</th><th>卖盘额</th><th>买卖失衡</th><th>买盘相对 5 分钟</th></tr></thead>
        <tbody>{book.bands?.map((band) => <tr key={band.basis_points}><th scope="row">±{band.basis_points / 100}%</th>{band.covered ? <><td>{format(band.bid)}</td><td>{format(band.ask)}</td><td>{percent(band.imbalance)}</td><td>{percent(band.bid_drop_5m)}</td></> : <td colSpan={4}>快照未覆盖</td>}</tr>)}</tbody>
      </table></div>
    </>}
    <dl className="metadata indicator-values">
      <div><dt>永续基差</dt><dd>{percent(failed ? undefined : view?.basis)}</dd></div><div><dt>5 分钟 OI 数量变化</dt><dd>{percent(view?.oi_change_5m)}</dd></div>
      <div><dt>现货主动成交偏向</dt><dd>{percent(view?.spot_taker_balance)}</dd></div><div><dt>永续主动成交偏向</dt><dd>{percent(view?.perpetual_taker_balance)}</dd></div>
      <div><dt>账户比对数差</dt><dd>{format(view?.ratio_disagreement)}</dd></div>
      {view?.ratios.map((row) => <div key={row.kind}><dt>{ratios[row.kind]}</dt><dd title={clock.format(row.observed_at)}>{row.value}{receivedAt - row.observed_at > 900000 ? ' · 已过期' : ''}</dd></div>)}
    </dl>
    {view?.flow_divergence && <p className="detail-note">同一成交窗口内，现货与永续的主动成交方向背离</p>}
  </section>;
}
