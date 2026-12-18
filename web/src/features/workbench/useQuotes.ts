import { useEffect, useState } from 'react';
import type { Kind, Quote, Source } from '../../shared/api/market';
import { localSession, resetLocalSession } from '../../shared/api/session';

type State = {
  connected: boolean;
  quotes: Map<string, Quote>;
  source?: Source;
  quoteFresh?: boolean;
};

type Feed = {
  op: string;
  subscription?: string;
  schema?: number;
  epoch: string;
  seq: number;
  prev_seq: number;
  data: Quote[];
  removed?: string[];
  source: Source;
  quote_fresh?: boolean;
};

function validQuote(row: Quote | null): row is Quote {
  return !!row && typeof row.instrument_id === 'string' && typeof row.last === 'string' &&
    typeof row.change_24h === 'string' && typeof row.quote_volume === 'string' &&
    Number.isSafeInteger(row.observed_at) && (row.quality === 'OK' || row.quality === 'STALE');
}

export function useQuotes(kind: Kind) {
  const [state, setState] = useState<State>({ connected: false, quotes: new Map() });

  useEffect(() => {
    let socket: WebSocket | undefined;
    let retry: ReturnType<typeof setTimeout>;
    let disposed = false;
    let backoff = 500;
    let lastMessage = 0;

    function reconnect() {
      if (disposed) return;
      setState((previous) => ({ ...previous, connected: false }));
      retry = setTimeout(() => void connect(), backoff);
      backoff = Math.min(backoff * 2, 15000);
    }

    async function connect() {
      try {
        await localSession();
      } catch {
        reconnect();
        return;
      }
      if (disposed) return;
      const url = new URL('/ws/v1', window.location.href);
      url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
      const connection = new WebSocket(url);
      socket = connection;
      lastMessage = performance.now();
      let epoch = '';
      let seq = 0;
      const reject = () => {
        setState((previous) => ({ ...previous, connected: false }));
        connection.close();
      };
      connection.onmessage = (event) => {
        if (disposed || connection !== socket || connection.readyState !== WebSocket.OPEN) return;
        let frame: Feed;
        try {
          frame = JSON.parse(event.data) as Feed;
        } catch {
          reject();
          return;
        }
        if (!frame || typeof frame.op !== 'string') { reject(); return; }
        if (frame.op === 'hello') {
          if (epoch || frame.schema !== 1 || typeof frame.epoch !== 'string' || !frame.epoch) { reject(); return; }
          epoch = frame.epoch;
          lastMessage = performance.now();
          connection.send(JSON.stringify({ op: 'subscribe', topic: 'quotes', subscription: 'market', kind }));
          return;
        }
        if (frame.op === 'pong') { lastMessage = performance.now(); return; }
        if (frame.op !== 'snapshot' && frame.op !== 'delta') return;
        const expected = seq === 0 ? 'snapshot' : 'delta';
        if (!epoch || frame.subscription !== 'market' || frame.epoch !== epoch || frame.op !== expected ||
            !Number.isSafeInteger(frame.seq) || frame.prev_seq !== seq || frame.seq !== seq + 1 ||
            !Array.isArray(frame.data) || !frame.data.every(validQuote) ||
            (frame.removed !== undefined && (!Array.isArray(frame.removed) || !frame.removed.every((id) => typeof id === 'string'))) ||
            !frame.source || typeof frame.source.catalog !== 'string' || typeof frame.source.stream !== 'string') {
          reject();
          return;
        }
        lastMessage = performance.now();
        seq = frame.seq;
        backoff = 500;
        setState((previous) => {
          const quotes = frame.op === 'snapshot' ? new Map<string, Quote>() : new Map(previous.quotes);
          for (const row of frame.data) quotes.set(row.instrument_id, row);
          for (const id of frame.removed ?? []) quotes.delete(id);
          return { connected: true, source: frame.source, quotes, quoteFresh: frame.quote_fresh === true };
        });
      };
      connection.onclose = () => {
        if (disposed || connection !== socket) return;
        if (!epoch) resetLocalSession();
        reconnect();
      };
    }

    void connect();
    const heartbeat = setInterval(() => {
      if (!socket || (socket.readyState !== WebSocket.CONNECTING && socket.readyState !== WebSocket.OPEN)) return;
      if (performance.now() - lastMessage > 20000) socket.close();
      else if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ op: 'ping' }));
    }, 5000);
    return () => {
      disposed = true;
      clearInterval(heartbeat);
      clearTimeout(retry);
      if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ op: 'unsubscribe', subscription: 'market' }));
      socket?.close();
    };
  }, [kind]);

  return state;
}
