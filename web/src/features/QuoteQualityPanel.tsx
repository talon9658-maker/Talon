import { useEffect, useState } from 'react';
import { request, type Kind } from '../../shared/api/market';

type Incident = { id: string; market: Kind; component: string; symbol?: string; state: string; http_status?: number; started_at: number; ended_at: number | null; end_state?: string };
const components: Record<string, string> = { catalog: '交易目录', stream: '实时报价', trades: '主动成交', depth: '盘口' };
const states: Record<string, string> = { offline: '连接中断', restricted: '访问受限', rate_limited: '请求限流', stale: '数据迟滞', gap: '序列缺口或盘口无效', processing: '本地处理失败' };
const endings: Record<string, string> = { recovered: '已恢复', changed: '原因变化', unsubscribed: '已停止订阅' };
const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'medium' });

export function QuoteQualityPanel() {
  const [visible, setVisible] = useState(false);
  const [result, setResult] = useState<Incident[]>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    const read = () => void request<{ data: Incident[] }>('/quote-quality-incidents', { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) }).then(
      (response) => { if (!controller.signal.aborted) { setResult(response.data); setFailed(false); } },
      () => { if (!controller.signal.aborted) setFailed(true); },
    );
    read();
    const timer = window.setInterval(read, 15000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [visible]);
  return <details className="news-context" onToggle={(event) => setVisible(event.currentTarget.open)}>
    <summary>行情源质量事件</summary>
    <p className="detail-note">源问题与价格异动分开记录。目录更新、有效报价、成交分钟落库、盘口重新同步分别确认恢复；主动移出监控不算恢复。成交没有新样本本身不代表断档。</p>
    {failed && <p role="alert">质量记录暂不可读，已有记录可能过期</p>}
    {!failed && !result && visible && <p role="status">正在读取质量记录</p>}
    {result?.length === 0 && <p>暂无已记录的质量事件</p>}
    {!!result?.length && <div className="table-scroll"><table className="quotes-table">
      <thead><tr><th scope="col">市场 / 组件</th><th scope="col">原因</th><th scope="col">首次发现（北京）</th><th scope="col">结果</th></tr></thead>
      <tbody>{result.map((item) => <tr key={item.id}>
        <th scope="row">{item.market === 'SPOT' ? '现货' : 'USDT 永续'} · {components[item.component] ?? item.component}{item.symbol ? ` · ${item.symbol}` : ''}</th>
        <td>{states[item.state] ?? item.state}{item.http_status ? ` · HTTP ${item.http_status}` : ''}</td>
        <td>{clock.format(item.started_at)}</td>
        <td>{item.ended_at === null ? '尚未确认恢复' : `${endings[item.end_state ?? ''] ?? '已结束'} · ${clock.format(item.ended_at)}`}</td>
      </tr>)}</tbody>
    </table></div>}
  </details>;
}
