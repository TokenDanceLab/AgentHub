import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'
import { App } from '@/App'
import { api, type EngineSnapshot, type Project, type Run, type Thread, type ThreadDetail } from '@/lib/api'
import type { StreamHandlers } from '@/lib/events'

vi.mock('@/lib/events', () => ({
  subscribe(handlers: StreamHandlers) {
    handlers.connection(true)
    return () => {}
  },
}))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  localStorage.clear()
})

const project: Project = {
  project_id: 'p-dup',
  name: 'repo',
  workspace_root: '/work/repo',
  state: 'active',
  vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main'] },
  created_at: 1,
  updated_at: 1,
}

const sourceThread: Thread = {
  thread_id: 't-source',
  project_id: project.project_id,
  title: 'Session primitives',
  env_mode: 'worktree',
  runtime_mode: 'full_access',
  model: 'opus',
  reasoning_effort: 'high',
  workspace_path: '/work/wt-source',
  target_branch: 'main',
  state: 'active',
  created_at: 1,
  updated_at: 2,
}

const sourceRun: Run = {
  run_id: 'r-src',
  thread_id: sourceThread.thread_id,
  attempt: 1,
  kind: 'agent',
  harness_id: 'claude-acp',
  model: 'opus',
  reasoning_effort: 'high',
  instruction: 'Work',
  state: 'completed',
  resource_state: 'quiescent',
}

const cloneThread: Thread = {
  ...sourceThread,
  thread_id: 't-clone',
  workspace_path: '/work/wt-clone',
}

function detailFor(thread: Thread, runs: Run[] = []): ThreadDetail {
  return {
    thread,
    runs,
    interactions: [],
    revisions: [],
    checks: [],
    decisions: [],
    deliveries: [],
    allowed_actions: ['start_run'],
    blockers: [],
  }
}

test('Duplicating a thread from Overview clones project, model/harness, workspace mode, and autonomy', async () => {
  const user = userEvent.setup()
  const snapshot = (selectedThread: Thread, runs: Run[] = []): EngineSnapshot => ({
    seq: 1,
    projects: [project],
    threads: selectedThread.thread_id === cloneThread.thread_id ? [sourceThread, cloneThread] : [sourceThread],
    harnesses: [{
      id: 'claude-acp',
      display_name: 'Claude Code (ACP)',
      protocol: 'acp',
      capabilities: { interactive_permissions: true, session_resume: true },
    }],
    check_templates: [],
    selected: detailFor(selectedThread, runs),
  })
  const snapSpy = vi.spyOn(api, 'snapshot').mockImplementation(async (threadId?: string) =>
    threadId === cloneThread.thread_id
      ? snapshot(cloneThread)
      : snapshot(sourceThread, [sourceRun]),
  )
  vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: sourceThread.thread_id,
    summary: { files_changed: 1, added: 0, modified: 1, deleted: 0, additions: 1, deletions: 0 },
    files: [],
  })
  const createThread = vi.spyOn(api, 'createThread').mockResolvedValue({ thread: cloneThread, run: null })

  render(<App/>)
  const toggle = await screen.findByRole('button', { name: 'Toggle changes inspector' })
  expect(toggle.getAttribute('aria-pressed')).toBe('false')
  expect(screen.queryByRole('tab', { name: 'Overview' })).toBeNull()
  await user.click(toggle)
  await user.click(await screen.findByRole('tab', { name: 'Overview' }))
  await user.click(await screen.findByRole('button', { name: 'New with same settings' }))

  await waitFor(() => expect(createThread).toHaveBeenCalledExactlyOnceWith({
    project_id: 'p-dup',
    title: 'Session primitives',
    env_mode: 'worktree',
    runtime_mode: 'full_access',
    model: 'opus',
    reasoning_effort: 'high',
    target_branch: 'main',
    harness_id: 'claude-acp',
    start_run: false,
  }))
  await waitFor(() => expect(snapSpy.mock.calls.some(call => call[0] === 't-clone')).toBe(true))
})
