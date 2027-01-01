import { afterEach, expect, test, vi } from 'vitest'
import { act, cleanup, render, renderHook, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Review } from '@/features/review/Review'
import { useReviewPanel } from '@/features/review/useReviewPanel'
import { Engine } from '@/features/shell/controls'
import { api, type EngineSnapshot, type Project, type ThreadDetail } from '@/lib/api'

afterEach(() => { cleanup(); vi.restoreAllMocks(); localStorage.clear() })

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

function renderReview(tab = 'diff', project: Project = gitProject, detailOverride: ThreadDetail = detail) {
  const snapshot: EngineSnapshot = {
    seq: 1,
    projects: [project],
    threads: [detailOverride.thread],
    harnesses: [],
    check_templates: ['go-test'],
    selected: detailOverride,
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
        <Review detail={detailOverride} project={project} seq={1} tab={tab} onTab={vi.fn()}/>
      </Engine.Provider>,
    ),
  }
}

function emptyDiff() {
  return vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: 't1',
    summary: { files_changed: 0, added: 0, modified: 0, deleted: 0, additions: 0, deletions: 0 },
    files: [],
  })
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

test('Changes tab folds Checks and Git into compact popovers while keeping safety confirmations', async () => {
  const user = userEvent.setup()
  emptyDiff()
  const approveCmd = vi.spyOn(api, 'approveProjectCommand').mockResolvedValue(gitProject)
  const startCheck = vi.spyOn(api, 'startCheck').mockResolvedValue({
    check_id: 'c1', revision_id: 'r1', content_digest: 'd', check_name: 'unit', stale: false, status: 'running', evidence_json: '{}',
  })
  const deliver = vi.spyOn(api, 'deliver').mockResolvedValue({
    delivery_id: 'd1', revision_id: 'r1', content_digest: 'd', mode: 'branch', state: 'committed', target_spec_json: '{}',
  })

  renderReview('checks')
  expect(screen.getByRole('tab', { name: 'Changes' }).getAttribute('data-state')).toBe('active')
  expect(screen.queryByRole('tab', { name: 'Checks & Ship' })).toBeNull()
  expect(screen.queryByRole('tab', { name: 'Checks' })).toBeNull()

  // /checks routes to Changes and opens the Checks popover; an unapproved check runs only after explicit approval.
  await user.click(await screen.findByRole('button', { name: /Approve & run/ }))
  expect(approveCmd).toHaveBeenCalledWith('p1', ['pnpm', 'test'])
  expect(startCheck).toHaveBeenCalledWith('t1', 'unit', undefined)
  await user.keyboard('{Escape}')

  await user.click(screen.getByRole('button', { name: 'Git' }))
  await user.click(await screen.findByRole('button', { name: /Create branch/ }))
  expect(deliver).toHaveBeenCalledWith('t1', 'branch')

  // Applying to the target branch requires confirming which branch changes.
  await user.click(await screen.findByRole('button', { name: 'Apply to main' }))
  const dialog = await screen.findByRole('dialog')
  expect(deliver).not.toHaveBeenCalledWith('t1', 'local_apply')
  await user.click(within(dialog).getByRole('button', { name: 'Apply to main' }))
  expect(deliver).toHaveBeenCalledWith('t1', 'local_apply')
})

test('Changes tab shows only the latest current check as a compact collapsible strip', async () => {
  emptyDiff()
  const detailWithChecks: ThreadDetail = {
    ...detail,
    checks: [
      {
        check_id: 'c-old', revision_id: 'r1', content_digest: 'd', check_name: 'legacy-lint',
        stale: true, status: 'failed', evidence_json: '{"summary":"old failure"}',
      },
      {
        check_id: 'c-new', revision_id: 'r2', content_digest: 'd', check_name: 'unit',
        stale: false, status: 'failed', evidence_json: '{"summary":"unit broken"}',
      },
    ],
  }
  renderReview('diff', gitProject, detailWithChecks)
  const strip = document.querySelector('.review-check-strip')
  expect(strip).toBeTruthy()
  expect(strip?.textContent).toContain('unit')
  expect(strip?.textContent).toContain('Failed')
  expect(strip?.textContent).not.toContain('legacy-lint')
  expect(screen.queryByText('old failure')).toBeNull()
})

test('review panel stays closed by default, remembers explicit choice, and falls back to Files on plain folders', async () => {
  vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: 't1',
    summary: { files_changed: 3, added: 0, modified: 3, deleted: 0, additions: 10, deletions: 2 },
    files: [],
  })
  const first = renderHook(
    ({ currentDetail, currentProject }) => useReviewPanel(currentDetail, currentProject),
    { initialProps: { currentDetail: detail, currentProject: gitProject } },
  )
  await waitFor(() => expect(first.result.current.changes?.files).toBe(3))
  expect(first.result.current.visible).toBe(false)
  expect(first.result.current.pane).toBe('run')

  act(() => first.result.current.show('diff'))
  expect(first.result.current.visible).toBe(true)
  expect(first.result.current.tab).toBe('diff')

  // Selecting a thread calls show() with no view; the explicit choice must survive.
  act(() => first.result.current.show())
  expect(first.result.current.visible).toBe(true)
  expect(first.result.current.tab).toBe('diff')
  first.unmount()

  const reopened = renderHook(
    ({ currentDetail, currentProject }) => useReviewPanel(currentDetail, currentProject),
    { initialProps: { currentDetail: detail, currentProject: gitProject } },
  )
  expect(reopened.result.current.visible).toBe(true)
  expect(reopened.result.current.tab).toBe('diff')

  const plainProject: Project = {
    ...gitProject,
    project_id: 'p-plain',
    name: 'notes',
    workspace_root: '/workspace/notes',
    vcs: { kind: 'none' },
    config: {},
  }
  const plainDetail: ThreadDetail = {
    ...detail,
    thread: {
      ...detail.thread,
      thread_id: 't2',
      project_id: 'p-plain',
      env_mode: 'local',
      workspace_path: '/workspace/notes',
    },
  }
  reopened.rerender({ currentDetail: plainDetail, currentProject: plainProject })
  expect(reopened.result.current.visible).toBe(true)
  expect(reopened.result.current.tab).toBe('files')

  act(() => reopened.result.current.toggle())
  expect(reopened.result.current.visible).toBe(false)
  reopened.rerender({ currentDetail: detail, currentProject: gitProject })
  expect(reopened.result.current.visible).toBe(false)
  expect(reopened.result.current.pane).toBe('run')
  reopened.unmount()

  const afterReload = renderHook(() => useReviewPanel(detail, gitProject))
  expect(afterReload.result.current.visible).toBe(false)
})
