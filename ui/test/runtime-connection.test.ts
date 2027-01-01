import { afterEach, describe, expect, test, vi } from 'vitest'
import { createEngineClient } from '@/runtime/client'
import { computeBackoffMs, createConnectionSupervisor } from '@/runtime/connection'

afterEach(() => {
  vi.restoreAllMocks()
})

describe('Multi-environment client runtime & connection supervisor', () => {
  test('createEngineClient isolates independent environment endpoints and tokens', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const url = String(input)
      return new Response(
        JSON.stringify({ ok: true, environment_id: url.includes('8001') ? 'env-local' : 'env-remote', epoch: 1, seq: 3 }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    })

    const localClient = createEngineClient(() => ({ baseURL: 'http://127.0.0.1:8001', bearerToken: 'tok-local' }))
    const remoteClient = createEngineClient(() => ({ baseURL: 'https://devbox.example.com:8002/', bearerToken: 'tok-remote' }))

    const [h1, h2] = await Promise.all([localClient.health(), remoteClient.health()])
    expect(h1.environment_id).toBe('env-local')
    expect(h2.environment_id).toBe('env-remote')

    const call1 = fetchMock.mock.calls[0]
    const call2 = fetchMock.mock.calls[1]
    expect(call1[0]).toBe('http://127.0.0.1:8001/api/v1/health')
    expect((call1[1]?.headers as Record<string, string>)['Authorization']).toBe('Bearer tok-local')
    expect(call2[0]).toBe('https://devbox.example.com:8002/api/v1/health')
    expect((call2[1]?.headers as Record<string, string>)['Authorization']).toBe('Bearer tok-remote')
  })

  test('computeBackoffMs applies bounded jittered exponential backoff', () => {
    expect(computeBackoffMs(0, () => 0)).toBe(300)
    expect(computeBackoffMs(0, () => 1)).toBe(375)
    expect(computeBackoffMs(2, () => 0)).toBe(1200)
    expect(computeBackoffMs(10, () => 0)).toBe(4000)
    expect(computeBackoffMs(10, () => 1)).toBe(5000)
  })

  test('supervisor probes health on wakeup without tearing down a healthy stream', async () => {
    let fetchCount = 0
    vi.spyOn(globalThis, 'fetch').mockImplementation(async () => {
      fetchCount++
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(new TextEncoder().encode(': connected\n\n'))
        },
      })
      return new Response(stream, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
    })

    const healthStates: string[] = []
    const refresh = vi.fn()
    const probeHealth = vi.fn(async () => true)

    const stop = createConnectionSupervisor({
      getConfig: () => ({ baseURL: 'http://127.0.0.1:9000', bearerToken: 'tok' }),
      probeHealth,
      handlers: {
        connection: () => {},
        onHealth: state => healthStates.push(state),
        refresh,
        delta: () => {},
      },
    })

    await vi.waitFor(() => expect(healthStates).toContain('connected'))
    expect(fetchCount).toBe(1)

    // Online event probes health; because stream + health are OK, no second SSE fetch is opened.
    globalThis.dispatchEvent(new Event('online'))
    await vi.waitFor(() => expect(probeHealth).toHaveBeenCalledTimes(1))
    expect(fetchCount).toBe(1)

    stop()
  })
})
