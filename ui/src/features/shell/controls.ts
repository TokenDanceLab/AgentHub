import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import {
  api,
  ApiError,
  type EngineSnapshot,
  type RefreshHint,
  type Run,
  type Thread,
  type ThreadDetail,
  type ThreadSummary,
} from '@/lib/api'
import { subscribe } from '@/lib/events'
import { i18nStore, translate } from '@/i18n'
import type { DeltaEnvelope } from '@/types/workbench'

function normalizeWorkspaceFolder(path: string): string {
  const slashed = path.trim().replaceAll('\\', '/')
  const windows = /^[a-z]:\//i.test(slashed) || slashed.startsWith('//')
  let value = slashed.startsWith('//')
    ? '//' + slashed.slice(2).replace(/\/{2,}/g, '/')
    : slashed.replace(/\/{2,}/g, '/')
  if (value.endsWith('/') && !/^[a-z]:\/$/i.test(value) && value !== '/' && value !== '//') {
    value = value.replace(/\/+$/, '')
  }
  return windows ? value.toLowerCase() : value
}

export function sameWorkspaceFolder(left: string, right: string): boolean {
  const a = normalizeWorkspaceFolder(left)
  const b = normalizeWorkspaceFolder(right)
  return !!a && a === b
}

function deriveThreadSummary(detail: ThreadDetail, previous?: ThreadSummary): ThreadSummary {
  const runs = detail.runs ?? []
  const latestAgent = runs
    .filter(r => r.kind === 'agent')
    .reduce<Run | undefined>((best, item) => (!best || item.attempt > best.attempt ? item : best), undefined)
  const harnessId = latestAgent?.harness_id || previous?.harness_id

  let badge: string
  if ((detail.deliveries ?? []).some(d => d.state === 'uncertain')) {
    badge = 'uncertain'
  } else if (
    runs.some(r => (r.resource_state === 'active' || r.resource_state === 'draining') && r.kind === 'agent' && r.state === 'waiting_interaction') ||
    (detail.interactions ?? []).some(i => i.state === 'pending')
  ) {
    badge = 'waiting_interaction'
  } else if (runs.some(r => r.resource_state === 'active' && r.kind === 'check')) {
    badge = 'checking'
  } else if (runs.some(r => r.resource_state === 'active' || r.resource_state === 'draining')) {
    badge = 'running'
  } else if (
    detail.thread.state !== 'settled' &&
    latestAgent &&
    (latestAgent.state === 'failed' || latestAgent.state === 'cancelled' || latestAgent.state === 'interrupted')
  ) {
    badge = latestAgent.error_code === 'REVISION_CAPTURE_FAILED' ? 'capture_failed' : latestAgent.state
  } else if (detail.thread.state === 'settled') {
    badge = 'settled'
  } else {
    const latestRev = detail.revisions?.at(-1)
    if (latestRev) {
      let revBadge: string = latestRev.state === 'approved' ? 'verified' : latestRev.state
      if (
        (revBadge === 'verified' || revBadge === 'draft' || revBadge === 'check_failed') &&
        detail.review &&
        detail.review.revision_id === latestRev.revision_id
      ) {
        if ((detail.review.rerun_checks?.length ?? 0) > 0) {
          revBadge = 'rerun_required'
        } else if (revBadge === 'verified' && !detail.review.checks_passed) {
          revBadge = 'check_failed'
        }
      }
      badge = revBadge
    } else {
      badge = detail.thread.state
    }
  }

  return harnessId ? { badge, harness_id: harnessId } : { badge }
}

export function mergeThreadDetailIntoSnapshot(
  prev: EngineSnapshot,
  detail: ThreadDetail,
  selectedThreadId?: string,
): EngineSnapshot | null {
  if (!prev.threads) return null
  const threadId = detail.thread.thread_id
  const index = prev.threads.findIndex(item => item.thread_id === threadId)
  if (index === -1) return null

  const nextThreads = prev.threads.slice()
  nextThreads[index] = detail.thread

  const updateSelected =
    prev.selected?.thread.thread_id === threadId ||
    selectedThreadId === threadId

  const nextSummaries = prev.thread_summaries
    ? {
        ...prev.thread_summaries,
        [threadId]: deriveThreadSummary(detail, prev.thread_summaries[threadId]),
      }
    : undefined

  return {
    ...prev,
    threads: nextThreads,
    ...(nextSummaries ? { thread_summaries: nextSummaries } : {}),
    ...(updateSelected ? { selected: detail } : {}),
  }
}

