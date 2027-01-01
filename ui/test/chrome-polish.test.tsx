import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { HarnessProbeInfo } from '@/components/HarnessIcon'
import { ProjectsRail } from '@/features/projects/ProjectsRail'
import { ConnectionGate } from '@/features/shell/ConnectionGate'
import { Engine } from '@/features/shell/controls'
import { WorkbenchToolbar } from '@/features/shell/WorkbenchToolbar'
import { setLocalePreference } from '@/i18n'
import {
  api, type EngineSnapshot, type Project, type Thread, type ThreadDetail,
} from '@/lib/api'
import type { HostBootstrap } from '@/lib/host'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  act(() => setLocalePreference('auto'))
  localStorage.clear()
})

const host: HostBootstrap = {
  mode: 'desktop',
  baseURL: 'http://127.0.0.1:43120',
  demoMode: false,
  appVersion: 'v0.1.0-rc.1',
  dataDir: '/tmp/ah',
}

const project: Project = {
  project_id: 'p-code',
  name: 'Code',
  workspace_root: '/work/code',
  state: 'active',
  vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main'] },
  created_at: 1,
  updated_at: 1,
}

const thread: Thread = {
  thread_id: 't-code',
  project_id: 'p-code',
  title: 'Polish shell',
  env_mode: 'local',
  runtime_mode: 'auto_edit',
  workspace_path: '/work/code',
  state: 'active',
  created_at: 1,
  updated_at: 1,
}

const detail: ThreadDetail = {
  thread,
  runs: [],
  interactions: [],
  revisions: [],
  checks: [],
  decisions: [],
  deliveries: [],
  allowed_actions: [],
  blockers: [],
}

function renderToolbar(overrides: Partial<Parameters<typeof WorkbenchToolbar>[0]> = {}) {
  return render(
    <WorkbenchToolbar
      railToggle={<button type="button">Rail</button>}
      onSearch={vi.fn()}
      settingsOpen={false}
      activeProject={project}
      detail={detail}
      demo={false}
      desktop={true}
      canExitDemo={false}
      locked={false}
      workspacePath="/work/code"
      supportsDiff={true}
      reviewVisible={false}
      onLeaveDemo={vi.fn()}
      onOpenDirectory={vi.fn()}
      onOpenTerminal={vi.fn()}
      onToggleReview={vi.fn()}
      {...overrides}
    />,
  )
}

