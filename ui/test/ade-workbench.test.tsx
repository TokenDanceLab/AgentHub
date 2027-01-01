import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'
import { App } from '@/App'
import { api, ApiError, type EngineSnapshot, type Project, type Thread } from '@/lib/api'
import type { StreamHandlers } from '@/lib/events'
import type { WorkbenchState } from '@/lib/host'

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

const plainProject: Project = {
  project_id: 'p-plain',
  name: 'notes',
  workspace_root: '/tmp/notes',
  state: 'active',
  vcs: { kind: 'none' },
  created_at: 1,
  updated_at: 1,
}

const gitProject: Project = {
  project_id: 'p-git',
  name: 'agenthub',
  workspace_root: '/tmp/agenthub',
  state: 'active',
  vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main', 'feat'] },
  created_at: 2,
  updated_at: 2,
}

const harness = {
  id: 'codex-acp',
  display_name: 'Codex (ACP)',
  capabilities: { interactive_permissions: true, session_resume: true },
}

test('empty workspace welcomes any folder and supports Scratch or Demo entry', async () => {
  vi.spyOn(api, 'snapshot').mockResolvedValue({
    seq: 1,
    projects: [],
    threads: [],
    harnesses: [harness],
    check_templates: [],
  })
  render(<App/>)
  await screen.findByRole('heading', { name: 'What should we work on?' })
  expect(screen.getAllByRole('button', { name: /Open folder/ }).length).toBeGreaterThanOrEqual(2)
  expect(screen.getByRole('button', { name: /Scratch thread/ })).toBeTruthy()
  expect(screen.queryByText(/Open any folder/)).toBeNull()
})

test('zero-modal DraftThreadCanvas adapts to plain folder vs Git worktree and launches immediately', async () => {
  const user = userEvent.setup()
  const createdThread: Thread = {
    thread_id: 't-new',
    project_id: 'p-git',
    title: 'Add dark mode',
    env_mode: 'worktree',
    runtime_mode: 'auto_edit',
    workspace_path: '/wt/t-new',
    target_branch: 'main',
    state: 'active',
    created_at: 3,
    updated_at: 3,
  }
  const snap: EngineSnapshot = {
    seq: 1,
    projects: [plainProject, gitProject],
    threads: [],
    harnesses: [harness],
    check_templates: [],
  }
  vi.spyOn(api, 'snapshot').mockImplementation(async id => ({
    ...snap,
    ...(id === 't-new'
      ? {
          threads: [createdThread],
          selected: {
            thread: createdThread,
            runs: [],
            interactions: [],
            revisions: [],
            checks: [],
            decisions: [],
            deliveries: [],
            allowed_actions: ['start_run'],
            blockers: [],
          },
        }
      : {}),
  }))
  vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: 't-new',
    summary: { files_changed: 0, added: 0, modified: 0, deleted: 0, additions: 0, deletions: 0 },
    files: [],
  })
  const createThread = vi.spyOn(api, 'createThread').mockResolvedValue({ thread: createdThread, run: null })

  render(<App/>)
  // First project is plain folder: shows Initialize Git, no workspace selector and no hint lecture.
  await screen.findByRole('heading', { name: 'Start a thread' })
  expect(screen.getByRole('button', { name: 'Initialize Git' })).toBeTruthy()
  expect(screen.queryByText(/Plain folder workspace/)).toBeNull()
  expect(screen.queryByRole('button', { name: 'Local folder' })).toBeNull()

  // Click + on the Git project in sidebar -> switches directly to Git DraftThreadCanvas (no modal!).
  await user.click(screen.getByRole('button', { name: 'New thread in agenthub' }))
  expect(screen.queryByText(/Runs directly in this workspace/)).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Local folder' }))
  const workspaceGroup = screen.getByRole('group', { name: 'Workspace mode' })
  expect(workspaceGroup).toBeTruthy()
  expect(workspaceGroup.querySelector('button[aria-pressed="true"]')?.textContent).toContain('Local folder')
  await user.click(screen.getByRole('button', { name: 'New worktree' }))
  expect(screen.getByRole('button', { name: /New worktree · main/ })).toBeTruthy()
  await user.type(screen.getByLabelText('Message'), 'Add dark mode{Enter}')

  await waitFor(() =>
    expect(createThread).toHaveBeenCalledWith(expect.objectContaining({
      project_id: 'p-git',
      env_mode: 'worktree',
      runtime_mode: 'auto_edit',
      target_branch: 'main',
      harness_id: 'codex-acp',
      instruction: 'Add dark mode',
      start_run: true,
    })),
  )
})

