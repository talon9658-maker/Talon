export type Health = {
  version: string;
  live: boolean;
  ready: boolean;
  as_of: number;
};

export async function loadHealth(signal: AbortSignal): Promise<Health> {
  const response = await fetch('/api/v1/health', { signal, cache: 'no-store' });
  if (!response.ok) throw new Error(`Health check failed (${response.status})`);
  const data: Partial<Health> | null = await response.json();
  if (!data || typeof data.version !== 'string' || data.live !== true || typeof data.ready !== 'boolean' ||
      typeof data.as_of !== 'number' || !Number.isFinite(new Date(data.as_of).getTime())) {
    throw new Error('Invalid health response');
  }
  return { version: data.version, live: data.live, ready: data.ready, as_of: data.as_of };
}
