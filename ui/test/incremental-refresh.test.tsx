import { act, cleanup, render, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { useEngine } from '@/features/shell/controls'
import { api, ApiError, type EngineSnapshot, type Thread, type ThreadDetail } from '@/lib/api'
import type { StreamHandlers, SubscribeOptions } from '@/lib/events'

let capturedHandlers: StreamHandlers | null = null
let capturedOptions: SubscribeOptions | undefined

vi.mock('@/lib/events', () => ({
  subscribe(handlers: StreamHandlers, options?: SubscribeOptions) {
    capturedHandlers = handlers
    capturedOptions = options
    handlers.connection(true)
    return () => {
      capturedHandlers = null
      capturedOptions = undefined
    }
  },
}))

afterEach(() => {
  cleanup()
  capturedHandlers = null
  capturedOptions = undefined
  vi.restoreAllMocks()
})

function makeThread(id: string, title: string): Thread {
  return {
    thread_id: id,
    project_id: 'p1',
    title,
    env_mode: 'local',
    runtime_mode: 'auto_edit',
    workspace_path: '/tmp/repo',
    state: 'active',
    created_at: 1,
    updated_at: 10,
  }
}

function makeDetail(thread: Thread): ThreadDetail {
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
  }
}

const noopUnauthorized = () => {}

function Harness({ onState }: { onState: (state: ReturnType<typeof useEngine>) => void }) {
  const engine = useEngine('t1', noopUnauthorized)
  onState(engine)
  return null
}

describe('useEngine incremental thread refresh', () => {
  test('uses GET /api/v1/threads/{id} for selected thread hints and falls back to full snapshot for background threads or 404', async () => {
    const t1 = makeThread('t1', 'First')
    const t2 = makeThread('t2', 'Second')
    const initialSnapshot: EngineSnapshot = {
      seq: 21,
      projects: [],
      threads: [t1, t2],
      thread_summaries: {
        t1: { badge: 'active' },
        t2: { badge: 'active' },
      },
      harnesses: [],
      check_templates: [],
      selected: makeDetail(t1),
    }

    const updatedT1 = makeThread('t1', 'First Updated')
    const updatedDetail = makeDetail(updatedT1)

    const snapshotMock = vi.spyOn(api, 'snapshot').mockResolvedValue(initialSnapshot)
    const threadDetailMock = vi.spyOn(api, 'threadDetail').mockResolvedValueOnce(updatedDetail)

    let latestState!: ReturnType<typeof useEngine>
    render(<Harness onState={state => { latestState = state }} />)

    await waitFor(() => expect(latestState.snapshot?.selected?.thread.title).toBe('First'))
    expect(snapshotMock).toHaveBeenCalledTimes(1)
    expect(capturedOptions?.getInitialSeq?.()).toBe(21)

    // Incremental refresh for the currently selected thread uses threadDetail only (no extra snapshot call).
    await act(async () => {
      capturedHandlers?.refresh({ scope: 'thread', threadId: 't1' })
    })
    await waitFor(() => expect(latestState.snapshot?.selected?.thread.title).toBe('First Updated'))
    expect(threadDetailMock).toHaveBeenCalledTimes(1)
    expect(threadDetailMock).toHaveBeenCalledWith('t1', expect.any(AbortSignal))
    expect(snapshotMock).toHaveBeenCalledTimes(1)

    // Thread hint for a non-selected thread triggers a full snapshot so sidebar badges stay fresh.
    await act(async () => {
      capturedHandlers?.refresh({ scope: 'thread', threadId: 't2' })
    })
    await waitFor(() => expect(snapshotMock).toHaveBeenCalledTimes(2))
    expect(threadDetailMock).toHaveBeenCalledTimes(1)

    // 404 on threadDetail cleanly falls back to full snapshot.
    threadDetailMock.mockRejectedValueOnce(new ApiError(404, 'NOT_FOUND', 'thread missing'))
    await act(async () => {
      capturedHandlers?.refresh({ scope: 'thread', threadId: 't1' })
    })
    await waitFor(() => expect(snapshotMock).toHaveBeenCalledTimes(3))
    expect(threadDetailMock).toHaveBeenCalledTimes(2)
  })
})
