import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetTrigger } from '@/components/ui/sheet';
import { useEffect, useState } from 'react';
import { Segmented } from '@/components/ui/segmented';
import { request } from '../../shared/api/market';

type Score = { value: number | null; coverage: number; version: number; missing: string[]; factors: { key: string; score: number | null; weight: number }[] };
type Intensity = { value: number | null; winners: string[]; version: number; window_end: number; baseline_hours: number; minimum_samples: number; factors: { key: string; rank: number | null; current: number | null; samples: number; required: boolean }[] };
type Row = { symbol: string; instrument_id: string; funding_flow?: string; oi_change?: number; opportunity: Score; risk: Score; intensity: Intensity; intensity_market?: 'SPOT' | 'USDT_PERP'; news_impact_state: 'ready' | 'unreviewed' | 'coverage_insufficient'; behavior?: { m02: boolean | null; m07: boolean | null; reasons: string[] } };
type Radar = { data: Row[]; as_of: number; monitored: number; flow_coverage: number; oi_coverage: number; opportunity_coverage: number; risk_coverage: number; intensity_coverage: number };
type Ranking = 'flow' | 'oi' | 'opportunity' | 'risk' | 'intensity';
const factorNames: Record<string, string> = { price_position: '价格位置', large_flow: '大额净额分位', concentration: '价格集中分位', oi_percentile: '持仓量变化分位', positive_news: '确认正面情报', large_sell: '大额卖压分位', depth_drop_percentile: '买盘深度降幅分位', funding_deviation: '费率偏离分位', negative_news: '确认负面情报' };
const intensityNames: Record<string, string> = { absolute_return: '绝对收益', quote_volume: '成交额', absolute_oi_change: '绝对持仓量变化' };
const number = new Intl.NumberFormat('zh-CN', { maximumSignificantDigits: 7 });
const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', timeStyle: 'medium' });
const hourStamp = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'short' });
const coverage = (value: number) => `${Math.round(value * 100)}%`;

