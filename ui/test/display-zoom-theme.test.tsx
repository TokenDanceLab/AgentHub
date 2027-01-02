import { act, cleanup, fireEvent, render, renderHook, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { PromptDrafts } from '@/components/ai-elements/PromptDrafts'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { WorkbenchToolbar } from '@/features/shell/WorkbenchToolbar'
import { api, type Harness, type Project, type Run, type Thread, type ThreadDetail } from '@/lib/api'
import { clampZoom, formatZoomPercent, MAX_ZOOM, MIN_ZOOM, stepZoom, useDisplayZoom } from '@/lib/displayZoom'
import { useThemePreference } from '@/lib/theme'

function mockMatchMedia(initialDark: boolean) {
  let matches = initialDark
  const listeners = new Set<(event: MediaQueryListEvent) => void>()
  const mql = {
    media: '(prefers-color-scheme: dark)',
    get matches() {
      return matches
    },
    onchange: null,
    addEventListener: vi.fn((_type: string, cb: (event: MediaQueryListEvent) => void) => {
      listeners.add(cb)
    }),
    removeEventListener: vi.fn((_type: string, cb: (event: MediaQueryListEvent) => void) => {
      listeners.delete(cb)
    }),
    addListener: vi.fn((cb: (event: MediaQueryListEvent) => void) => {
      listeners.add(cb)
    }),
    removeListener: vi.fn((cb: (event: MediaQueryListEvent) => void) => {
      listeners.delete(cb)
    }),
    dispatchEvent: vi.fn(() => true),
  }
  const matchMedia = vi.fn(() => mql as unknown as MediaQueryList)
  vi.stubGlobal('matchMedia', matchMedia)
  return {
    setDark(next: boolean) {
      matches = next
      const event = { matches: next, media: mql.media } as MediaQueryListEvent
      listeners.forEach(cb => cb(event))
    },
  }
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
  localStorage.clear()
  delete document.documentElement.dataset.theme
  delete document.documentElement.dataset.textSize
  ;(document.documentElement.style as CSSStyleDeclaration & { zoom: string }).zoom = ''
  document.querySelectorAll('meta[name="color-scheme"]').forEach(el => el.remove())
})

describe('useThemePreference', () => {
  test('system preference follows matchMedia changes live and updates color-scheme meta', () => {
    const meta = document.createElement('meta')
    meta.name = 'color-scheme'
    meta.content = 'dark light'
    document.head.appendChild(meta)
    const media = mockMatchMedia(false)

    const { result } = renderHook(() => useThemePreference())

    expect(result.current.preference).toBe('system')
    expect(result.current.resolved).toBe('light')
    expect(result.current.dark).toBe(false)
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(meta.getAttribute('content')).toBe('light')

    act(() => media.setDark(true))

    expect(result.current.resolved).toBe('dark')
    expect(result.current.dark).toBe(true)
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(meta.getAttribute('content')).toBe('dark')
  })

  test('persists light/dark selection and syncs theme source to desktop host', () => {
    mockMatchMedia(true)
    const call = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('mygo', { call })

    const { result } = renderHook(() => useThemePreference('system'))

    act(() => result.current.setPreference('light'))
    expect(localStorage.getItem('agenthub.theme')).toBe('light')
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(call).toHaveBeenCalledWith('HostService.SetThemeSource', 'light')

    act(() => result.current.toggleDark())
    expect(result.current.preference).toBe('dark')
    expect(localStorage.getItem('agenthub.theme')).toBe('dark')
    expect(call).toHaveBeenCalledWith('HostService.SetThemeSource', 'dark')
  })
})

describe('displayZoom', () => {
  test('stepZoom and clampZoom enforce [0.75, 1.5] bounds cleanly', () => {
    expect(clampZoom(0.4)).toBe(MIN_ZOOM)
    expect(clampZoom(2.5)).toBe(MAX_ZOOM)
    expect(stepZoom(1.0, 1)).toBe(1.1)
    expect(stepZoom(1.0, -1)).toBe(0.9)
    expect(stepZoom(MAX_ZOOM, 1)).toBe(MAX_ZOOM)
    expect(stepZoom(MIN_ZOOM, -1)).toBe(MIN_ZOOM)
    expect(formatZoomPercent(1.25)).toBe('125%')
  })

  test('desktop Ctrl+Wheel and Ctrl+=/-/0 invoke HostService.SetZoomFactor and show HUD', async () => {
    const call = vi.fn(async (_method: string, factor: number) => factor)
    vi.stubGlobal('mygo', { call })

    const { result } = renderHook(() => useDisplayZoom({ desktop: true, initialZoom: 1.0 }))

    act(() => {
      fireEvent.keyDown(window, { key: '=', ctrlKey: true })
    })
    expect(result.current.zoom).toBe(1.1)
    expect(result.current.hudLabel).toBe('110%')
    expect(call).toHaveBeenCalledWith('HostService.SetZoomFactor', 1.1)

    act(() => {
      fireEvent.keyDown(window, { key: '-', ctrlKey: true })
    })
    expect(result.current.zoom).toBe(1.0)
    expect(result.current.hudLabel).toBe('100%')
    expect(call).toHaveBeenCalledWith('HostService.SetZoomFactor', 1.0)

    const wheelEvent = new WheelEvent('wheel', { ctrlKey: true, deltaY: -120, cancelable: true })
    act(() => {
      window.dispatchEvent(wheelEvent)
    })
    expect(wheelEvent.defaultPrevented).toBe(true)
    expect(result.current.zoom).toBe(1.1)
    expect(result.current.hudLabel).toBe('110%')
    expect(call).toHaveBeenLastCalledWith('HostService.SetZoomFactor', 1.1)

    act(() => {
      fireEvent.keyDown(window, { key: '0', ctrlKey: true })
    })
    expect(result.current.zoom).toBe(1.0)
    expect(result.current.hudLabel).toBe('100%')
    expect(call).toHaveBeenLastCalledWith('HostService.SetZoomFactor', 1.0)
  })

  test('web mode ignores Ctrl+Wheel so native browser zoom stays untouched and migrates legacy textSize', () => {
    localStorage.setItem('agenthub.textSize', 'lg')
    const call = vi.fn()
    vi.stubGlobal('mygo', { call })

    const { result } = renderHook(() => useDisplayZoom({ desktop: false }))
    expect(result.current.zoom).toBe(1.1)
    expect((document.documentElement.style as CSSStyleDeclaration & { zoom: string }).zoom).toBe('1.1')

    const wheelEvent = new WheelEvent('wheel', { ctrlKey: true, deltaY: -120, cancelable: true })
    act(() => {
      window.dispatchEvent(wheelEvent)
    })
    expect(wheelEvent.defaultPrevented).toBe(false)
    expect(result.current.zoom).toBe(1.1)
    expect(call).not.toHaveBeenCalled()
  })
})

