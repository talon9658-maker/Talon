import { useEffect, useState } from 'react';
import type { Kind, Quote, Source } from '../../shared/api/market';

type State = {
  connected: boolean;
  quotes: Map<string, Quote>;
  source?: Source;
};

type Feed = {
  op: string;
  subscription?: string;
  epoch: string;
  seq: number;
  prev_seq: number;
  data: Quote[];
  removed?: string[];
  source: Source;
};

export function useQuotes(kind: Kind) {
  const [state, setState] = useState<State>({ connected: false, quotes: new Map() });

  useEffect(() => {
    let socket: WebSocket;
    let retry: ReturnType<typeof setTimeout>;
    let disposed = false;
    let backoff = 500;
    let lastMessage = 0;

    function connect() {
      const url = new URL('/ws/v1', window.location.href);
      url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
      const connection = new WebSocket(url);
      socket = connection;
      lastMessage = Date.now();
      let epoch = '';
      let seq = 0;
      const subscribe = () => {
        seq = 0;
        connection.send(JSON.stringify({ op: 'subscribe', topic: 'quotes', subscription: 'market', kind }));
      };
      connection.onmessage = (event) => {
        if (disposed || connection !== socket) return;
        lastMessage = Date.now();
        let frame: Feed;
        try {
          frame = JSON.parse(event.data) as Feed;
        } catch {
          connection.close();
          return;
        }
        if (frame.op === 'hello') {
          epoch = frame.epoch;
          subscribe();
          return;
        }
        if (frame.subscription !== 'market') return;
        if (frame.epoch !== epoch || (frame.op === 'delta' && (seq === 0 || frame.prev_seq !== seq || frame.seq !== seq + 1))) {
          setState((previous) => ({ ...previous, connected: false }));
          connection.close();
          return;
        }
        if (frame.op !== 'snapshot' && frame.op !== 'delta') return;
        if (!Array.isArray(frame.data) || !Number.isSafeInteger(frame.seq) || !frame.source) {
          connection.close();
          return;
        }
        seq = frame.seq;
        backoff = 500;
        setState((previous) => {
          const quotes = frame.op === 'snapshot' ? new Map<string, Quote>() : new Map(previous.quotes);
          for (const row of frame.data) quotes.set(row.instrument_id, row);
          for (const id of frame.removed ?? []) quotes.delete(id);
          return { connected: true, source: frame.source, quotes };
        });
      };
      connection.onclose = () => {
        if (disposed || connection !== socket) return;
        setState((previous) => ({ ...previous, connected: false }));
        retry = setTimeout(connect, backoff);
        backoff = Math.min(backoff * 2, 15000);
      };
    }

    connect();
    const heartbeat = setInterval(() => {
      if (socket.readyState !== WebSocket.OPEN) return;
      if (Date.now() - lastMessage > 20000) socket.close();
      else socket.send(JSON.stringify({ op: 'ping' }));
    }, 5000);
    return () => {
      disposed = true;
      clearInterval(heartbeat);
      clearTimeout(retry);
      if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ op: 'unsubscribe', subscription: 'market' }));
      socket.close();
    };
  }, [kind]);

  return state;
}