export default function RadarDesk() {
  const [result, setResult] = useState<Radar>();
  const [failed, setFailed] = useState(false);
  const [ranking, setRanking] = useState<Ranking>('flow');
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    const load = async () => {
      try {
        const response = await request<Radar>('/radar', { signal: AbortSignal.any([AbortSignal.timeout(10000), controller.signal]) });
        if (!controller.signal.aborted) { setResult(response); setFailed(false); }
      } catch { if (!controller.signal.aborted) setFailed(true); }
      finally { if (!controller.signal.aborted) timer = window.setTimeout(() => void load(), 60000); }
    };
    void load();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, []);

  function value(row: Row) {
    switch (ranking) {
      case 'flow': return row.funding_flow == null ? null : Number(row.funding_flow);
      case 'oi': return row.oi_change ?? null;
      default: return row[ranking].value;
    }
  }
  const rows = [...(result?.data ?? [])].sort((left, right) => (value(right) ?? -Infinity) - (value(left) ?? -Infinity) || left.symbol.localeCompare(right.symbol));
  const valid = result ? { flow: result.flow_coverage, oi: result.oi_coverage, opportunity: result.opportunity_coverage, risk: result.risk_coverage, intensity: result.intensity_coverage }[ranking] : 0;
  return <section className="panel" aria-labelledby="radar-heading">
    <header className="panel-heading"><h2 id="radar-heading">监控榜单</h2><Segmented<Ranking> label="雷达榜单" value={ranking} onChange={setRanking} options={[{ label: '主动成交', value: 'flow' }, { label: '持仓量', value: 'oi' }, { label: '机会', value: 'opportunity' }, { label: '风险', value: 'risk' }, { label: '异动强度', value: 'intensity' }]} /></header>
    <p className={failed ? 'table-error' : 'table-notice'} role="status">{failed ? '雷达暂时无法更新' : result ? `${valid} / ${result.monitored} 个已分配 L3+ 标的可排序 · 北京时间 ${clock.format(result.as_of)}` : '正在读取雷达'}</p>
    {result && !rows.length && <p className="detail-empty">监控池尚无已分配 L3+ 的交易对</p>}
    {!!rows.length && <div className="table-scroll"><table className="quotes-table radar-table" data-ranking={ranking}>
      <thead><tr><th>交易对</th><th>5 分钟净额（USDT）</th><th>5 分钟 OI 变化</th><th>机会分</th><th>风险分</th><th>1 小时异动强度</th><th>证据</th></tr></thead>
      <tbody>{rows.map((row) => <tr key={row.instrument_id}>
        <th scope="row">{row.symbol}</th><td>{row.funding_flow == null ? '—' : number.format(Number(row.funding_flow))}</td><td>{row.oi_change == null ? '—' : `${(row.oi_change * 100).toFixed(2)}%`}</td>
        <td>{row.opportunity.value == null ? '—' : row.opportunity.value.toFixed(1)} · {coverage(row.opportunity.coverage)}</td>
        <td>{row.risk.value == null ? '—' : row.risk.value.toFixed(1)} · {coverage(row.risk.coverage)}</td>
        <td>{row.intensity.value == null ? '—' : row.intensity.value.toFixed(1)}</td>
        <td><Sheet>
          <SheetTrigger asChild><Button size="sm" variant="link" aria-label={row.symbol + ' 查看证据'}>查看</Button></SheetTrigger>
          <SheetContent className="desk-sheet" aria-describedby={undefined}>
            <SheetHeader><SheetTitle>{row.symbol} · 入榜依据</SheetTitle></SheetHeader>
            <div className="desk-sheet-body">
              <ScoreEvidence label="机会" score={row.opportunity} /><ScoreEvidence label="风险" score={row.risk} />
              <p className="detail-note">24 小时新闻因子：{row.news_impact_state === 'ready' ? '跟踪源窗口完整，相关方向已核验或未检出' : row.news_impact_state === 'unreviewed' ? '有相关报道待核验' : '跟踪源覆盖或扫描不足'}</p>
              <IntensityEvidence intensity={row.intensity} market={row.intensity_market} />
              {row.behavior?.m02 && <p>疑似聚集</p>}{row.behavior?.m07 && <p>疑似派发</p>}
              {row.behavior?.reasons.map((reason) => <p key={reason}>{reason}</p>)}
            </div>
          </SheetContent>
        </Sheet></td>
      </tr>)}</tbody>
    </table></div>}
  </section>;
}

function ScoreEvidence({ label, score }: { label: string; score: Score }) {
  return <div className="radar-evidence"><strong>{label} · 模型 v{score.version}</strong><ul>{score.factors.map((factor) => <li key={factor.key}>{factorNames[factor.key]} · 权重 {factor.weight} · {factor.score == null ? '覆盖不足' : factor.score.toFixed(1)}</li>)}</ul></div>;
}

function IntensityEvidence({ intensity, market }: { intensity: Intensity; market: Row['intensity_market'] }) {
  return <div className="radar-evidence"><strong>异动强度 · 模型 v{intensity.version}</strong>
    <p>北京时间 {hourStamp.format(intensity.window_end)} 收盘 · 量价：{market === 'SPOT' ? '现货' : market === 'USDT_PERP' ? '永续' : '无可用市场'}</p>
    <p>{intensity.winners.length ? `最高分位：${intensity.winners.map((key) => intensityNames[key]).join('、')}` : '必需因子缺当前值或历史覆盖不足'}</p>
    <ul>{intensity.factors.map((factor) => <li key={factor.key}>{intensityNames[factor.key]}（{factor.required ? '必需' : '可选 · 永续'}） · {factor.current == null ? '无当前值' : factor.key === 'quote_volume' ? `${number.format(factor.current)} USDT` : `${number.format(factor.current * 100)}%`} · {factor.rank == null ? '无分位' : `分位 ${factor.rank.toFixed(1)}`} · {factor.samples}/{intensity.baseline_hours} 小时（至少 {intensity.minimum_samples}）</li>)}</ul>
  </div>;
}
