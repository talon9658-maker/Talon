let session: Promise<string> | undefined;

export function localSession(): Promise<string> {
  session ??= fetch('/api/v1/session', {
    cache: 'no-store', credentials: 'same-origin', headers: { 'X-Talon-Session': '1' },
    signal: AbortSignal.timeout(5000),
  }).then(async (response) => {
    if (!response.ok) throw new Error('无法初始化本机会话');
    const payload = await response.json() as { csrf_token?: string };
    if (!payload.csrf_token) throw new Error('本机会话缺少防跨站令牌');
    return payload.csrf_token;
  }).catch((error: unknown) => {
    session = undefined;
    throw error;
  });
  return session;
}

export function resetLocalSession() {
  session = undefined;
}
