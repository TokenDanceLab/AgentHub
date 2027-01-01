import { createStore } from '@/lib/store'

export type SettingsSection = 'general' | 'agents' | 'skills' | 'shortcuts' | 'about' | 'project'

export type SettingsState = {
  section: SettingsSection
  projectId?: string
}

export type ModalState =
  | { kind: 'folder' }
  | { kind: 'commands' }
  | { kind: 'rail' }

export type WorkbenchState = {
  modal?: ModalState
  settingsView: SettingsState | null
  collapsed: boolean
  inspectorWidth: number
  unreadThreads: Set<string>
}

const WIDTH_KEY = 'agenthub.inspectorWidth'
const DEFAULT_INSPECTOR_WIDTH = 500
export const MIN_INSPECTOR_WIDTH = 340
export const MAX_INSPECTOR_WIDTH = 860

function loadInspectorWidth(): number {
  try {
    const raw = Number(localStorage.getItem(WIDTH_KEY))
    if (Number.isFinite(raw) && raw >= MIN_INSPECTOR_WIDTH && raw <= MAX_INSPECTOR_WIDTH) {
      return raw
    }
  } catch {
    // Ignore storage errors in restricted webviews.
  }
  return DEFAULT_INSPECTOR_WIDTH
}

export const workbenchStore = createStore<WorkbenchState>({
  modal: undefined,
  settingsView: null,
  collapsed: false,
  inspectorWidth: loadInspectorWidth(),
  unreadThreads: new Set(),
})

export const workbenchActions = {
  setModal(modal: ModalState | undefined) {
    workbenchStore.setState({ modal })
  },
  toggleModal(kind: ModalState['kind']) {
    workbenchStore.setState(prev => ({
      ...prev,
      modal: prev.modal?.kind === kind ? undefined : prev.modal ?? { kind },
    }))
  },
  openSettings(section: SettingsSection, projectId?: string) {
    workbenchStore.setState({ modal: undefined, settingsView: { section, projectId } })
  },
  closeSettings() {
    workbenchStore.setState({ settingsView: null })
  },
  toggleSettings() {
    workbenchStore.setState(prev => ({
      ...prev,
      modal: undefined,
      settingsView: prev.settingsView ? null : { section: 'general' },
    }))
  },
  setSettingsSection(section: SettingsSection) {
    workbenchStore.setState(prev => ({
      ...prev,
      settingsView: prev.settingsView ? { ...prev.settingsView, section } : { section },
    }))
  },
  setCollapsed(collapsed: boolean) {
    workbenchStore.setState({ collapsed })
  },
  toggleCollapsed() {
    workbenchStore.setState(prev => ({ ...prev, collapsed: !prev.collapsed }))
  },
  setInspectorWidth(width: number) {
    const clamped = Math.round(Math.min(MAX_INSPECTOR_WIDTH, Math.max(MIN_INSPECTOR_WIDTH, width)))
    workbenchStore.setState({ inspectorWidth: clamped })
    try {
      localStorage.setItem(WIDTH_KEY, String(clamped))
    } catch {
      // Ignore storage quota errors.
    }
  },
  markThreadsUnread(ids: string[]) {
    if (!ids.length) return
    workbenchStore.setState(prev => {
      const next = new Set(prev.unreadThreads)
      for (const id of ids) next.add(id)
      return { ...prev, unreadThreads: next }
    })
  },
  clearThreadUnread(threadId: string) {
    workbenchStore.setState(prev => {
      if (!prev.unreadThreads.has(threadId)) return prev
      const next = new Set(prev.unreadThreads)
      next.delete(threadId)
      return { ...prev, unreadThreads: next }
    })
  },
}
