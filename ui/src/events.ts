type Events = {
  connection: (online: boolean) => void
  refresh: () => void
  delta: (run: string, text: string) => void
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
    const { run_id, delta } = JSON.parse(event.data)
    if (run_id && typeof delta === 'string') events.delta(run_id, delta)
  })
  return () => {
    window.clearTimeout(timer)
    source.close()
  }
}
