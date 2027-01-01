// Single-owner SSE connection supervisor per environment.
// Owns jittered capped exponential backoff, foreground health probing, and
// clean separation between transport health and snapshot freshness.
import type { RunItem, StreamDeltaEvent } from '@/types/protocol'
import type { TransportConfig } from './client'

export type TransportHealth = 'connecting' | 'connected' | 'reconnecting' | 'offline'

export type StreamHandlers = {
  connection: (online: boolean) => void
  onHealth?: (state: TransportHealth) => void
  refresh: () => void
  delta: (run: string, text: string, seq?: number, item?: RunItem) => void
  event?: (ev: StreamDeltaEvent) => void
}

export function computeBackoffMs(attempt: number, random: () => number = Math.random): number {
  const base = Math.min(4000, 300 * 2 ** Math.min(Math.max(0, attempt), 4))
  const jitter = Math.round(base * 0.25 * random())
  return Math.min(5000, base + jitter)
}

function dispatchSSEFrame(
  eventName: string,
  data: string,
  handlers: StreamHandlers,
  refreshSoon: () => void,
) {
  if (eventName === 'change') {
    refreshSoon()
    return
  }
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

export type SupervisorOptions = {
  getConfig: () => Readonly<TransportConfig>
  probeHealth?: (signal?: AbortSignal) => Promise<boolean>
  handlers: StreamHandlers
}

export function createConnectionSupervisor({ getConfig, probeHealth, handlers }: SupervisorOptions): () => void {
  let closed = false
  let refreshTimer: ReturnType<typeof setTimeout> | undefined
  let retryTimer: ReturnType<typeof setTimeout> | undefined
  let controller: AbortController | null = null
  let eventSource: EventSource | null = null
  let attempt = 0
  let online = false

  function setHealth(next: TransportHealth) {
    online = next === 'connected'
    handlers.onHealth?.(next)
    handlers.connection(online)
  }

  function refreshSoon() {
    if (closed) return
    globalThis.clearTimeout(refreshTimer)
    refreshTimer = globalThis.setTimeout(() => {
      if (!closed) handlers.refresh()
    }, 50)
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
    const source = new EventSource('/api/v1/events')
    eventSource = source
    source.onopen = () => {
      if (closed) return
      attempt = 0
      setHealth('connected')
      refreshSoon()
    }
    source.onerror = () => {
      if (closed) return
      setHealth('reconnecting')
      refreshSoon()
    }
    source.addEventListener('change', refreshSoon)
    source.addEventListener('delta', (event) => {
      dispatchSSEFrame('delta', (event as MessageEvent<string>).data, handlers, refreshSoon)
    })
  }

  async function startFetchStream() {
    if (closed) return
    const { baseURL, bearerToken } = getConfig()
    const base = baseURL.replace(/\/$/, '')
    const abort = new AbortController()
    controller = abort
    const headers: Record<string, string> = { Accept: 'text/event-stream' }
    if (bearerToken) {
      headers['Authorization'] = `Bearer ${bearerToken}`
    }
    try {
      const response = await fetch(`${base}/api/v1/events`, {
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
      refreshSoon()

      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      let currentEvent = 'message'
      let dataLines: string[] = []

      while (!closed) {
        const { done, value } = await reader.read()
        if (closed || done) break
        buffer += decoder.decode(value, { stream: true })
        const lines = buffer.split(/\r?\n/)
        buffer = lines.pop() ?? ''
        for (const line of lines) {
          if (line === '') {
            if (dataLines.length > 0) {
              dispatchSSEFrame(currentEvent, dataLines.join('\n'), handlers, refreshSoon)
            }
            currentEvent = 'message'
            dataLines = []
          } else if (line.startsWith(':')) {
            continue
          } else if (line.startsWith('event:')) {
            currentEvent = line.slice(6).trim()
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
    refreshSoon()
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
      const ok = await probeHealth().catch(() => false)
      if (closed) return
      if (ok && online) {
        refreshSoon()
        return
      }
      if (!ok) {
        setHealth('reconnecting')
        startStream()
        return
      }
    }
    if (!online) {
      startStream()
    } else {
      refreshSoon()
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