export function useEngine(initial: string, unauthorized: () => void, restoredThread?: string, openedFolder?: string) {
  const [snapshot, setSnapshot] = useState<EngineSnapshot>()
  const [notice, setNotice] = useState('')
  const [conflict, setConflict] = useState<{ thread: string; revision?: string; code: string }>()
  const [online, setOnline] = useState(false)
  const [reconnecting, setReconnecting] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [liveDelta, setDelta] = useState<DeltaEnvelope | null>(null)
  const [draftProjectID, setDraftProjectID] = useState('')
  const snapshotRef = useRef<EngineSnapshot | undefined>(undefined)
  const selection = useRef(initial)
  const preferred = useRef(restoredThread)
  const opened = useRef(initial ? undefined : openedFolder?.trim() || undefined)
  const connection = useRef(false)
  const everConnected = useRef(false)
  const reconnectTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const writing = useRef(false)
  const pending = useRef<AbortController | null>(null)
  const fullRefreshInFlight = useRef(false)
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
      setNotice(error instanceof Error ? error.message : translate(i18nStore.getState().locale, 'error.engineUnreachable'))
    }
  }, [unauthorized])

  const refresh = useCallback(async (hint?: RefreshHint) => {
    const canIncremental =
      hint?.scope === 'thread' &&
      !drafting.current &&
      !fullRefreshInFlight.current &&
      !!snapshotRef.current &&
      selection.current === hint.threadId

    pending.current?.abort()
    const controller = new AbortController()
    pending.current = controller
    const { signal } = controller

    try {
      if (canIncremental && hint?.scope === 'thread') {
        let detail: ThreadDetail | null = null
        try {
          detail = await api.threadDetail(hint.threadId, signal)
        } catch (err) {
          if (signal.aborted) return
          if (err instanceof ApiError && err.status === 404) {
            detail = null
          } else {
            throw err
          }
        }
        if (signal.aborted) return
        const prev = snapshotRef.current
        const merged = detail && prev && !drafting.current && selection.current === hint.threadId
          ? mergeThreadDetailIntoSnapshot(prev, detail, selection.current)
          : null
        if (merged && detail) {
          current.current = detail
          snapshotRef.current = merged
          setSnapshot(merged)
          setSyncing(false)
          if (connection.current) {
            everConnected.current = true
            setOnline(true)
            scheduleReconnecting(false)
          }
          return
        }
      }

      fullRefreshInFlight.current = true
      const thread = drafting.current ? '' : selection.current
      let next = await api.snapshot(thread, signal)
      if (signal.aborted) return
      let openedDraftProject = ''
      if (!drafting.current) {
        const folder = opened.current
        opened.current = undefined
        const project = folder
          ? (next.projects ?? []).find(item => item.state !== 'archived' && sameWorkspaceFolder(item.workspace_root, folder))
          : undefined
        if (project) {
          const latest = (next.threads ?? [])
            .filter(item => item.project_id === project.project_id && item.state === 'active')
            .reduce<Thread | undefined>((best, item) => (!best || item.updated_at > best.updated_at ? item : best), undefined)
          if (latest) {
            preferred.current = latest.thread_id
          } else {
            openedDraftProject = project.project_id
          }
        }
      }
      if (!drafting.current && !openedDraftProject) {
        const restored = preferred.current && next.threads?.find(t => t.thread_id === preferred.current)
        const target = restored || (!thread && !next.selected && next.threads?.[0])
        if (target && target.thread_id !== next.selected?.thread.thread_id) {
          next = await api.snapshot(target.thread_id, signal)
        }
      }
      if (signal.aborted) return
      preferred.current = undefined
      if (openedDraftProject) {
        drafting.current = true
        selection.current = ''
        current.current = undefined
        setDraftProjectID(openedDraftProject)
      } else {
        current.current = next.selected
        selection.current = next.selected?.thread.thread_id ?? ''
      }
      snapshotRef.current = next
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
    } finally {
      if (pending.current === controller) {
        fullRefreshInFlight.current = false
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
      refresh(hint) {
        void refresh(hint)
      },
      event(ev) { eventType = ev.event_type },
      delta(run, text, seq, item) {
        if (current.current?.runs?.some(r => r.run_id === run)) {
          flushSync(() => setDelta({ run, text, seq, eventType, item, id: ++id }))
        }
      },
    }, {
      getInitialSeq: () => snapshotRef.current?.seq ?? 0,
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
