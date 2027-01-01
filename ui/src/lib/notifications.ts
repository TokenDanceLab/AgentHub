// Background desktop/browser notifications for multi-agent thread milestones.
import { isDesktopHost, sendDesktopNotification } from '@/lib/host'
import { createStore, useStore } from '@/lib/store'

export type NotificationMode = 'off' | 'attention' | 'all'

const STORAGE_KEY = 'agenthub.notifications'

function loadMode(): NotificationMode {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved === 'off' || saved === 'attention' || saved === 'all') return saved
  } catch {
    // Ignore storage unavailability in sandboxed contexts.
  }
  return 'attention'
}

export const notificationStore = createStore<{ mode: NotificationMode }>({
  mode: loadMode(),
})

export function getNotificationMode(): NotificationMode {
  return notificationStore.getState().mode
}

export function setNotificationMode(mode: NotificationMode) {
  try {
    localStorage.setItem(STORAGE_KEY, mode)
  } catch {
    // Ignore storage errors.
  }
  notificationStore.setState({ mode })
  if (mode !== 'off' && typeof Notification !== 'undefined' && Notification.permission === 'default') {
    void Notification.requestPermission().catch(() => {})
  }
}

export function useNotificationMode() {
  const mode = useStore(notificationStore, s => s.mode)
  return { mode, setMode: setNotificationMode }
}

export type ThreadNotificationKind = 'needs_input' | 'failed' | 'completed'

export function shouldNotifyFor(mode: NotificationMode, kind: ThreadNotificationKind): boolean {
  if (mode === 'off') return false
  if (mode === 'attention') return kind === 'needs_input' || kind === 'failed'
  return true
}

export function notifyThreadEvent({
  title,
  body,
  threadId,
  kind,
  onFocus,
}: {
  title: string
  body: string
  threadId: string
  kind: ThreadNotificationKind
  onFocus?: (threadId: string) => void
}): boolean {
  const mode = getNotificationMode()
  if (!shouldNotifyFor(mode, kind)) return false
  if (typeof document !== 'undefined' && !document.hidden && document.hasFocus?.()) return false
  const fallback = () => {
    if (typeof Notification === 'undefined' || Notification.permission !== 'granted') return false
    try {
      const n = new Notification(title, { body, tag: `agenthub-thread-${threadId}` })
      n.onclick = () => {
        window.focus()
        onFocus?.(threadId)
        n.close()
      }
      return true
    } catch {
      return false
    }
  }
  if (isDesktopHost()) {
    void sendDesktopNotification(title, body).then(sent => {
      if (!sent) fallback()
    })
    return true
  }
  return fallback()
}
