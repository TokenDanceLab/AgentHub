import { afterEach, expect, test, vi } from 'vitest'
import { api } from '../src/lib/api'
import { subscribe } from '../src/lib/events'

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

class Stream extends EventTarget {
  static current: Stream
  onopen?: () => void
  onerror?: () => void
  close = vi.fn()
  constructor(public url: string) {
    super()
    Stream.current = this
  }
  emit(kind: string, data: object = {}) {
    this.dispatchEvent(new MessageEvent(kind, { data: JSON.stringify(data) }))
  }
}

test('POSTs use same-origin CSRF and typed errors preserve engine details', async () => {
  const fetch = vi.fn().mockResolvedValue(Response.json({
    code: 'WORK_BUSY', message: 'Conflict', details: { work_id: 'w' },
  }, { status: 409 }))
  vi.stubGlobal('fetch', fetch)
  await expect(api.capture('w')).rejects.toMatchObject({ status: 409, code: 'WORK_BUSY',
    message: 'Conflict', details: { work_id: 'w' } })
  expect(fetch.mock.calls[0]).toEqual(['/v2/works/w/revisions', expect.objectContaining({
    mode: 'same-origin', redirect: 'error', headers: { 'Content-Type': 'application/json', 'X-AgentHub-CSRF': '1' },
    body: '{}',
  })])
})

test('EventSource merges changes over 50ms, forwards deltas immediately and closes cleanly', () => {
  vi.stubGlobal('EventSource', Stream)
  vi.useFakeTimers()
  const handlers = { refresh: vi.fn(), connection: vi.fn(), delta: vi.fn() }
  const close = subscribe(handlers)
  const stream = Stream.current
  expect(stream.url).toBe('/v2/events')
  stream.onopen?.()
  stream.emit('change')
  vi.advanceTimersByTime(25)
  stream.emit('delta', { run_id: 'run', delta: 'next' })
  stream.emit('delta', { run_id: 'run', event_type: 'run.tool_call', summary: 'edit cache.go', seq: 2 })
  stream.emit('change')
  expect(handlers.delta).toHaveBeenCalledWith('run', 'next')
  expect(handlers.delta).toHaveBeenCalledWith('run', '[tool_call] edit cache.go\n', 2)
  vi.advanceTimersByTime(49)
  expect(handlers.refresh).not.toHaveBeenCalled()
  vi.advanceTimersByTime(1)
  expect(handlers.refresh).toHaveBeenCalledOnce()
  close()
  expect(stream.close).toHaveBeenCalledOnce()
})