describe('WorkbenchToolbar', () => {
  test('exposes localized accessible names and shortcut hints for inspector and window controls', () => {
    renderToolbar()

    expect(screen.getByRole('button', { name: 'Toggle changes inspector' }).getAttribute('aria-keyshortcuts'))
      .toBe('Control+Shift+D Meta+Shift+D')
    expect(screen.getByRole('button', { name: 'Search' }).getAttribute('aria-keyshortcuts'))
      .toBe('Control+K Meta+K')
    expect(screen.getByRole('button', { name: 'Minimize' }).getAttribute('title')).toBe('Minimize')
    expect(screen.getByRole('button', { name: 'Maximize' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Close window' })).toBeTruthy()
  })

  test('localizes inspector and window controls in Chinese', () => {
    act(() => setLocalePreference('zh-CN'))
    renderToolbar({ supportsDiff: false })

    expect(screen.getByRole('button', { name: '切换文件检查器' })).toBeTruthy()
    expect(screen.getByRole('button', { name: '最小化' })).toBeTruthy()
    expect(screen.getByRole('button', { name: '最大化' })).toBeTruthy()
    expect(screen.getByRole('button', { name: '关闭窗口' })).toBeTruthy()
  })

  test('keeps the active branch out of the top toolbar chrome', () => {
    renderToolbar({
      detail: {
        ...detail,
        thread: {
          ...thread,
          env_mode: 'worktree',
          target_branch: 'agenthub/feat',
          branch_name: 'agenthub/feat',
        },
      },
    })

    expect(document.querySelector('.branch-pill')).toBeNull()
    expect(screen.getByRole('heading', { name: 'Polish shell' })).toBeTruthy()
    expect(screen.getByText('Code')).toBeTruthy()
  })
})

function railSnapshot(): EngineSnapshot {
  const baseThread = {
    project_id: project.project_id,
    env_mode: 'local' as const,
    runtime_mode: 'auto_edit' as const,
    workspace_path: project.workspace_root,
    state: 'active' as const,
    created_at: 1,
    updated_at: 1,
  }
  return {
    seq: 1,
    projects: [project],
    threads: [
      { ...baseThread, thread_id: 't-run', title: 'Running thread' },
      { ...baseThread, thread_id: 't-wait', title: 'Waiting thread' },
      {
        ...baseThread,
        thread_id: 't-done',
        title: 'Done thread',
        model: 'opus',
        env_mode: 'worktree',
        target_branch: 'agenthub/feat',
        branch_name: 'agenthub/feat',
      },
      { ...baseThread, thread_id: 't-fail', title: 'Failed thread' },
    ],
    thread_summaries: {
      't-run': { badge: 'running' },
      't-wait': { badge: 'waiting_interaction' },
      't-done': { badge: 'verified' },
      't-fail': { badge: 'failed' },
    },
    harnesses: [],
    check_templates: [],
  }
}

function renderRail(snapshot: EngineSnapshot) {
  return render(
    <Engine.Provider
      value={{
        snapshot,
        online: true,
        reconnecting: false,
        busy: false,
        notice: '',
        liveDelta: null,
        draftProjectID: '',
        select: () => {},
        startDraft: () => {},
        refresh: async () => {},
        report: () => {},
        submit: async fn => { await fn(); return true },
        dismiss: () => {},
        locked: false,
        stale: false,
        moved: false,
        sync: async () => true,
      }}
    >
      <ProjectsRail
        choose={() => {}}
        newThread={() => {}}
        addFolder={() => {}}
        search={() => {}}
        openProjectSettings={() => {}}
        onOpenDirectory={() => {}}
        onOpenTerminal={() => {}}
        desktop={false}
        demo={false}
      />
    </Engine.Provider>,
  )
}

describe('ProjectsRail', () => {
  const threadRow = (title: string) => {
    const row = Array.from(document.querySelectorAll<HTMLButtonElement>('button.thread-row'))
      .find(el => el.textContent?.includes(title))
    if (!row) throw new Error(`missing thread row: ${title}`)
    return row
  }

  test('renders single-line thread rows with model and branch moved into the tooltip', () => {
    renderRail(railSnapshot())

    expect(document.querySelector('.thread-submeta, .thread-submeta-chip')).toBeNull()
    const doneRow = threadRow('Done thread')
    expect(doneRow.textContent).not.toContain('Claude Opus')
    expect(doneRow.textContent).not.toContain('agenthub/feat')
    expect(doneRow.getAttribute('title')).toContain('Claude Opus')
    expect(doneRow.getAttribute('title')).toContain('agenthub/feat')
    expect(doneRow.getAttribute('aria-label')).toContain('Claude Opus')
  })

  test('keeps sidebar status quiet and highlights only activity that needs attention', () => {
    renderRail(railSnapshot())

    const status = (title: string) => threadRow(title).querySelector('.thread-status')
    expect(status('Running thread')?.getAttribute('data-state')).toBe('running')
    expect(status('Running thread')?.getAttribute('class')).toContain('lucide-loader-circle')
    expect(status('Waiting thread')?.getAttribute('data-state')).toBe('waiting_interaction')
    expect(status('Waiting thread')?.getAttribute('class')).toContain('lucide-shield-alert')
    expect(status('Failed thread')?.getAttribute('data-state')).toBe('failed')
    expect(status('Failed thread')?.getAttribute('class')).toContain('lucide-triangle-alert')
    expect(status('Done thread')?.getAttribute('class')).toContain('lucide-circle-dashed')
    expect(status('Done thread')?.getAttribute('class')).not.toContain('lucide-circle-check')
  })

  test('replaces the cycling filter with an explicit filter menu and active banner', async () => {
    const user = userEvent.setup()
    renderRail(railSnapshot())

    const trigger = () => screen.getByRole('button', { name: /Filter threads:/ })
    await user.click(trigger())
    const options = screen.getAllByRole('menuitemradio')
    expect(options.map(option => option.textContent?.trim())).toEqual([
      'All', 'Running', 'Needs input', 'Single line', 'Two lines',
    ])
    expect(screen.getByRole('menuitemradio', { name: 'All' }).getAttribute('aria-checked')).toBe('true')
    expect(screen.getByRole('menuitemradio', { name: 'Running' }).getAttribute('aria-checked')).toBe('false')
    expect(screen.getByRole('menuitemradio', { name: 'Single line' }).getAttribute('aria-checked')).toBe('true')

    await user.click(screen.getByRole('menuitemradio', { name: 'Two lines' }))
    expect(document.querySelectorAll('.thread-subline').length).toBeGreaterThan(0)
    await user.click(trigger())
    await user.click(screen.getByRole('menuitemradio', { name: 'Single line' }))
    expect(document.querySelectorAll('.thread-subline')).toHaveLength(0)

    await user.click(trigger())
    await user.click(screen.getByRole('menuitemradio', { name: 'Running' }))
    expect(screen.queryByRole('menuitemradio', { name: 'Running' })).toBeNull()
    expect(screen.getByText('Running thread')).toBeTruthy()
    expect(screen.queryByText('Done thread')).toBeNull()
    expect(screen.queryByText('Failed thread')).toBeNull()
    expect(document.querySelector('.rail-filter-banner')?.textContent).toContain('Running')
    expect(trigger().getAttribute('aria-label')).toBe('Filter threads: Running')

    await user.click(trigger())
    await user.click(screen.getByRole('menuitemradio', { name: 'Needs input' }))
    expect(screen.getByText('Waiting thread')).toBeTruthy()
    expect(screen.getByText('Failed thread')).toBeTruthy()
    expect(screen.queryByText('Running thread')).toBeNull()

    await user.click(trigger())
    await user.click(screen.getByRole('menuitemradio', { name: 'All' }))
    expect(document.querySelector('.rail-filter-banner')).toBeNull()
    expect(screen.getByText('Running thread')).toBeTruthy()
    expect(screen.getByText('Done thread')).toBeTruthy()
  })
})

function renderGate(
  connection: Exclude<React.ComponentProps<typeof ConnectionGate>['connection'], { status: 'ready' }>,
) {
  const props = {
    onPairSuccess: vi.fn(),
    onPairSubmitting: vi.fn(),
    onPairFailed: vi.fn(),
    onReconnect: vi.fn(),
  }
  render(<ConnectionGate connection={connection} {...props}/>)
  return props
}

describe('ConnectionGate', () => {
  test('announces the connecting state and marks the card busy', () => {
    renderGate({ status: 'connecting' })
    expect(screen.getByRole('heading', { name: 'Connecting to AgentHub…' })).toBeTruthy()
    const status = screen.getByRole('status')
    expect(status.textContent).toContain('Starting the local host and loading your workspace.')
    expect(status.closest('.connection-gate-card')?.getAttribute('aria-busy')).toBe('true')
  })

  test('focuses the pairing code field, submits once, and reports failures', async () => {
    const user = userEvent.setup()
    const pair = vi.spyOn(api, 'pair').mockResolvedValue({ ok: true })
    const props = renderGate({ status: 'pairing', host, submitting: false, error: 'Invalid code' })

    expect(screen.getByRole('alert').textContent).toContain('Invalid code')
    const input = screen.getByLabelText('Pairing code')
    await waitFor(() => expect(document.activeElement).toBe(input))
    await user.type(input, 'abc123')
    await user.click(screen.getByRole('button', { name: 'Pair' }))

    expect(pair).toHaveBeenCalledWith('abc123')
    expect(props.onPairSubmitting).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(props.onPairSuccess).toHaveBeenCalledWith(host))
    expect(props.onPairFailed).not.toHaveBeenCalled()
  })

  test('locks the form while pairing and surfaces failed attempts', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'pair').mockRejectedValue(new Error('bad code'))
    const submitting = renderGate({ status: 'pairing', host, submitting: true, error: '' })
    expect(screen.getByRole('button', { name: 'Pairing…' }).hasAttribute('disabled')).toBe(true)
    expect(screen.getByLabelText('Pairing code').hasAttribute('disabled')).toBe(true)
    expect(document.querySelector('.connection-gate-card')?.getAttribute('aria-busy')).toBe('true')
    expect(submitting.onPairSuccess).not.toHaveBeenCalled()
    cleanup()

    const props = renderGate({ status: 'pairing', host, submitting: false, error: '' })
    await user.type(screen.getByLabelText('Pairing code'), 'wrong')
    await user.click(screen.getByRole('button', { name: 'Pair' }))
    await waitFor(() => expect(props.onPairFailed).toHaveBeenCalledTimes(1))
    expect(props.onPairSuccess).not.toHaveBeenCalled()
  })

  test('offers reconnect with a hint on disconnected states', async () => {
    const user = userEvent.setup()
    const props = renderGate({ status: 'disconnected', reason: 'error', error: 'Could not connect to the desktop host.' })
    expect(screen.getByText('Check that the AgentHub host is running, then try again.')).toBeTruthy()
    expect(screen.getByRole('alert').textContent).toContain('Could not connect')
    await user.click(screen.getByRole('button', { name: 'Reconnect' }))
    expect(props.onReconnect).toHaveBeenCalledTimes(1)
  })
})

describe('HarnessProbeInfo', () => {
  test('localizes ready and capability summaries in Chinese', () => {
    act(() => setLocalePreference('zh-CN'))
    render(
      <HarnessProbeInfo
        result={{
          harness_id: 'dsh',
          protocol: 'acp',
          available: true,
          version: '1.0.0',
          models: [{ id: 'a', name: 'A' }],
          thought_levels: [{ id: 'low', name: 'Low' }],
          session_resume: true,
          session_resume_method: 'resume',
        }}
      />,
    )
    expect(screen.getByText('就绪。')).toBeTruthy()
    expect(screen.getByText(/1 个模型 · 1 个思考深度/)).toBeTruthy()
  })
})
