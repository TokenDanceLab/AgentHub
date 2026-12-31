import { configureTransport, type Repo } from './api'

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
  work_id: string
  drafts: { work_id: string; text: string; harness_id: string; fresh_sessions: string[] | null }[]
}

export type HostBootstrap = {
  mode: 'desktop' | 'web'
  baseURL: string
  demoMode: boolean
  demoWorkID?: string
  canExitDemo?: boolean
  recovery?: { state: WorkbenchState; save: (state: WorkbenchState) => void }
}

type DesktopBootstrapResponse = {
  base_url: string
  bearer_token: string
  demo_mode?: boolean
  demo_work_id?: string
  can_exit_demo?: boolean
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
    demoWorkID: info.demo_work_id || undefined,
    canExitDemo: info.can_exit_demo || undefined,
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

export async function pickRepoDirectory(): Promise<Repo | null> {
  const rt = getMyGoRuntime()
  if (!rt) return null
  const repo = await rt.call<Repo | null>('HostService.PickRepoDirectory')
  return repo ?? null
}

export async function openExternalUrl(url: string): Promise<void> {
  const rt = getMyGoRuntime()
  if (rt) {
    await rt.call('HostService.OpenExternal', url)
    return
  }
  window.open(url, '_blank', 'noopener,noreferrer')
}

export const desktopWindow = {
  minimize: () => getMyGoRuntime()?.window?.minimize?.(),
  toggleMaximize: () => getMyGoRuntime()?.window?.toggleMaximize?.(),
  close: () => getMyGoRuntime()?.window?.close?.(),
}
