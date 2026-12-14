import { Button } from 'antd';
import { useEffect, useState } from 'react';
import { loadHealth, type Health } from '../../shared/api/health';

type HealthState =
  | { kind: 'loading' }
  | { kind: 'online'; data: Health }
  | { kind: 'offline' };

const formatTime = new Intl.DateTimeFormat('zh-CN', {
  dateStyle: 'short',
  timeStyle: 'medium',
  timeZone: 'Asia/Shanghai',
});

export function Workbench() {
  const [status, setStatus] = useState<HealthState>({ kind: 'loading' });
  const [check, setCheck] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    const timeout = AbortSignal.timeout(5000);
    const signal = AbortSignal.any([controller.signal, timeout]);

    void loadHealth(signal).then(
      (data) => {
        if (!controller.signal.aborted) setStatus({ kind: 'online', data });
      },
      () => {
        if (!controller.signal.aborted) setStatus({ kind: 'offline' });
      },
    );
    return () => controller.abort();
  }, [check]);

  const label = status.kind === 'online' ? '后端在线' : status.kind === 'offline' ? '连接失败' : '正在检查';

  return (
    <div className="workbench">
      <header className="topbar">
        <a className="wordmark" href="/" aria-label="TALON 工作台">
          <span className="wordmark-icon" aria-hidden="true">T</span>
          TALON
        </a>
        <span className="connection" data-state={status.kind} role="status">
          <span aria-hidden="true" />{label}
        </span>
      </header>

      <main>
        <header className="page-heading">
          <h1>工作台</h1>
          <Button
            loading={status.kind === 'loading'}
            onClick={() => { setStatus({ kind: 'loading' }); setCheck((current) => current + 1); }}
          >
            检查连接
          </Button>
        </header>

        <section className="panel" aria-labelledby="market-heading">
          <div className="panel-heading"><h2 id="market-heading">市场行情</h2></div>
          <div className="market-state">
            <p>{status.kind === 'online' ? '行情源尚未接入' : label}</p>
            {status.kind === 'offline' && <span>请确认 TALON 后端正在运行，然后重新检查连接。</span>}
          </div>
        </section>

        <dl className="metadata">
          <div><dt>构建版本</dt><dd>{status.kind === 'online' ? status.data.version : '—'}</dd></div>
          <div><dt>最近检查 · 北京时间</dt><dd>{status.kind === 'online' ? formatTime.format(status.data.as_of) : '—'}</dd></div>
        </dl>
      </main>
    </div>
  );
}
