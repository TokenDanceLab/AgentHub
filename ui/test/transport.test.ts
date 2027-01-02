import { afterEach, expect, test, vi } from 'vitest'
import { api, configureTransport, createEngineClient } from '../src/lib/api'
import { subscribe } from '../src/lib/events'
import { bootstrapHost, exitDesktopDemo, openDirectory, openTerminal, pickProjectDirectory, startDesktopDemo } from '../src/lib/host'

afterEach(() => {
  configureTransport({ baseURL: '', bearerToken: null })
  vi.unstubAllGlobals()
})

test('desktop bootstrap keeps the bearer out of URLs and handles fragmented UTF-8 SSE', async () => {
  const call = vi.fn().mockResolvedValue({ base_url: 'http://127.0.0.1:4321/', bearer_token: 'local-test', demo_mode: true })
  vi.stubGlobal('mygo', { call })
  expect(await bootstrapHost()).toEqual({ mode: 'desktop', baseURL: 'http://127.0.0.1:4321', demoMode: true })
  expect(call).toHaveBeenCalledWith('HostService.Bootstrap')
  const bytes = new TextEncoder().encode(': heartbeat\r\n\r\nevent: delta\r\ndata: {"run_id":"r", "seq":2,\r\ndata: "delta":"变更"}\r\n\r\n')
  const body = new ReadableStream({
    start(controller) {
      for (const byte of bytes) controller.enqueue(Uint8Array.of(byte))
    },
  })
  const network = vi.fn().mockResolvedValueOnce(new Response(body)).mockResolvedValueOnce(Response.json({}))
  vi.stubGlobal('fetch', network)
  const delta = vi.fn()
  const stop = subscribe({ connection: vi.fn(), refresh: vi.fn(), delta })
  try {
    await vi.waitFor(() => expect(delta).toHaveBeenCalledWith('r', '变更', 2))
    await api.liveDiff('t1')
    expect(network.mock.calls.map(([url]) => url)).toEqual([
      'http://127.0.0.1:4321/api/v1/events',
      'http://127.0.0.1:4321/api/v1/threads/t1/diff',
    ])
    for (const [, init] of network.mock.calls) {
      expect(init.redirect).toBe('error')
      expect(init.headers.Authorization).toBe('Bearer local-test')
    }
  } finally {
    stop()
  }
  expect(network.mock.calls[0][1].signal.aborted).toBe(true)
})

test('late desktop stream resolution cannot revive a closed session', async () => {
  configureTransport({ baseURL: 'http://127.0.0.1:3210', bearerToken: 'local-test' })
  let resolve!: (response: Response) => void
  const response = new Promise<Response>(done => { resolve = done })
  vi.stubGlobal('fetch', () => response)
  const connection = vi.fn()
  const stop = subscribe({ connection, refresh: vi.fn(), delta: vi.fn() })
  stop()
  resolve(new Response(''))
  await response
  expect(connection).not.toHaveBeenCalled()
})

test('desktop host routes demo switching, folder picker and escape hatches cleanly', async () => {
  const call = vi.fn(async (method: string) => {
    if (method === 'HostService.StartDemo') {
      return { base_url: 'http://127.0.0.1:5001/', bearer_token: 'demo-token', demo_mode: true, demo_thread_id: 't-demo', can_exit_demo: true }
    }
    if (method === 'HostService.ExitDemo') {
      return { base_url: 'http://127.0.0.1:5000/', bearer_token: 'main-token', demo_mode: false }
    }
    if (method === 'HostService.PickProjectDirectory') {
      return { project_id: 'p1', name: 'notes', workspace_root: '/notes', state: 'active', vcs: { kind: 'none' }, created_at: 1, updated_at: 1 }
    }
    return undefined
  })
  vi.stubGlobal('mygo', { call })
  const network = vi.fn(() => Promise.resolve(Response.json({})))
  vi.stubGlobal('fetch', network)

  expect(await startDesktopDemo()).toEqual({
    mode: 'desktop',
    baseURL: 'http://127.0.0.1:5001',
    demoMode: true,
    demoThreadID: 't-demo',
    canExitDemo: true,
  })
  await api.liveDiff('t-demo')
  expect(network).toHaveBeenLastCalledWith('http://127.0.0.1:5001/api/v1/threads/t-demo/diff', expect.objectContaining({
    headers: expect.objectContaining({ Authorization: 'Bearer demo-token' }),
  }))

  expect(await exitDesktopDemo()).toEqual({
    mode: 'desktop',
    baseURL: 'http://127.0.0.1:5000',
    demoMode: false,
  })
  const picked = await pickProjectDirectory()
  expect(picked?.workspace_root).toBe('/notes')
  await openDirectory('/notes')
  await openTerminal('/notes')
  expect(call).toHaveBeenCalledWith('HostService.OpenDirectory', '/notes')
  expect(call).toHaveBeenCalledWith('HostService.OpenTerminal', '/notes')
})

test('queued turn dispatch is a single atomic POST to the dispatch endpoint', async () => {
  const client = createEngineClient(() => ({ baseURL: 'http://127.0.0.1:4321', bearerToken: 'local-test' }))
  const network = vi.fn().mockResolvedValue(Response.json({ run_id: 'r1', thread_id: 't/1', instruction: 'queued' }))
  vi.stubGlobal('fetch', network)

  const run = await client.dispatchQueuedTurn('t/1', 'q 2/3')

  expect(run.run_id).toBe('r1')
  expect(network).toHaveBeenCalledTimes(1)
  const [url, init] = network.mock.calls[0]
  expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/queue/q%202%2F3/dispatch')
  expect(init.method).toBe('POST')
  expect(init.headers.Authorization).toBe('Bearer local-test')
  expect(init.headers['X-AgentHub-CSRF']).toBe('1')
  expect(init.body).toBeUndefined()
})

test('searchHistory sends encoded query, optional project_id and limit, and forwards AbortSignal', async () => {
  const client = createEngineClient(() => ({ baseURL: 'http://127.0.0.1:4321', bearerToken: 'local-test' }))
  const payload = { query: 'auth flow', matches: [] }
  const network = vi.fn().mockResolvedValue(Response.json(payload))
  vi.stubGlobal('fetch', network)
  const controller = new AbortController()

  const result = await client.searchHistory('auth flow', {
    projectId: 'p/1',
    limit: 12,
    signal: controller.signal,
  })

  expect(result).toEqual(payload)
  expect(network).toHaveBeenCalledTimes(1)
  const [url, init] = network.mock.calls[0]
  expect(url).toBe('http://127.0.0.1:4321/api/v1/search?q=auth+flow&project_id=p%2F1&limit=12')
  expect(init.headers.Authorization).toBe('Bearer local-test')
  expect(init.signal).toBe(controller.signal)
})
