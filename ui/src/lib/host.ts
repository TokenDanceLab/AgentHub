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
  recovery?: { state: WorkbenchState; save: (state: WorkbenchState) => void }
}

type DesktopBootstrapResponse = {
  base_url: string
  bearer_token: string
  demo_mode?: boolean
  demo_work_id?: string
}

function getMyGoRuntime(): MyGoRuntime | null {
  if (typeof window === 'undefined') return null
  const w = window as HostWindow
  const rt = w.__mygo?.runtime ?? w.mygo
  return rt && typeof rt.call === 'function' ? rt : null
}

export async function bootstrapHost(): Promise<HostBootstrap> {
  const rt = getMyGoRuntime()
  if (!rt) {
    configureTransport({ baseURL: '', bearerToken: null })
    return { mode: 'web', baseURL: '', demoMode: false }
  }
  const info = await rt.call<DesktopBootstrapResponse>('HostService.Bootstrap')
  configureTransport({
    baseURL: info.base_url.replace(/\/$/, ''),
    bearerToken: info.bearer_token,
  })
  const restored = await rt.call<{ page: number; state: WorkbenchState }>('HostService.RestoreWorkbench')
    .catch(() => undefined)
  let sequence = 0
  return {
    mode: 'desktop',
    baseURL: info.base_url.replace(/\/$/, ''),
    demoMode: Boolean(info.demo_mode),
    demoWorkID: info.demo_work_id || undefined,
    recovery: restored?.page ? {
      state: restored.state,
      save(state) {
        // Losing a best-effort copy must not block editing or sending.
        void rt.call('HostService.SaveWorkbench', restored.page, ++sequence, state).catch(() => {})
      },
    } : undefined,
  }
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
