import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { HarnessProbeInfo } from '@/components/HarnessIcon'
import { ConnectionGate } from '@/features/shell/ConnectionGate'
import { WorkbenchToolbar } from '@/features/shell/WorkbenchToolbar'
import { setLocalePreference } from '@/i18n'
import { api, type Project, type Thread, type ThreadDetail } from '@/lib/api'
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
