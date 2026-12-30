import { expect, type Page, type WebSocketRoute } from '@playwright/test';

/** Exercise the normal Desktop entry and query chain against an isolated HTTP stub. */
export async function installEdgeSession(page: Page): Promise<void> {
  const timestamp = new Date().toISOString();
  const thread = {
    threadId: 'edge-thread', projectId: 'local', title: 'Local thread',
    status: 'active', createdAt: timestamp, updatedAt: timestamp,
  };
  const rows = [{
    ...thread, itemId: 'intro', type: 'message', role: 'agent', status: 'done', content: 'Ready',
  }];
  await page.addInitScript(() => {
    localStorage.setItem('agenthub_onboarding_seen', 'true');
    localStorage.setItem('agenthub_edge_url', 'http://127.0.0.1:3210');
    localStorage.removeItem('agenthub.workbench.composerSubmitBehavior');
  });
  const sockets = new Set<WebSocketRoute>();
  let pendingRun: string | undefined;
  await page.routeWebSocket('ws://127.0.0.1:3210/**', (socket) => {
    sockets.add(socket);
    socket.onClose(() => sockets.delete(socket));
  });
  await page.route('http://127.0.0.1:3210/**', async (route) => {
    const request = route.request();
    const { pathname } = new URL(request.url());
    const reply = (data: unknown) => route.fulfill({ json: { code: 'OK', data } });
    if (pathname === '/v1/health') return reply({ status: 'ok', version: 'test', edgeId: 'edge' });
    if (pathname === '/v1/runs' && request.method() === 'POST') {
      const { prompt, threadId } = request.postDataJSON();
      expect(threadId).toBe(thread.threadId);
      const runId = 'run-' + rows.length;
      rows.push({ ...thread, itemId: runId, type: 'message', role: 'user', content: prompt, status: 'done' });
      pendingRun = runId;
      return reply({ runId, threadId, projectId: thread.projectId, status: 'completed' });
    }
    if (request.method() !== 'GET') return route.abort();
    if (pathname.endsWith('/diff')) return reply({ runId: pathname.split('/')[3], files: [] });
    if (pathname === '/v1/model-catalog') return reply({ items: [], sources: [] });
    if (pathname === '/v1/threads/edge-thread/items' && pendingRun) {
      const event = JSON.stringify({
        version: 'v1', id: 'finished-' + pendingRun, seq: rows.length, type: 'run.finished',
        ts: new Date().toISOString(), scope: { threadId: thread.threadId, runId: pendingRun }, payload: {},
      });
      for (const socket of sockets) socket.send(event);
      pendingRun = undefined;
    }
    const items = pathname === '/v1/threads' ? [thread] : pathname === '/v1/threads/edge-thread/items' ? rows : [];
    return reply({ items, page: { hasMore: false } });
  });
}

export async function enterEdgeWorkbench(page: Page): Promise<void> {
  await page.goto('/', { waitUntil: 'domcontentloaded' });
  await page.getByRole('button', { name: /^(进入本地工作台|Open local workspace)$/ }).click();
  await expect(page.getByTestId('agenthub-workbench')).toBeVisible();
  await expect(page.getByRole('log')).toContainText('Ready');
}
