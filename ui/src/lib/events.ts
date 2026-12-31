import { getTransport, type RunItem } from './api'

export type StreamDeltaEvent = {
  run_id: string
  event_type: string
  delta?: string
  summary?: string
  seq?: number
  item?: RunItem
}

export type StreamHandlers = {
  connection: (online: boolean) => void
  refresh: () => void
  delta: (run: string, text: string, seq?: number, item?: RunItem) => void
  event?: (ev: StreamDeltaEvent) => void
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

function subscribeWithEventSource(handlers: StreamHandlers, refreshSoon: () => void) {
  const source = new EventSource('/v2/events')
  source.onopen = () => {
    handlers.connection(true)
    refreshSoon()
  }
  source.onerror = () => {
    handlers.connection(false)
    refreshSoon()
  }
  source.addEventListener('change', refreshSoon)
  source.addEventListener('delta', (event) => {
    dispatchSSEFrame('delta', (event as MessageEvent<string>).data, handlers, refreshSoon)
  })
  return () => {
    source.close()
  }
}

function subscribeWithFetchStream(handlers: StreamHandlers, refreshSoon: () => void) {
  let closed = false
  let controller: AbortController | null = null
  let retryTimer: number | undefined
  let attempt = 0

  async function connect() {
    if (closed) return
    const { baseURL, bearerToken } = getTransport()
    controller = new AbortController()
    const headers: Record<string, string> = { Accept: 'text/event-stream' }
    if (bearerToken) {
      headers['Authorization'] = `Bearer ${bearerToken}`
    }
    try {
      const response = await fetch(`${baseURL}/v2/events`, {
        mode: baseURL ? 'cors' : 'same-origin',
        redirect: 'error',
        headers,
        signal: controller.signal,
      })
      if (closed) return
      if (!response.ok || !response.body) {
        throw new Error(`SSE HTTP ${response.status}`)
      }
      attempt = 0
      handlers.connection(true)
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
    if (closed) return
    handlers.connection(false)
    refreshSoon()
    const delay = Math.min(4000, 300 * 2 ** Math.min(attempt++, 4))
    retryTimer = window.setTimeout(connect, delay)
  }

  void connect()

  return () => {
    closed = true
    window.clearTimeout(retryTimer)
    controller?.abort()
  }
}

export function subscribe(handlers: StreamHandlers) {
  let timer: number | undefined
  function refreshSoon() {
    window.clearTimeout(timer)
    timer = window.setTimeout(handlers.refresh, 50)
  }
  const { bearerToken, baseURL } = getTransport()
  const stop =
    bearerToken || baseURL
      ? subscribeWithFetchStream(handlers, refreshSoon)
      : typeof EventSource !== 'undefined'
        ? subscribeWithEventSource(handlers, refreshSoon)
        : subscribeWithFetchStream(handlers, refreshSoon)

  return () => {
    window.clearTimeout(timer)
    stop()
  }
}
