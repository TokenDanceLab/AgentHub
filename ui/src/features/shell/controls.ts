import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { api, ApiError, type EngineSnapshot } from '@/lib/api'
import { subscribe } from '@/lib/events'
import type { DeltaEnvelope } from '@/types/workbench'

export function useEngine(initial: string, unauthorized: () => void, restoredThread?: string) {
  const [snapshot, setSnapshot] = useState<EngineSnapshot>()
  const [notice, setNotice] = useState('')
  const [conflict, setConflict] = useState<{ thread: string; revision?: string; code: string }>()
  const [online, setOnline] = useState(false)
  const [reconnecting, setReconnecting] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [liveDelta, setDelta] = useState<DeltaEnvelope | null>(null)
  const [draftProjectID, setDraftProjectID] = useState('')
  const selection = useRef(initial)
  const preferred = useRef(restoredThread)
  const connection = useRef(false)
  const everConnected = useRef(false)
  const reconnectTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const writing = useRef(false)
  const pending = useRef<AbortController | null>(null)
  const current = useRef<EngineSnapshot['selected']>(undefined)
  const drafting = useRef(false)

  const scheduleReconnecting = useCallback((disconnected: boolean) => {
    globalThis.clearTimeout(reconnectTimer.current)
    if (!disconnected) {
      setReconnecting(false)
      return
    }
    if (!everConnected.current) return
    reconnectTimer.current = globalThis.setTimeout(() => {
      if (!connection.current) setReconnecting(true)
    }, 1500)
  }, [])

  const report = useCallback((error: unknown, revision = current.current?.revisions?.at(-1)?.revision_id) => {
    if (error instanceof ApiError) {
      if (error.status === 401) return unauthorized()
      if (['STALE_REVISION', 'TARGET_MOVED'].includes(error.code)) {
        const rejected = typeof error.details?.revision_id === 'string' ? error.details.revision_id : revision
        if (rejected !== current.current?.revisions?.at(-1)?.revision_id) return
        setConflict({ thread: selection.current, revision: rejected, code: error.code })
      }
      setNotice(error.message || error.code)
    } else {
      setNotice(error instanceof Error ? error.message : 'Could not reach the local engine.')
    }
  }, [unauthorized])

  const refresh = useCallback(async () => {
    pending.current?.abort()
    const controller = new AbortController()
    pending.current = controller
    const { signal } = controller
    try {
      const thread = drafting.current ? '' : selection.current
      let next = await api.snapshot(thread, signal)
      if (signal.aborted) return
      if (!drafting.current) {
        const restored = preferred.current && next.threads?.find(t => t.thread_id === preferred.current)
        const target = restored || (!thread && !next.selected && next.threads?.[0])
        if (target && target.thread_id !== next.selected?.thread.thread_id) {
          next = await api.snapshot(target.thread_id, signal)
        }
      }
      if (signal.aborted) return
      preferred.current = undefined
      current.current = next.selected
      selection.current = next.selected?.thread.thread_id ?? ''
      setSnapshot(next)
      setSyncing(false)
      if (connection.current) {
        everConnected.current = true
        setOnline(true)
        scheduleReconnecting(false)
      }
    } catch (error) {
      if (!signal.aborted) {
        setSyncing(false)
        setOnline(false)
        scheduleReconnecting(true)
        report(error)
      }
    }
  }, [report, scheduleReconnecting])

  useEffect(() => {
    let id = 0
    let eventType: string | undefined
    void refresh()
    const stop = subscribe({
      connection(value) {
        connection.current = value
        if (value) {
          everConnected.current = true
          setOnline(true)
          scheduleReconnecting(false)
        } else {
          setOnline(false)
          scheduleReconnecting(true)
        }
      },
      refresh,
      event(ev) { eventType = ev.event_type },
      delta(run, text, seq, item) {
        if (current.current?.runs?.some(r => r.run_id === run)) {
          flushSync(() => setDelta({ run, text, seq, eventType, item, id: ++id }))
        }
      },
    })
    return () => {
      stop()
      globalThis.clearTimeout(reconnectTimer.current)
      pending.current?.abort()
    }
  }, [refresh, scheduleReconnecting])

  function select(thread: string, message = '') {
    drafting.current = false
    setDraftProjectID('')
    selection.current = thread
    setNotice(message)
    setDelta(null)
    setSyncing(true)
    void refresh()
  }

  function startDraft(projectID: string) {
    drafting.current = true
    selection.current = ''
    current.current = undefined
    setDraftProjectID(projectID)
    setNotice('')
    setDelta(null)
    setSyncing(true)
    void refresh()
  }

  async function submit(command: () => Promise<unknown>) {
    if (!online || writing.current || !connection.current) return false
    const thread = selection.current
    const revision = snapshot?.selected?.revisions?.at(-1)?.revision_id
    writing.current = true
    setBusy(true)
    setNotice('')
    try {
      await command()
      return true
    } catch (error) {
      if (thread === selection.current || (error instanceof ApiError && error.status === 401)) {
        report(error, revision)
      }
      return false
    } finally {
      if (selection.current === thread && !pending.current?.signal.aborted) {
        setSyncing(true)
        await refresh()
      }
      writing.current = false
      setBusy(false)
    }
  }

  const detail = snapshot?.selected
  const latest = detail?.revisions?.at(-1)
  const issue = conflict && conflict.thread === detail?.thread.thread_id &&
    conflict.revision === latest?.revision_id ? conflict.code : ''

  return {
    snapshot,
    online,
    reconnecting,
    busy,
    notice,
    liveDelta,
    draftProjectID,
    select,
    startDraft,
    refresh,
    report,
    submit,
    dismiss: () => setNotice(''),
    locked: busy || syncing || !online,
    stale: latest?.state === 'stale' || issue === 'STALE_REVISION',
    moved: issue === 'TARGET_MOVED',
    sync: () => submit(async () => {
      await api.syncBase(detail!.thread.thread_id)
      setConflict(undefined)
    }),
  }
}

export const Engine = createContext<ReturnType<typeof useEngine> | null>(null)
export const useControls = () => useContext(Engine)!
