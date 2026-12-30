type Events = {
  connection: (online: boolean) => void
  refresh: () => void
  delta: (run: string, text: string, seq?: number) => void
}

export function subscribe(events: Events) {
  const source = new EventSource('/v2/events')
  let timer: number | undefined
  function refreshSoon() {
    window.clearTimeout(timer)
    timer = window.setTimeout(events.refresh, 50)
  }
  source.onopen = () => {
    events.connection(true)
    refreshSoon()
  }
  source.onerror = () => {
    events.connection(false)
    // EventSource hides HTTP status. Read the snapshot to detect expired cookies.
    refreshSoon()
  }
  source.addEventListener('change', refreshSoon)
  source.addEventListener('delta', event => {
    const { run_id, delta, summary, event_type, seq } = JSON.parse(event.data)
    if (!run_id) return
    const text = typeof delta === 'string' && delta ? delta
      : typeof summary === 'string' && summary
        ? `[${typeof event_type === 'string' ? event_type.replace(/^run\./, '') : 'event'}] ${summary}\n`
        : ''
    if (!text) return
    if (typeof seq === 'number' && seq > 0) events.delta(run_id, text, seq)
    else events.delta(run_id, text)
  })
  return () => {
    window.clearTimeout(timer)
    source.close()
  }
}
