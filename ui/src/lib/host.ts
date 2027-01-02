import { configureTransport, type Project } from './api'

type MyGoWindowControls = {
  minimize?: () => Promise<void> | void
  toggleMaximize?: () => Promise<void> | void
  close?: () => Promise<void> | void
}

type MyGoRuntime = {
  call: <T = unknown>(method: string, ...args: unknown[]) => Promise<T>
  window?: MyGoWindowControls
}

type HostWindow = Window & {
  mygo?: MyGoRuntime
  __mygo?: { runtime?: MyGoRuntime }
}

export type WorkbenchState = {
  thread_id: string
  drafts: { thread_id: string; text: string; harness_id: string; fresh_sessions: string[] | null }[]
}

export type ThemeSource = 'system' | 'light' | 'dark'
export type CloseBehavior = 'quit' | 'tray'

export type HostBootstrap = {
  mode: 'desktop' | 'web'
  baseURL: string
  demoMode: boolean
  demoThreadID?: string
  canExitDemo?: boolean
  appVersion?: string
  dataDir?: string
  openedFolder?: string
  platform?: string
  nativeTitleBar?: boolean
  zoomFactor?: number
  themeSource?: ThemeSource
  closeBehavior?: CloseBehavior
  recovery?: { state: WorkbenchState; save: (state: WorkbenchState) => void }
}

type DesktopBootstrapResponse = {
  base_url: string
  bearer_token: string
  demo_mode?: boolean
  demo_thread_id?: string
  can_exit_demo?: boolean
  app_version?: string
  data_dir?: string
  opened_folder?: string
  platform?: string
  native_titlebar?: boolean
  zoom_factor?: number
  theme_source?: ThemeSource
  close_behavior?: CloseBehavior
}

function getMyGoRuntime(): MyGoRuntime | null {
  if (typeof window === 'undefined') return null
  const w = window as HostWindow
  const rt = w.__mygo?.runtime ?? w.mygo
  return rt && typeof rt.call === 'function' ? rt : null
}

async function connectDesktop(rt: MyGoRuntime, info: DesktopBootstrapResponse): Promise<HostBootstrap> {
  const baseURL = info.base_url.replace(/\/$/, '')
  configureTransport({
    baseURL,
    bearerToken: info.bearer_token,
  })
  const restored = await rt.call<{ page: number; state: WorkbenchState }>('HostService.RestoreWorkbench')
    .catch(() => undefined)
  let sequence = 0
  return {
    mode: 'desktop',
    baseURL,
    demoMode: Boolean(info.demo_mode),
    demoThreadID: info.demo_thread_id || undefined,
    canExitDemo: info.can_exit_demo || undefined,
    appVersion: info.app_version || undefined,
    dataDir: info.data_dir || undefined,
    openedFolder: info.opened_folder || undefined,
    platform: info.platform || undefined,
    nativeTitleBar: typeof info.native_titlebar === 'boolean' ? info.native_titlebar : undefined,
    zoomFactor:
      typeof info.zoom_factor === 'number' && Number.isFinite(info.zoom_factor) && info.zoom_factor > 0
        ? info.zoom_factor
        : undefined,
    themeSource:
      info.theme_source === 'system' || info.theme_source === 'light' || info.theme_source === 'dark'
        ? info.theme_source
        : undefined,
    closeBehavior:
      info.close_behavior === 'quit' || info.close_behavior === 'tray'
        ? info.close_behavior
        : undefined,
    recovery: restored?.page ? {
      state: restored.state,
      save(state) {
        // Losing a best-effort copy must not block editing or sending.
        void rt.call('HostService.SaveWorkbench', restored.page, ++sequence, state).catch(() => {})
      },
    } : undefined,
  }
}

export async function bootstrapHost(): Promise<HostBootstrap> {
  const rt = getMyGoRuntime()
  if (!rt) {
    configureTransport({ baseURL: '', bearerToken: null })
    return { mode: 'web', baseURL: '', demoMode: false }
  }
  const info = await rt.call<DesktopBootstrapResponse>('HostService.Bootstrap')
  return connectDesktop(rt, info)
}