describe('WorkbenchToolbar native titlebar support', () => {
  const project: Project = {
    project_id: 'p1',
    name: 'AgentHub',
    workspace_root: '/work/agenthub',
    state: 'active',
    vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main'] },
    created_at: 1,
    updated_at: 1,
  }

  test('hides custom .ah-window buttons when nativeTitleBar is true', () => {
    render(
      <WorkbenchToolbar
        railToggle={<button type="button">Rail</button>}
        onSearch={vi.fn()}
        settingsOpen={false}
        activeProject={project}
        demo={false}
        desktop={true}
        nativeTitleBar={true}
        canExitDemo={false}
        locked={false}
        workspacePath="/work/agenthub"
        supportsDiff={true}
        reviewVisible={false}
        onLeaveDemo={vi.fn()}
        onOpenDirectory={vi.fn()}
        onOpenTerminal={vi.fn()}
        onToggleReview={vi.fn()}
      />,
    )

    expect(document.querySelector('.ah-window')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Minimize' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Close window' })).toBeNull()
  })
})

describe('TurnHeader icon consistency', () => {
  test('renders Claude Code harness icon next to Claude Code even when running a DeepSeek model', async () => {
    vi.spyOn(api, 'output').mockResolvedValue({
      run_id: 'r1',
      content: 'Done.',
      truncated: false,
      items: [{ item_id: 'i1', seq: 1, kind: 'message', text: 'Done.' }],
    })

    const harnesses: Harness[] = [
      {
        id: 'claude-acp',
        display_name: 'Claude Code (ACP)',
        protocol: 'acp',
        capabilities: { interactive_permissions: true, session_resume: true },
      },
    ]
    const thread: Thread = {
      thread_id: 't1',
      project_id: 'p1',
      title: 'DeepSeek via Claude Code',
      env_mode: 'local',
      runtime_mode: 'auto_edit',
      workspace_path: '/work/demo',
      state: 'active',
      created_at: 1,
      updated_at: 1,
    }
    const runs: Run[] = [
      {
        run_id: 'r1',
        thread_id: 't1',
        kind: 'agent',
        attempt: 1,
        harness_id: 'claude-acp',
        model: 'deepseek-reasoner',
        instruction: 'Explain this module',
        state: 'completed',
        resource_state: 'quiescent',
        created_at: 1_700_000_000_000,
        finished_at: 1_700_000_004_000,
      },
      {
        run_id: 'r2',
        thread_id: 't1',
        kind: 'agent',
        attempt: 2,
        harness_id: 'claude-acp',
        model: 'deepseek-chat',
        instruction: 'Summarize changes',
        state: 'completed',
        resource_state: 'quiescent',
        created_at: 1_700_000_010_000,
        finished_at: 1_700_000_012_000,
      },
    ]
    const detail: ThreadDetail = {
      thread,
      runs,
      interactions: [],
      revisions: [],
      checks: [],
      decisions: [],
      deliveries: [],
      allowed_actions: [],
      blockers: [],
    }

    render(
      <PromptDrafts>
        <ExecutionPane
          detail={detail}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={() => {}}
          onError={() => {}}
        />
      </PromptDrafts>,
    )

    await waitFor(() => expect(document.querySelectorAll('.turn-heading')).toHaveLength(2))
    const headings = Array.from(document.querySelectorAll('.turn-heading'))

    // First turn: leading icon next to "Claude Code" MUST be Claude Code, never DeepSeek.
    const firstLeadingIcon = headings[0].querySelector(':scope > img')
    expect(firstLeadingIcon?.getAttribute('src')).toContain('claudecode-color')
    expect(firstLeadingIcon?.getAttribute('src')).not.toContain('deepseek')
    expect(headings[0].querySelector('strong')?.textContent).toBe('Claude Code')

    // Second turn changed model mid-thread: leading icon is still Claude Code, while model chip pairs DeepSeek icon with model label.
    const secondLeadingIcon = headings[1].querySelector(':scope > img')
    expect(secondLeadingIcon?.getAttribute('src')).toContain('claudecode-color')
    const chip = headings[1].querySelector('.turn-model-chip')
    expect(chip).toBeTruthy()
    expect(chip?.querySelector('img')?.getAttribute('src')).toContain('deepseek-color')
    expect(chip?.textContent).toContain('DeepSeek Chat')
  })
})
