import { useEffect, useState } from 'react';
import { request } from '../../shared/api/market';

export type StationSignal = { name: string; symbol: string; version: number; cutoff_at: number; delivery: string; alert_id: string | null; acknowledged_at: number | null };
type Channels = { station: boolean; feishu: boolean; webhook: boolean };
const browserNotice = { desktop: false, sound: false, audio: null as AudioContext | null, lastID: 0 };

export function StrategyNotifications() {
  const [desktop, setDesktop] = useState(browserNotice.desktop);
  const [sound, setSound] = useState(browserNotice.sound);
  const [channels, setChannels] = useState<Channels>();
  const [status, setStatus] = useState('');

  useEffect(() => {
    const controller = new AbortController();
    void request<{ data: Channels }>('/notification-channels', { signal: controller.signal })
      .then((response) => { if (!controller.signal.aborted) setChannels(response.data); })
      .catch(() => { if (!controller.signal.aborted) setStatus('暂时无法读取通知配置'); });
    return () => controller.abort();
  }, []);

  async function enableDesktop() {
    if (desktop) { browserNotice.desktop = false; setDesktop(false); return; }
    if (!('Notification' in window)) { setStatus('当前浏览器不支持桌面提醒'); return; }
    try {
      const permission = await Notification.requestPermission();
      browserNotice.desktop = permission === 'granted';
      setDesktop(browserNotice.desktop);
      setStatus(browserNotice.desktop ? '桌面渠道已启用' : '浏览器未授权桌面提醒');
    } catch { setStatus('浏览器未授权桌面提醒'); }
  }

  async function enableSound() {
    if (sound) { browserNotice.sound = false; setSound(false); return; }
    try {
      browserNotice.audio ??= new AudioContext();
      await browserNotice.audio.resume();
      browserNotice.sound = true;
      setSound(true);
      setStatus('声音提醒已启用');
      play(browserNotice.audio);
    } catch { setStatus('当前浏览器无法播放提醒声音'); }
  }

  return <div className="detail-toolbar" aria-label="策略通知渠道">
    <button className="local-action" type="button" onClick={() => void enableDesktop()}>{desktop ? '关闭桌面提醒' : '启用桌面提醒'}</button>
    <button className="local-action" type="button" onClick={() => void enableSound()}>{sound ? '关闭声音' : '启用声音'}</button>
    {channels && <span className="detail-note">飞书{channels.feishu ? '已配置' : '未配置'} · Webhook{channels.webhook ? '已配置' : '未配置'}</span>}
    {status && <span className="detail-note" role="status">{status}</span>}
  </div>;
}

export function BrowserNotificationListener() {
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    let primed = false;
    const load = async () => {
      try {
        const result = await request<{ data: StationSignal[] }>('/strategy-signals', { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) });
        if (controller.signal.aborted) return;
        const delivered = result.data.filter((item) => item.alert_id && item.delivery === 'delivered');
        if (primed) {
          for (const signal of delivered) {
            if (Number(signal.alert_id) <= browserNotice.lastID || signal.acknowledged_at || Date.now() - signal.cutoff_at > 10 * 60000) continue;
            if (browserNotice.desktop && 'Notification' in window && Notification.permission === 'granted') {
              try { new Notification(`TALON · ${signal.symbol}`, { body: `${signal.name} · v${signal.version}`, tag: `talon-${signal.alert_id}` }); }
              catch { browserNotice.desktop = false; }
            }
            if (browserNotice.sound) play(browserNotice.audio);
          }
        }
        for (const signal of delivered) browserNotice.lastID = Math.max(browserNotice.lastID, Number(signal.alert_id));
        primed = true;
      } catch { void 0; }
      finally { if (!controller.signal.aborted) timer = window.setTimeout(() => void load(), 15000); }
    };
    void load();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, []);
  return null;
}

function play(context: AudioContext | null) {
  if (!context || context.state !== 'running') return;
  const start = context.currentTime;
  const oscillator = context.createOscillator();
  const gain = context.createGain();
  oscillator.frequency.value = 620;
  gain.gain.setValueAtTime(0.045, start);
  gain.gain.exponentialRampToValueAtTime(0.001, start + 0.17);
  oscillator.connect(gain);
  gain.connect(context.destination);
  oscillator.start(start);
  oscillator.stop(start + 0.18);
  oscillator.onended = () => { oscillator.disconnect(); gain.disconnect(); };
}