export async function startDesktopDemo(): Promise<HostBootstrap> {
  const rt = getMyGoRuntime()
  if (!rt) throw new Error('Desktop host is unavailable.')
  const info = await rt.call<DesktopBootstrapResponse>('HostService.StartDemo')
  return connectDesktop(rt, info)
}

export async function exitDesktopDemo(): Promise<HostBootstrap> {
  const rt = getMyGoRuntime()
  if (!rt) throw new Error('Desktop host is unavailable.')
  const info = await rt.call<DesktopBootstrapResponse>('HostService.ExitDemo')
  return connectDesktop(rt, info)
}

export async function pickProjectDirectory(): Promise<Project | null> {
  const rt = getMyGoRuntime()
  if (!rt) return null
  const project = await rt.call<Project | null>('HostService.PickProjectDirectory')
  return project ?? null
}

export async function pickDirectory(title = 'Select directory'): Promise<string | null> {
  const rt = getMyGoRuntime()
  if (!rt) return null
  const path = await rt.call<string | null>('HostService.PickDirectory', title)
  return path || null
}

export async function openDirectory(path: string): Promise<void> {
  const rt = getMyGoRuntime()
  if (!rt) return
  await rt.call('HostService.OpenDirectory', path)
}

export async function openTerminal(path: string): Promise<void> {
  const rt = getMyGoRuntime()
  if (!rt) return
  await rt.call('HostService.OpenTerminal', path)
}

export async function openDataDirectory(): Promise<void> {
  const rt = getMyGoRuntime()
  if (!rt) return
  await rt.call('HostService.OpenDataDir')
}

export function isDesktopHost(): boolean {
  return getMyGoRuntime() !== null
}

export async function sendDesktopNotification(title: string, body: string): Promise<boolean> {
  const rt = getMyGoRuntime()
  if (!rt) return false
  try {
    await rt.call('HostService.Notify', title, body)
    return true
  } catch {
    return false
  }
}

export async function openExternalUrl(url: string): Promise<void> {
  const rt = getMyGoRuntime()
  if (rt) {
    await rt.call('HostService.OpenExternal', url)
    return
  }
  window.open(url, '_blank', 'noopener,noreferrer')
}

export async function openWorkspaceFile(path: string): Promise<boolean> {
  const rt = getMyGoRuntime()
  if (!rt) return false
  await rt.call('HostService.OpenFile', path)
  return true
}

export function setDesktopAttentionCount(count: number): void {
  const rt = getMyGoRuntime()
  if (!rt) return
  const next = Number.isFinite(count) ? Math.max(0, Math.floor(count)) : 0
  try {
    void Promise.resolve(rt.call('HostService.SetAttentionCount', next)).catch(() => {})
  } catch {
    // Best-effort: syncing the attention badge must never break the workbench.
  }
}

export async function setDesktopZoomFactor(factor: number): Promise<number> {
  const rt = getMyGoRuntime()
  if (!rt) return factor
  try {
    const applied = await rt.call<number>('HostService.SetZoomFactor', factor)
    return typeof applied === 'number' && Number.isFinite(applied) && applied > 0 ? applied : factor
  } catch {
    return factor
  }
}

export async function setDesktopThemeSource(source: ThemeSource): Promise<void> {
  const rt = getMyGoRuntime()
  if (!rt) return
  try {
    await rt.call('HostService.SetThemeSource', source)
  } catch {
    // Best-effort: host theme sync must never interrupt UI theme switching.
  }
}

export async function setDesktopCloseBehavior(mode: CloseBehavior): Promise<void> {
  const rt = getMyGoRuntime()
  if (!rt) return
  try {
    await rt.call('HostService.SetCloseBehavior', mode)
  } catch {
    // Best-effort: older hosts without tray configuration remain functional.
  }
}

export const desktopWindow = {
  minimize: () => getMyGoRuntime()?.window?.minimize?.(),
  toggleMaximize: () => getMyGoRuntime()?.window?.toggleMaximize?.(),
  close: () => getMyGoRuntime()?.window?.close?.(),
}