test('archiving a dirty worktree prompts for confirmation and retries with force=true', async () => {
  const user = userEvent.setup()
  const thread: Thread = {
    thread_id: 't-dirty',
    project_id: 'p-git',
    title: 'Dirty branch',
    env_mode: 'worktree',
    runtime_mode: 'auto_edit',
    workspace_path: '/wt/dirty',
    target_branch: 'main',
    state: 'active',
    created_at: 1,
    updated_at: 1,
  }
  vi.spyOn(api, 'snapshot').mockResolvedValue({
    seq: 1,
    projects: [gitProject],
    threads: [thread],
    harnesses: [harness],
    check_templates: [],
    selected: {
      thread,
      runs: [],
      interactions: [],
      revisions: [],
      checks: [],
      decisions: [],
      deliveries: [],
      allowed_actions: ['start_run'],
      blockers: [],
    },
  })
  vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: 't-dirty',
    summary: { files_changed: 0, added: 0, modified: 0, deleted: 0, additions: 0, deletions: 0 },
    files: [],
  })
  const del = vi.spyOn(api, 'deleteThread')
    .mockRejectedValueOnce(new ApiError(409, 'WORKSPACE_DIRTY', 'Worktree has uncommitted changes'))
    .mockResolvedValueOnce({ ok: true })

  render(<App/>)
  await screen.findByRole('heading', { name: 'Dirty branch' })
  await user.click(screen.getByRole('button', { name: 'Archive thread Dirty branch' }))
  await screen.findByText('Discard uncommitted worktree changes?')
  await user.click(screen.getByRole('button', { name: /Discard & archive/ }))
  await waitFor(() => expect(del).toHaveBeenCalledWith('t-dirty', true))
})

test('desktop workbench persists thread_id and unsent drafts across reload', async () => {
  let state: WorkbenchState = { thread_id: '', drafts: [] }
  let page = 0
  vi.stubGlobal('mygo', {
    call: vi.fn(async (method: string, ...args: unknown[]) => {
      if (method === 'HostService.Bootstrap') return { base_url: 'http://127.0.0.1:8899', bearer_token: 'fixture' }
      if (method === 'HostService.RestoreWorkbench') return { page: ++page, state }
      if (method === 'HostService.SaveWorkbench') state = structuredClone(args[2] as WorkbenchState)
    }),
  })
  const t1: Thread = {
    thread_id: 't1', project_id: 'p-plain', title: 'Alpha', env_mode: 'local',
    runtime_mode: 'auto_edit', workspace_path: '/tmp/notes', state: 'active', created_at: 1, updated_at: 1,
  }
  vi.spyOn(api, 'snapshot').mockResolvedValue({
    seq: 1,
    projects: [plainProject],
    threads: [t1],
    harnesses: [harness],
    check_templates: [],
    selected: {
      thread: t1, runs: [], interactions: [], revisions: [], checks: [], decisions: [], deliveries: [],
      allowed_actions: ['start_run'], blockers: [],
    },
  })
  const user = userEvent.setup()
  render(<App/>)
  await screen.findByRole('heading', { name: 'Alpha' })
  await user.type(screen.getByLabelText('Message'), 'Unsent draft')
  expect(state.thread_id).toBe('t1')
  expect(state.drafts[0]?.text).toBe('Unsent draft')
})
