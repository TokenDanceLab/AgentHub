import { afterEach, describe, expect, test, vi } from 'vitest'
import { mergeThreadDetailIntoSnapshot } from '@/features/shell/controls'
import { createEngineClient } from '@/runtime/client'
import {
  classifyChangeEvent,
  coalesceRefreshHint,
  computeBackoffMs,
  createConnectionSupervisor,
} from '@/runtime/connection'
import type { EngineSnapshot, RefreshHint, StreamResetEvent, Thread, ThreadDetail } from '@/types/protocol'

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function makeThread(id: string, title: string, updatedAt = 100): Thread {
  return {
    thread_id: id,
    project_id: 'p1',
    title,
    env_mode: 'local',
    runtime_mode: 'auto_edit',
    workspace_path: '/tmp/repo',
    state: 'active',
    created_at: 10,
    updated_at: updatedAt,
  }
}

function makeDetail(thread: Thread, extra?: Partial<ThreadDetail>): ThreadDetail {
  return {
    thread,
    runs: [],
    interactions: [],
    revisions: [],
    checks: [],
    decisions: [],
    deliveries: [],
    allowed_actions: ['start_run'],
    blockers: [],
    ...extra,
  }
}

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

  test('createEngineClient.threadDetail fetches encoded thread detail endpoint', async () => {
    const detail = makeDetail(makeThread('t/1', 'Thread 1'))
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
      new Response(JSON.stringify(detail), { status: 200, headers: { 'Content-Type': 'application/json' } }),
    )

    const client = createEngineClient(() => ({ baseURL: 'http://127.0.0.1:8001', bearerToken: 'tok-1' }))
    const controller = new AbortController()
    const got = await client.threadDetail('t/1', controller.signal)

    expect(got).toEqual(detail)
    expect(fetchMock).toHaveBeenCalledWith(
      'http://127.0.0.1:8001/api/v1/threads/t%2F1',
      expect.objectContaining({
        signal: controller.signal,
        headers: { Authorization: 'Bearer tok-1' },
      }),
    )
  })

  test('computeBackoffMs applies bounded jittered exponential backoff', () => {
    expect(computeBackoffMs(0, () => 0)).toBe(300)
    expect(computeBackoffMs(0, () => 1)).toBe(375)
    expect(computeBackoffMs(2, () => 0)).toBe(1200)
    expect(computeBackoffMs(10, () => 0)).toBe(4000)
    expect(computeBackoffMs(10, () => 1)).toBe(5000)
  })

  test('classifyChangeEvent routes thread-local events to thread scope and structural events to full scope', () => {
    const threadEvents = [
      'run.started',
      'run.completed',
      'interaction.created',
      'interaction.decided',
      'revision.captured',
      'check.completed',
      'decision.recorded',
      'delivery.committed',
      'thread.queue_updated',
      'thread.updated',
      'thread.delegation_settled',
    ]
    for (const eventType of threadEvents) {
      expect(
        classifyChangeEvent(JSON.stringify({ kind: 'change', seq: 12, thread_id: 't1', event_type: eventType })),
      ).toEqual({
        hint: { scope: 'thread', threadId: 't1' },
        seq: 12,
      })
    }

    const fullEvents = [
      'project.created',
      'project.updated',
      'thread.created',
      'thread.deleted',
      'thread.archived',
      'thread.unarchived',
      'environment.updated',
      'harness.commands_updated',
      'unknown.event',
      '',
    ]
    for (const eventType of fullEvents) {
      expect(
        classifyChangeEvent(JSON.stringify({ kind: 'change', seq: 15, thread_id: 't1', event_type: eventType })),
      ).toEqual({
        hint: { scope: 'full' },
        seq: 15,
      })
    }

    // Missing or empty thread_id always falls back to full even for run.* events
    expect(
      classifyChangeEvent(JSON.stringify({ kind: 'change', seq: 18, event_type: 'run.started' })),
    ).toEqual({ hint: { scope: 'full' }, seq: 18 })
    expect(
      classifyChangeEvent(JSON.stringify({ kind: 'change', thread_id: '   ', event_type: 'run.started' })),
    ).toEqual({ hint: { scope: 'full' } })
    expect(classifyChangeEvent('')).toEqual({ hint: { scope: 'full' } })
    expect(classifyChangeEvent('{not-json')).toEqual({ hint: { scope: 'full' } })
  })

  test('coalesceRefreshHint merges same-thread hints and upgrades conflicting or full hints', () => {
    expect(coalesceRefreshHint(null, { scope: 'thread', threadId: 't1' })).toEqual({ scope: 'thread', threadId: 't1' })
    expect(
      coalesceRefreshHint({ scope: 'thread', threadId: 't1' }, { scope: 'thread', threadId: 't1' }),
    ).toEqual({ scope: 'thread', threadId: 't1' })
    expect(
      coalesceRefreshHint({ scope: 'thread', threadId: 't1' }, { scope: 'thread', threadId: 't2' }),
    ).toEqual({ scope: 'full' })
    expect(
      coalesceRefreshHint({ scope: 'thread', threadId: 't1' }, { scope: 'full' }),
    ).toEqual({ scope: 'full' })
    expect(
      coalesceRefreshHint({ scope: 'full' }, { scope: 'thread', threadId: 't1' }),
    ).toEqual({ scope: 'full' })
  })

  test('supervisor coalesces change hints inside the 50ms debounce window', async () => {
    vi.useFakeTimers()
    let streamController!: ReadableStreamDefaultController<Uint8Array>
    vi.spyOn(globalThis, 'fetch').mockImplementation(async () => {
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          streamController = controller
          controller.enqueue(new TextEncoder().encode(': connected\n\n'))
        },
      })
      return new Response(stream, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
    })

    const hints: Array<RefreshHint | undefined> = []
    const resets: StreamResetEvent[] = []
    const stop = createConnectionSupervisor({
      getConfig: () => ({ baseURL: 'http://127.0.0.1:9000', bearerToken: 'tok' }),
      getInitialSeq: () => 5,
      handlers: {
        connection: () => {},
        refresh: hint => hints.push(hint),
        delta: () => {},
        onReset: ev => resets.push(ev),
      },
    })

    await vi.waitFor(() => expect(streamController).toBeDefined())
    const enc = new TextEncoder()

    // Same thread twice within 50ms -> single thread hint
    streamController.enqueue(enc.encode('id: 6\nevent: change\ndata: {"kind":"change","seq":6,"thread_id":"t1","event_type":"run.started"}\n\n'))
    await vi.advanceTimersByTimeAsync(20)
    streamController.enqueue(enc.encode('id: 7\nevent: change\ndata: {"kind":"change","seq":7,"thread_id":"t1","event_type":"interaction.created"}\n\n'))
    await vi.advanceTimersByTimeAsync(50)
    expect(hints).toEqual([{ scope: 'thread', threadId: 't1' }])

    // Two different threads within 50ms -> upgraded to full
    hints.length = 0
    streamController.enqueue(enc.encode('id: 8\nevent: change\ndata: {"kind":"change","seq":8,"thread_id":"t1","event_type":"run.completed"}\n\n'))
    await vi.advanceTimersByTimeAsync(20)
    streamController.enqueue(enc.encode('id: 9\nevent: change\ndata: {"kind":"change","seq":9,"thread_id":"t2","event_type":"run.started"}\n\n'))
    await vi.advanceTimersByTimeAsync(50)
    expect(hints).toEqual([{ scope: 'full' }])

    // Thread event + reset within 50ms -> full + onReset invoked
    hints.length = 0
    streamController.enqueue(enc.encode('id: 10\nevent: change\ndata: {"kind":"change","seq":10,"thread_id":"t1","event_type":"thread.queue_updated"}\n\n'))
    await vi.advanceTimersByTimeAsync(15)
    streamController.enqueue(enc.encode('id: 25\nevent: reset\ndata: {"kind":"reset","seq":25,"summary":"gap"}\n\n'))
    await vi.advanceTimersByTimeAsync(50)
    expect(hints).toEqual([{ scope: 'full' }])
    expect(resets).toEqual([{ kind: 'reset', seq: 25, summary: 'gap' }])

    stop()
  })

  test('reconnect sends ?since and Last-Event-ID while ignoring per-run delta seq', async () => {
    vi.useFakeTimers()
    vi.spyOn(Math, 'random').mockReturnValue(0)

    const calls: Array<{ url: string; headers: Record<string, string> }> = []
    let firstController!: ReadableStreamDefaultController<Uint8Array>
    let secondController!: ReadableStreamDefaultController<Uint8Array>
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      calls.push({
        url: String(input),
        headers: (init?.headers ?? {}) as Record<string, string>,
      })
      const index = calls.length
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          if (index === 1) firstController = controller
          else secondController = controller
          controller.enqueue(new TextEncoder().encode(': connected\n\n'))
        },
      })
      return new Response(stream, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
    })

    const refresh = vi.fn()
    const delta = vi.fn()
    const resets: StreamResetEvent[] = []
    const stop = createConnectionSupervisor({
      getConfig: () => ({ baseURL: 'http://127.0.0.1:9000', bearerToken: 'tok' }),
      getInitialSeq: () => 10,
      handlers: {
        connection: () => {},
        refresh,
        delta,
        onReset: ev => resets.push(ev),
      },
    })

    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    expect(calls[0].url).toBe('http://127.0.0.1:9000/api/v1/events?since=10')
    expect(calls[0].headers['Last-Event-ID']).toBe('10')

    // Clean cursor-tracked connect should not trigger an extra full refresh on open.
    await vi.advanceTimersByTimeAsync(60)
    expect(refresh).not.toHaveBeenCalled()

    const enc = new TextEncoder()
    // Receive a change frame advancing cursor to 14, then a delta with a huge per-run seq & id.
    firstController.enqueue(enc.encode('id: 14\nevent: change\ndata: {"kind":"change","seq":14,"thread_id":"t1","event_type":"run.started"}\n\n'))
    firstController.enqueue(enc.encode('id: 9999\nevent: delta\ndata: {"run_id":"r1","event_type":"run.delta","delta":"hello","seq":9999}\n\n'))
    await vi.advanceTimersByTimeAsync(60)
    expect(delta).toHaveBeenCalledWith('r1', 'hello', 9999)
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(refresh).toHaveBeenLastCalledWith({ scope: 'thread', threadId: 't1' })

    // Drop the first stream and let backoff reconnect.
    firstController.close()
    await vi.advanceTimersByTimeAsync(350)

    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(calls[1].url).toBe('http://127.0.0.1:9000/api/v1/events?since=14')
    expect(calls[1].headers['Last-Event-ID']).toBe('14')

    // Server sends reset advancing cursor to 40 -> triggers full refresh and updates cursor for future reconnects.
    secondController.enqueue(enc.encode('id: 40\nevent: reset\ndata: {"kind":"reset","seq":40,"summary":"replay_overflow"}\n\n'))
    await vi.advanceTimersByTimeAsync(60)
    expect(resets).toEqual([{ kind: 'reset', seq: 40, summary: 'replay_overflow' }])
    expect(refresh).toHaveBeenLastCalledWith({ scope: 'full' })

    secondController.close()
    await vi.advanceTimersByTimeAsync(350)
    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(calls[2].url).toBe('http://127.0.0.1:9000/api/v1/events?since=40')
    expect(calls[2].headers['Last-Event-ID']).toBe('40')

    stop()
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

  test('mergeThreadDetailIntoSnapshot updates selected and threads immutably and returns null when missing', () => {
    const t1 = makeThread('t1', 'Original 1', 100)
    const t2 = makeThread('t2', 'Original 2', 200)
    const prev: EngineSnapshot = {
      seq: 12,
      projects: [],
      threads: [t1, t2],
      thread_summaries: {
        t1: { badge: 'active', harness_id: 'codex-acp' },
        t2: { badge: 'active', harness_id: 'claude-acp' },
      },
      harnesses: [],
      check_templates: [],
      selected: makeDetail(t1),
    }

    const updatedT1 = makeThread('t1', 'Renamed 1', 300)
    const nextDetail = makeDetail(updatedT1, {
      runs: [
        {
          run_id: 'r1',
          thread_id: 't1',
          attempt: 1,
          kind: 'agent',
          harness_id: 'codex-acp',
          instruction: 'test',
          state: 'running',
          resource_state: 'active',
        },
      ],
    })

    const merged = mergeThreadDetailIntoSnapshot(prev, nextDetail)
    expect(merged).not.toBeNull()
    expect(merged).not.toBe(prev)
    expect(merged!.threads).not.toBe(prev.threads)
    expect(merged!.threads).toEqual([updatedT1, t2])
    expect(merged!.selected).toBe(nextDetail)
    expect(merged!.thread_summaries?.t1).toEqual({ badge: 'running', harness_id: 'codex-acp' })
    expect(merged!.thread_summaries?.t2).toEqual({ badge: 'active', harness_id: 'claude-acp' })
    // Original snapshot must remain untouched
    expect(prev.threads![0].title).toBe('Original 1')
    expect(prev.selected?.runs).toEqual([])

    // Missing thread returns null so caller falls back to full snapshot
    const missingDetail = makeDetail(makeThread('t-unknown', 'Ghost', 400))
    expect(mergeThreadDetailIntoSnapshot(prev, missingDetail)).toBeNull()
    expect(mergeThreadDetailIntoSnapshot({ ...prev, threads: null }, nextDetail)).toBeNull()
  })
})
