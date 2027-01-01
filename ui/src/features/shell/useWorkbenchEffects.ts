import { useEffect, useRef, type PointerEvent as ReactPointerEvent, type RefObject } from 'react'
import { animate } from 'motion/mini'
import {
  MAX_INSPECTOR_WIDTH, MIN_INSPECTOR_WIDTH, workbenchActions,
  type ModalState, type SettingsState,
} from '@/state/workbenchStore'
import type { Project, ThreadDetail, ThreadSummary } from '@/types/protocol'
import { notifyThreadEvent, type ThreadNotificationKind } from '@/lib/notifications'
import { i18nStore, translate } from '@/i18n'

const FAILED_BADGES = new Set(['failed', 'interrupted', 'capture_failed', 'check_failed'])

export function useInspectorResize(shellRef: RefObject<HTMLElement | null>, inspectorWidth: number) {
  useEffect(() => {
    shellRef.current?.style.setProperty('--inspector-width', `${inspectorWidth}px`)
  }, [shellRef, inspectorWidth])

  return function startInspectorResize(e: ReactPointerEvent<HTMLDivElement>) {
    if (e.button !== 0) return
    e.preventDefault()
    const startX = e.clientX
    const startWidth = inspectorWidth
    const onMove = (ev: PointerEvent) => {
      const next = Math.min(MAX_INSPECTOR_WIDTH, Math.max(MIN_INSPECTOR_WIDTH, startWidth + (startX - ev.clientX)))
      shellRef.current?.style.setProperty('--inspector-width', `${Math.round(next)}px`)
    }
    const onUp = (ev: PointerEvent) => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      workbenchActions.setInspectorWidth(startWidth + (startX - ev.clientX))
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
  }
}

export function useInspectorEntrance(inspectorRef: RefObject<HTMLElement | null>, visible: boolean) {
  useEffect(() => {
    const element = inspectorRef.current
    if (!visible || !element?.animate || window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
    const motion = animate(
      element,
      { opacity: [0.72, 1], transform: ['translateX(10px)', 'translateX(0)'] },
      { duration: 0.16, ease: [0.2, 0.75, 0.3, 1] },
    )
    return () => motion.cancel()
  }, [inspectorRef, visible])
}

export function useUnreadThreadTracker(
  summaries: Record<string, ThreadSummary> | undefined,
  selectedThreadId: string | undefined,
  draftProjectID: string,
  settingsView: SettingsState | null | undefined,
  threads?: ReadonlyArray<{ thread_id: string; title: string }>,
  onSelectThread?: (threadId: string) => void,
) {
  const prevBadgesRef = useRef<Record<string, string>>({})

  useEffect(() => {
    if (!summaries) return
    const prev = prevBadgesRef.current
    const activeId = !draftProjectID && !settingsView ? selectedThreadId : ''
    const newlyFinished: string[] = []
    const notifications: Array<{ threadId: string; kind: ThreadNotificationKind; body: string }> = []
    for (const [id, summary] of Object.entries(summaries)) {
      const badge = summary.badge
      const wasActive = prev[id] === 'running' || prev[id] === 'checking'
      const nowIdle = badge !== 'running' && badge !== 'checking'
      if (wasActive && nowIdle && id !== activeId) newlyFinished.push(id)
      const enteredWaiting = prev[id] !== 'waiting_interaction' && badge === 'waiting_interaction'
      if ((wasActive && nowIdle) || enteredWaiting) {
        if (badge === 'waiting_interaction') {
          notifications.push({ threadId: id, kind: 'needs_input', body: translate(i18nStore.getState().locale, 'notify.needsInput') })
        } else if (FAILED_BADGES.has(badge)) {
          notifications.push({ threadId: id, kind: 'failed', body: translate(i18nStore.getState().locale, 'notify.failed') })
        } else {
          notifications.push({ threadId: id, kind: 'completed', body: translate(i18nStore.getState().locale, 'notify.completed') })
        }
      }
    }
    const nextBadges: Record<string, string> = {}
    for (const [id, summary] of Object.entries(summaries)) nextBadges[id] = summary.badge
    prevBadgesRef.current = nextBadges
    if (newlyFinished.length > 0) workbenchActions.markThreadsUnread(newlyFinished)
    for (const { threadId, kind, body } of notifications) {
      const threadTitle = threads?.find(t => t.thread_id === threadId)?.title
      notifyThreadEvent({ title: threadTitle || 'AgentHub', body, threadId, kind, onFocus: onSelectThread })
    }
  }, [summaries, selectedThreadId, draftProjectID, settingsView, threads, onSelectThread])
}

export function useWorkbenchShortcuts({
  settingsView,
  modal,
  activeProject,
  locked,
  detail,
  supportsInspector,
  onNewThread,
  onToggleInspector,
}: {
  settingsView: SettingsState | null | undefined
  modal: ModalState | undefined
  activeProject: Project | undefined
  locked: boolean
  detail: ThreadDetail | undefined
  supportsInspector: boolean
  onNewThread: (projectId: string) => void
  onToggleInspector: () => void
}) {
  useEffect(() => {
    function shortcut(e: KeyboardEvent) {
      const mod = e.ctrlKey || e.metaKey
      if (e.key === 'Escape' && settingsView && !modal) {
        e.preventDefault()
        workbenchActions.closeSettings()
        return
      }
      if (!mod) return
      const key = e.key.toLowerCase()
      if (key === 'k') {
        e.preventDefault()
        workbenchActions.toggleModal('commands')
      } else if (key === ',') {
        e.preventDefault()
        workbenchActions.toggleSettings()
      } else if (key === 'b' && !e.shiftKey) {
        e.preventDefault()
        if (window.innerWidth < 1120) workbenchActions.toggleModal('rail')
        else workbenchActions.toggleCollapsed()
      } else if (key === 'n' && !e.shiftKey && activeProject && !locked) {
        e.preventDefault()
        onNewThread(activeProject.project_id)
      } else if (key === 'd' && e.shiftKey && detail && supportsInspector && !settingsView) {
        e.preventDefault()
        onToggleInspector()
      }
    }
    window.addEventListener('keydown', shortcut)
    return () => window.removeEventListener('keydown', shortcut)
  }, [settingsView, modal, activeProject, locked, detail, supportsInspector, onNewThread, onToggleInspector])
}
