// Single-owner SSE connection supervisor per environment.
// Owns jittered capped exponential backoff, cursor-tracked reconnect replay,
// foreground health probing, and clean separation between transport health and snapshot freshness.
import type {
  HealthStatus,
  RefreshHint,
  RunItem,
  StreamChangeEvent,
  StreamDeltaEvent,
  StreamResetEvent,
} from '@/types/protocol'
import type { TransportConfig } from './client'

export type TransportHealth = 'connecting' | 'connected' | 'reconnecting' | 'offline'

export type StreamHandlers = {
  connection: (online: boolean) => void
  onHealth?: (state: TransportHealth) => void
  refresh: (hint?: RefreshHint) => void
  delta: (run: string, text: string, seq?: number, item?: RunItem) => void
  event?: (ev: StreamDeltaEvent) => void
  onReset?: (ev: StreamResetEvent) => void
}

const THREAD_SCOPED_EVENT_PREFIXES = [
  'run.',
  'interaction.',
  'revision.',
  'check.',
  'decision.',
  'delivery.',
] as const

const THREAD_SCOPED_EXACT_EVENTS = new Set([
  'thread.queue_updated',
  'thread.updated',
  'thread.delegation_settled',
])

function isThreadScopedEventType(eventType: string): boolean {
  if (!eventType) return false
  if (THREAD_SCOPED_EXACT_EVENTS.has(eventType)) return true
  return THREAD_SCOPED_EVENT_PREFIXES.some(prefix => eventType.startsWith(prefix))
}

function parsePositiveSeq(value: unknown): number | undefined {
  if (typeof value === 'number') {
    return Number.isSafeInteger(value) && value > 0 ? value : undefined
  }
  if (typeof value === 'string') {
    const trimmed = value.trim()
    if (!/^\d+$/.test(trimmed)) return undefined
    const parsed = Number(trimmed)
    return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : undefined
  }
  return undefined
}

export function classifyChangeEvent(raw: string): { hint: RefreshHint; seq?: number } {
  if (!raw) return { hint: { scope: 'full' } }
  try {
    const parsed = JSON.parse(raw) as StreamChangeEvent
    if (!parsed || typeof parsed !== 'object') {
      return { hint: { scope: 'full' } }
    }
    const seq = parsePositiveSeq(parsed.seq)
    const threadId = typeof parsed.thread_id === 'string' ? parsed.thread_id.trim() : ''
    const eventType = typeof parsed.event_type === 'string' ? parsed.event_type : ''
    const hint: RefreshHint = threadId && isThreadScopedEventType(eventType)
      ? { scope: 'thread', threadId }
      : { scope: 'full' }
    return seq !== undefined ? { hint, seq } : { hint }
  } catch {
    return { hint: { scope: 'full' } }
  }
}

export function coalesceRefreshHint(pending: RefreshHint | null, incoming: RefreshHint): RefreshHint {
  if (!pending) return incoming
  if (pending.scope === 'full' || incoming.scope === 'full') {
    return { scope: 'full' }
  }
  if (pending.threadId === incoming.threadId) {
    return pending
  }
  return { scope: 'full' }
}

export function computeBackoffMs(attempt: number, random: () => number = Math.random): number {
  const base = Math.min(4000, 300 * 2 ** Math.min(Math.max(0, attempt), 4))
  const jitter = Math.round(base * 0.25 * random())
  return Math.min(5000, base + jitter)
}

export type SupervisorOptions = {
  getConfig: () => Readonly<TransportConfig>
  probeHealth?: (signal?: AbortSignal) => Promise<boolean | HealthStatus>
  getInitialSeq?: () => number
  handlers: StreamHandlers
}

