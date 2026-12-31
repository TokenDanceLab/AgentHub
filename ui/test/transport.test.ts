import { afterEach, expect, test, vi } from 'vitest'
import { api, configureTransport } from '../src/lib/api'
import { subscribe } from '../src/lib/events'
import { bootstrapHost, exitDesktopDemo, startDesktopDemo } from '../src/lib/host'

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
  const body = new ReadableStream({ start(controller) {
    for (const byte of bytes) controller.enqueue(Uint8Array.of(byte))
  } })
  const network = vi.fn().mockResolvedValueOnce(new Response(body)).mockResolvedValueOnce(Response.json({}))
  vi.stubGlobal('fetch', network)
  const delta = vi.fn()
  const stop = subscribe({ connection: vi.fn(), refresh: vi.fn(), delta })
  try {
    await vi.waitFor(() => expect(delta).toHaveBeenCalledWith('r', '变更', 2))
    await api.capture('w')
    expect(network.mock.calls.map(([url]) => url)).toEqual([
      'http://127.0.0.1:4321/v2/events', 'http://127.0.0.1:4321/v2/works/w/revisions',
    ])
    for (const [, init] of network.mock.calls) {
      expect(init.redirect).toBe('error')
      expect(init.headers.Authorization).toBe('Bearer local-test')
    }
  } finally { stop() }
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

test('desktop in-app demo switches transport cleanly and returns to primary host', async () => {
  const call = vi.fn(async (method: string) => {
    if (method === 'HostService.StartDemo') {
      return { base_url: 'http://127.0.0.1:5001/', bearer_token: 'demo-token', demo_mode: true, demo_work_id: 'w-demo', can_exit_demo: true }
    }
    if (method === 'HostService.ExitDemo') {
      return { base_url: 'http://127.0.0.1:5000/', bearer_token: 'main-token', demo_mode: false }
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
    demoWorkID: 'w-demo',
    canExitDemo: true,
  })
  await api.capture('w-demo')
  expect(network).toHaveBeenLastCalledWith('http://127.0.0.1:5001/v2/works/w-demo/revisions', expect.objectContaining({
    headers: expect.objectContaining({ Authorization: 'Bearer demo-token' }),
  }))

  expect(await exitDesktopDemo()).toEqual({
    mode: 'desktop',
    baseURL: 'http://127.0.0.1:5000',
    demoMode: false,
  })
  await api.capture('w-main')
  expect(network).toHaveBeenLastCalledWith('http://127.0.0.1:5000/v2/works/w-main/revisions', expect.objectContaining({
    headers: expect.objectContaining({ Authorization: 'Bearer main-token' }),
  }))
})
