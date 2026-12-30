import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError, type EngineSnapshot } from './api'
import { ControlsContext } from './controls'
import { subscribe } from './events'
import { WorkRail } from './WorkRail'
import { RunPane } from './RunPane'
import { ReviewPane } from './ReviewPane'

export function Cockpit({ unauthorized }: { unauthorized: () => void }) {
  const [snapshot, setSnapshot] = useState<EngineSnapshot>()
  const [online, setOnline] = useState(false)
  const [fresh, setFresh] = useState(false)
  const connected = useRef(false)
  const [notice, setNotice] = useState('')
  const [moved, setMoved] = useState(false)
  const [busy, setBusy] = useState<string[]>([])
  const selection = useRef('')
  const pending = useRef<AbortController | null>(null)
  const stream = useRef<(run: string, text: string, seq?: number) => void>(() => {})

  const report = useCallback((error: unknown) => {
    if (error instanceof ApiError) {
      if (error.status === 401) {
        pending.current?.abort()
        return unauthorized()
      }
      if (error.code === 'TARGET_MOVED') setMoved(true)
      const hints: Record<string, string> = {
        STALE_REVISION: 'Revision is stale. Review the latest changes and run checks again.',
        INTERACTION_CLOSED: 'This request has already closed.',
        TARGET_MOVED: 'Target branch moved. Sync Base and verify the new revision.',
        APPROVAL_REQUIRED: 'Choose the approved delivery mode, or modify the worktree before capturing and approving a new revision.',
      }
      setNotice(error.code + ' · ' + (hints[error.code] ?? error.message))
    } else {
      setNotice(error instanceof Error ? error.message : 'Could not reach the local engine.')
    }
  }, [unauthorized])

  const refresh = useCallback(async (work = selection.current) => {
    pending.current?.abort()
    const controller = new AbortController()
    pending.current = controller
    const { signal } = controller
    try {
      let next = await api.snapshot(work, signal)
      if (!work && !next.selected && next.works?.length) {
        next = await api.snapshot(next.works[0].work_id, signal)
      }
      if (signal.aborted) return
      selection.current = next.selected?.work.work_id ?? ''
      setSnapshot(next)
      setFresh(connected.current)
    } catch (error) {
      if (!signal.aborted) {
        setFresh(false)
        report(error)
      }
    }
  }, [report])

  function select(work: string) {
    selection.current = work
    setNotice('')
    if (work !== snapshot?.selected?.work.work_id) setMoved(false)
    setFresh(false)
    void refresh()
  }

  useEffect(() => {
    void refresh()
    const close = subscribe({
      connection: value => {
        connected.current = value
        setFresh(false)
        setOnline(value)
      },
      refresh,
      delta: (run, text, seq) => stream.current(run, text, seq),
    })
    return () => {
      close()
      pending.current?.abort()
    }
  }, [refresh])

  const locked = (key: string) => !online || !fresh || busy.includes(key)
  async function submit(key: string, command: () => Promise<unknown>) {
    if (locked(key)) return false
    const work = selection.current
    setBusy(keys => [...keys, key])
    setNotice('')
    try {
      await command()
      if (key === 'sync' && selection.current === work) setMoved(false)
      return true
    } catch (error) {
      if (selection.current === work || (error instanceof ApiError && error.status === 401)) report(error)
      return false
    } finally {
      // Refresh even on conflict or a lost response. Never replay a write.
      if (selection.current === work && !pending.current?.signal.aborted) {
        setFresh(false)
        await refresh()
      }
      setBusy(keys => keys.filter(k => k !== key))
    }
  }

  const detail = snapshot?.selected
  return <ControlsContext.Provider value={{ locked, submit, report, moved, online, refresh }}>
    {!online && <div className="banner" role="status">Reconnecting to the local engine… Writes paused.</div>}
    {notice && <div role="alert" className="banner row">
      <span>{notice}</span>
      {!fresh && <button onClick={() => void refresh()}>Refresh</button>}
      <button className="end" onClick={() => setNotice('')}>Dismiss</button>
    </div>}
    {snapshot ? <main className="cockpit">
      <WorkRail snapshot={snapshot} select={select} />
      {detail ? <>
        <RunPane key={detail.work.work_id} detail={detail} harnesses={snapshot.harnesses ?? []} stream={stream} />
        <ReviewPane key={'review-' + detail.work.work_id} detail={detail} templates={snapshot.check_templates ?? []} />
      </> : <div className="center welcome">
        <h1>Start a review</h1>
        <p>{snapshot.repos?.length ? 'Create a worktree with New Work.' : 'Register a local Git repository to create your first worktree.'}</p>
      </div>}
    </main> : <div className="center">Connecting to AgentHub…</div>}
  </ControlsContext.Provider>
}