export function createConnectionSupervisor({
  getConfig,
  probeHealth,
  getInitialSeq,
  handlers,
}: SupervisorOptions): () => void {
  let closed = false
  let refreshTimer: ReturnType<typeof setTimeout> | undefined
  let retryTimer: ReturnType<typeof setTimeout> | undefined
  let pendingHint: RefreshHint | null = null
  let controller: AbortController | null = null
  let eventSource: EventSource | null = null
  let attempt = 0
  let online = false
  let lastEventSeq = 0

  function setHealth(next: TransportHealth) {
    online = next === 'connected'
    handlers.onHealth?.(next)
    handlers.connection(online)
  }

  function syncCursorFromInitial(): number {
    const initial = parsePositiveSeq(getInitialSeq?.())
    if (initial !== undefined && initial > lastEventSeq) {
      lastEventSeq = initial
    }
    return lastEventSeq
  }

  function advanceCursor(seq: number | undefined) {
    if (seq !== undefined && seq > lastEventSeq) {
      lastEventSeq = seq
    }
  }

  function scheduleRefresh(hint: RefreshHint = { scope: 'full' }) {
    if (closed) return
    pendingHint = coalesceRefreshHint(pendingHint, hint)
    globalThis.clearTimeout(refreshTimer)
    refreshTimer = globalThis.setTimeout(() => {
      refreshTimer = undefined
      const nextHint = pendingHint ?? { scope: 'full' }
      pendingHint = null
      if (!closed) handlers.refresh(nextHint)
    }, 50)
  }

  function dispatchSSEFrame(eventName: string, data: string, frameId?: string) {
    if (eventName === 'change') {
      const { hint, seq: payloadSeq } = classifyChangeEvent(data)
      advanceCursor(payloadSeq)
      advanceCursor(parsePositiveSeq(frameId))
      scheduleRefresh(hint)
      return
    }
    if (eventName === 'reset') {
      let parsed: StreamResetEvent = { kind: 'reset' }
      if (data) {
        try {
          const obj = JSON.parse(data) as StreamResetEvent
          if (obj && typeof obj === 'object') {
            parsed = obj
          }
        } catch {
          // Keep default reset event on malformed payload.
        }
      }
      advanceCursor(parsePositiveSeq(parsed.seq))
      advanceCursor(parsePositiveSeq(frameId))
      handlers.onReset?.(parsed)
      scheduleRefresh({ scope: 'full' })
      return
    }
    // NEVER advance lastEventSeq for delta frames: delta.seq is per-run, not global event seq.
    if (eventName !== 'delta' || !data) return
    try {
      const parsed = JSON.parse(data) as StreamDeltaEvent
      if (!parsed.run_id) return
      const text =
        typeof parsed.delta === 'string' && parsed.delta
          ? parsed.delta
          : typeof parsed.summary === 'string' && parsed.summary
            ? `[${typeof parsed.event_type === 'string' ? parsed.event_type.replace(/^run\./, '') : 'event'}] ${parsed.summary}\n`
            : ''
      if (!text && !parsed.item) return
      handlers.event?.(parsed)
      const seq = typeof parsed.seq === 'number' && parsed.seq > 0 ? parsed.seq : undefined
      if (parsed.item !== undefined) {
        handlers.delta(parsed.run_id, text, seq, parsed.item)
      } else if (seq !== undefined) {
        handlers.delta(parsed.run_id, text, seq)
      } else {
        handlers.delta(parsed.run_id, text)
      }
    } catch {
      // Ignore malformed frame payload and keep stream open.
    }
  }

  function teardownStream() {
    globalThis.clearTimeout(retryTimer)
    retryTimer = undefined
    if (controller) {
      controller.abort()
      controller = null
    }
    if (eventSource) {
      eventSource.close()
      eventSource = null
    }
  }

  function startEventSource() {
    const connectSince = syncCursorFromInitial()
    const url = connectSince > 0 ? `/api/v1/events?since=${connectSince}` : '/api/v1/events'
    const source = new EventSource(url)
    eventSource = source
    let hasReceivedCursorId = connectSince > 0
    let openedOnce = false
    source.onopen = () => {
      if (closed) return
      attempt = 0
      setHealth('connected')
      if (!openedOnce) {
        openedOnce = true
        if (connectSince === 0) {
          scheduleRefresh({ scope: 'full' })
        }
      } else if (!hasReceivedCursorId && syncCursorFromInitial() === 0) {
        scheduleRefresh({ scope: 'full' })
      }
    }
    source.onerror = () => {
      if (closed) return
      setHealth('reconnecting')
      if (!hasReceivedCursorId) {
        scheduleRefresh({ scope: 'full' })
      }
    }
    source.addEventListener('change', (event) => {
      const msg = event as MessageEvent<string>
      if (parsePositiveSeq(msg.lastEventId) !== undefined) {
        hasReceivedCursorId = true
      }
      dispatchSSEFrame('change', typeof msg.data === 'string' ? msg.data : '', msg.lastEventId)
    })
    source.addEventListener('reset', (event) => {
      const msg = event as MessageEvent<string>
      if (parsePositiveSeq(msg.lastEventId) !== undefined) {
        hasReceivedCursorId = true
      }
      dispatchSSEFrame('reset', typeof msg.data === 'string' ? msg.data : '', msg.lastEventId)
    })
    source.addEventListener('delta', (event) => {
      const msg = event as MessageEvent<string>
      dispatchSSEFrame('delta', typeof msg.data === 'string' ? msg.data : '', msg.lastEventId)
    })
  }

  async function startFetchStream() {
    if (closed) return
    const { baseURL, bearerToken } = getConfig()
    const base = baseURL.replace(/\/$/, '')
    const connectSince = syncCursorFromInitial()
    const abort = new AbortController()
    controller = abort
    const headers: Record<string, string> = { Accept: 'text/event-stream' }
    if (bearerToken) {
      headers['Authorization'] = `Bearer ${bearerToken}`
    }
    if (connectSince > 0) {
      headers['Last-Event-ID'] = String(connectSince)
    }
    const url = connectSince > 0
      ? `${base}/api/v1/events?since=${connectSince}`
      : `${base}/api/v1/events`
    try {
      const response = await fetch(url, {
        mode: base ? 'cors' : 'same-origin',
        redirect: 'error',
        headers,
        signal: abort.signal,
      })
      if (closed) return
      if (!response.ok || !response.body) {
        throw new Error(`SSE HTTP ${response.status}`)
      }
      attempt = 0
      setHealth('connected')
      if (connectSince === 0) {
        scheduleRefresh({ scope: 'full' })
      }

      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      let currentEvent = 'message'
      let currentId = ''
      let dataLines: string[] = []

      while (!closed) {
        const { done, value } = await reader.read()
        if (closed || done) break
        buffer += decoder.decode(value, { stream: true })
        const lines = buffer.split(/\r?\n/)
        buffer = lines.pop() ?? ''
        for (const line of lines) {
          if (line === '') {
            if (dataLines.length > 0 || currentEvent === 'change' || currentEvent === 'reset') {
              dispatchSSEFrame(currentEvent, dataLines.join('\n'), currentId)
            }
            currentEvent = 'message'
            currentId = ''
            dataLines = []
          } else if (line.startsWith(':')) {
            continue
          } else if (line.startsWith('event:')) {
            currentEvent = line.slice(6).trim()
          } else if (line.startsWith('id:')) {
            const val = line.slice(3).trim()
            if (!val.includes('\0')) {
              currentId = val
            }
          } else if (line.startsWith('data:')) {
            dataLines.push(line.slice(5).trimStart())
          }
        }
      }
    } catch {
      if (closed) return
    }
    if (closed || controller !== abort) return
    setHealth('reconnecting')
    if (syncCursorFromInitial() === 0) {
      scheduleRefresh({ scope: 'full' })
    }
    const delay = computeBackoffMs(attempt++)
    retryTimer = globalThis.setTimeout(() => {
      void startFetchStream()
    }, delay)
  }

  function startStream() {
    teardownStream()
    const { bearerToken, baseURL } = getConfig()
    if (!bearerToken && !baseURL && typeof EventSource !== 'undefined') {
      startEventSource()
    } else {
      void startFetchStream()
    }
  }

  // Probe the existing session before reconnecting on foreground/network wakeup
  // so healthy loopback or remote streams are never torn down unnecessarily.
  async function handleWakeup() {
    if (closed) return
    if (probeHealth) {
      const result = await probeHealth().catch(() => false as const)
      if (closed) return
      const ok = typeof result === 'boolean' ? result : !!result?.ok
      if (ok && online) {
        const cursor = syncCursorFromInitial()
        if (
          typeof result === 'object' &&
          result !== null &&
          typeof result.seq === 'number' &&
          cursor > 0 &&
          result.seq <= cursor
        ) {
          return
        }
        scheduleRefresh({ scope: 'full' })
        return
      }
      if (!ok) {
        setHealth('reconnecting')
        scheduleRefresh({ scope: 'full' })
        startStream()
        return
      }
    }
    if (!online) {
      startStream()
    } else {
      scheduleRefresh({ scope: 'full' })
    }
  }

  const onVisibility = () => {
    if (typeof document !== 'undefined' && document.visibilityState === 'visible') {
      void handleWakeup()
    }
  }
  const onOnline = () => {
    void handleWakeup()
  }

  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', onVisibility)
  }
  if (typeof globalThis.addEventListener === 'function') {
    globalThis.addEventListener('online', onOnline)
  }

  startStream()

  return () => {
    closed = true
    pendingHint = null
    globalThis.clearTimeout(refreshTimer)
    teardownStream()
    if (typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', onVisibility)
    }
    if (typeof globalThis.removeEventListener === 'function') {
      globalThis.removeEventListener('online', onOnline)
    }
  }
}
