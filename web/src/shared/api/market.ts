import { localSession, resetLocalSession } from './session';

export type Kind = 'SPOT' | 'USDT_PERP';

export type Instrument = {
  id: string;
  asset_id: string;
  symbol: string;
  ticker: string;
  status: string;
  watched: boolean;
  watch_revision: number;
};

export type Quote = {
  instrument_id: string;
  last: string;
  change_24h: string;
  quote_volume: string;
  quality: 'OK' | 'STALE';
  observed_at: number;
};

export type Source = {
  catalog: string;
  stream: string;
  catalog_error?: string;
  stream_error?: string;
  catalog_at?: number;
  stream_at?: number;
  quote_at?: number;
};

export async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const method = options?.method?.toUpperCase() ?? 'GET';
  const headers = new Headers(options?.headers);
  const write = method !== 'GET' && method !== 'HEAD';
  if (write) headers.set('X-Talon-CSRF', await localSession());
  const send = () => fetch(`/api/v1${path}`, { cache: 'no-store', ...options, headers });
  let response = await send();
  if (write && (response.status === 401 || response.status === 403)) {
    const error = await response.clone().json().catch(() => null);
    if (error?.code === 'session_required' || error?.code === 'invalid_csrf_token') {
      resetLocalSession();
      headers.set('X-Talon-CSRF', await localSession());
      response = await send();
    }
  }
  if (!response.ok) {
    const error = await response.json().catch(() => null);
    throw new Error(error?.message ?? `请求失败（HTTP ${response.status}）`);
  }
  return response.json() as Promise<T>;
}

export async function instruments(kind: Kind, signal: AbortSignal) {
  const result: Instrument[] = [];
  let cursor: string | null = null;
  do {
    const query = new URLSearchParams({ kind, limit: '500' });
    if (cursor) query.set('cursor', cursor);
    const page = await request<{ data: Instrument[]; next_cursor: string | null }>(`/instruments?${query}`, { signal });
    result.push(...page.data);
    cursor = page.next_cursor;
  } while (cursor);
  return result;
}

export function saveWatch(item: Instrument) {
  return request<{ watched: boolean; revision: number }>(`/watch/${item.asset_id}`, {
    method: 'PUT', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ watched: !item.watched, revision: item.watch_revision }),
    signal: AbortSignal.timeout(8000),
  });
}

export function saveWatchBatch(items: Instrument[], watched: boolean) {
  return request<{ data: { asset_id: string; watched: boolean; revision: number }[] }>('/watch-batch', {
    method: 'PUT', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ watched, items: items.map(({ asset_id, watch_revision }) => ({ asset_id, revision: watch_revision })) }),
    signal: AbortSignal.timeout(8000),
  });
}

export type Interval = '1m' | '5m' | '15m' | '1h' | '4h' | '1d';

export const intervalMs: Record<Interval, number> = {
  '1m': 60000, '5m': 300000, '15m': 900000, '1h': 3600000, '4h': 14400000, '1d': 86400000,
};

export type Bar = {
  open_at: number; open: string; high: string; low: string; close: string;
  base_volume: string; quote_volume: string; closed: boolean; available_at: number;
};

export type Feature = {
  open_at: number; ma20: number | null; ema20: number | null; boll_upper: number | null;
  boll_lower: number | null; rsi14: number | null; macd_hist: number | null; volume_ratio20: number | null;
};

export type WindowResult<T> = { data: T[]; gaps: { from: number; to: number }[]; as_of: number };

export type ChartInstrument = Pick<Instrument, 'id' | 'asset_id' | 'symbol'>;
export type HistoricalSlice = { item: ChartInstrument; kind: Kind; asOf: number; observedAt: number; compareLatest?: boolean };

export function barWindow<T>(endpoint: 'bars' | 'features' | 'bars/backfill', item: Pick<Instrument, 'id'>, interval: Interval, from: number, to: number, signal: AbortSignal, asOf?: number) {
  const params = new URLSearchParams({ instrument_id: item.id, interval, from: String(from), to: String(to) });
  if (asOf !== undefined) params.set('as_of', String(asOf));
  return request<WindowResult<T>>(`/${endpoint}?${params}`, {
    signal, method: endpoint === 'bars/backfill' ? 'POST' : 'GET',
  });
}

export type DerivativeSample = {
  observed_at: number; open_interest: string; funding_rate: string; funding_observed_at: number; next_funding_at: number;
};

export function derivatives(item: Pick<Instrument, 'id'>, signal: AbortSignal) {
  return request<{ data: DerivativeSample[]; quality: 'OK' | 'STALE' | 'WARMUP' }>(`/derivatives?instrument_id=${encodeURIComponent(item.id)}`, { signal });
}

export type Anomaly = {
  id: string; asset_id: string; instrument_id: string; market: Kind; symbol: string; kind: string; phase: 'triggered' | 'recovered';
  observed_at: number; available_at: number; value: number; baseline: number; threshold: number; rule_version: number;
};

export type Episode = { id: string; asset_id: string; ticker: string; direction: 'up' | 'down' | 'neutral'; start_at: number; end_at: number; members: Anomaly[] };

export async function anomalies(signal: AbortSignal) {
  const [events, episodes] = await Promise.all([
    request<{ data: Anomaly[] }>('/anomalies', { signal }),
    request<{ data: Episode[] }>('/anomaly-episodes', { signal }),
  ]);
  return { events: events.data, episodes: episodes.data };
}

export type Monitor = { asset_id: string; ticker: string; requested: number; assigned: number; locked: boolean; manual_level: number; sources: string[] };

export function monitorPool(signal: AbortSignal) {
  return request<{ data: Monitor[]; sample_targets: { spot: number; perpetual: number }; collector_limit_per_market: number }>('/monitor-pool', { signal });
}

export function setMonitor(item: Pick<Instrument, 'asset_id'>, level: number) {
  return request<{ manual_level: number }>(`/monitor-pool/${encodeURIComponent(item.asset_id)}/${level}`, { method: 'PUT', signal: AbortSignal.timeout(8000) });
}
