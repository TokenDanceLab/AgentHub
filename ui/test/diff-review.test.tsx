import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Review } from '@/features/review/Review'
import { Engine } from '@/features/shell/controls'
import { api, type EngineSnapshot, type Project, type ThreadDetail } from '@/lib/api'

afterEach(() => { cleanup(); vi.restoreAllMocks() })

const gitProject: Project = {
  project_id: 'p1',
  name: 'demo',
  workspace_root: '/workspace/demo',
  state: 'active',
  vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main', 'dev'] },
  config: {
    checks: [{ name: 'unit', command: ['pnpm', 'test'], approved: false }],
  },
  created_at: 1,
  updated_at: 1,
}

const detail: ThreadDetail = {
  thread: {
    thread_id: 't1', project_id: 'p1', title: 'Live diff', env_mode: 'worktree',
    runtime_mode: 'auto_edit', workspace_path: '/wt/t1', branch_name: 'agenthub/thread-t1',
    base_commit: 'abc', target_branch: 'main', state: 'active', created_at: 1, updated_at: 1,
  },
  runs: [], interactions: [], revisions: [], checks: [], decisions: [], deliveries: [],
  blockers: [], allowed_actions: ['start_run', 'start_check', 'deliver', 'sync_base'],
}

function renderReview(tab = 'diff', project: Project = gitProject) {
  const snapshot: EngineSnapshot = {
    seq: 1,
    projects: [project],
    threads: [detail.thread],
    harnesses: [],
    check_templates: ['go-test'],
    selected: detail,
  }
  const submit = vi.fn(async (fn: () => Promise<unknown>) => { await fn(); return true })
  const controls = {
    snapshot,
    online: true,
    busy: false,
    notice: '',
    liveDelta: null,
    draftProjectID: '',
    select: vi.fn(),
    startDraft: vi.fn(),
    refresh: vi.fn(),
    report: vi.fn(),
    submit,
    dismiss: vi.fn(),
    locked: false,
    stale: false,
    moved: false,
    sync: vi.fn(),
  }
  return {
    submit,
    ...render(
      <Engine.Provider value={controls as never}>
        <Review detail={detail} project={project} seq={1} tab={tab} onTab={vi.fn()}/>
      </Engine.Provider>,
    ),
  }
}

test('live working-tree diff renders files and toggles unified/split without manual capture', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: 't1',
    summary: { files_changed: 1, added: 0, modified: 1, deleted: 0, additions: 1, deletions: 1 },
    files: [{
      path: 'src/app.ts',
      change: 'modified',
      binary: false,
      additions: 1,
      deletions: 1,
      patch: '@@ -1,2 +1,2 @@\n-const a = 1\n+const a = 2\n const b = 3\n',
    }],
  })
  renderReview('diff')
  await screen.findByText('app.ts')
  expect(screen.getByRole('region', { name: 'Unified diff' })).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Split' }))
  expect(screen.getByRole('region', { name: 'Split diff' })).toBeTruthy()
})

test('Checks & Ship approves project checks inline and ships branch in one click', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: 't1',
    summary: { files_changed: 0, added: 0, modified: 0, deleted: 0, additions: 0, deletions: 0 },
    files: [],
  })
  const approveCmd = vi.spyOn(api, 'approveProjectCommand').mockResolvedValue(gitProject)
  const startCheck = vi.spyOn(api, 'startCheck').mockResolvedValue({
    check_id: 'c1', revision_id: 'r1', content_digest: 'd', check_name: 'unit', stale: false, status: 'running', evidence_json: '{}',
  })
  const deliver = vi.spyOn(api, 'deliver').mockResolvedValue({
    delivery_id: 'd1', revision_id: 'r1', content_digest: 'd', mode: 'branch', state: 'committed', target_spec_json: '{}',
  })

  renderReview('checks')
  await user.click(screen.getByRole('button', { name: /Approve & run/ }))
  expect(approveCmd).toHaveBeenCalledWith('p1', ['pnpm', 'test'])
  expect(startCheck).toHaveBeenCalledWith('t1', 'unit', undefined)

  await user.click(screen.getByRole('button', { name: /Create branch/ }))
  expect(deliver).toHaveBeenCalledWith('t1', 'branch')
})
