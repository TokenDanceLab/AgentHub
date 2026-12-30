import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { Review } from '@/features/review/Review'
import { useControls } from '@/features/shell/controls'
import { api, ApiError, type Detail, type DiffFile, type Revision } from '@/lib/api'

vi.mock('@/features/shell/controls', () => ({ useControls: vi.fn() }))

const revision: Revision = {
  work_id: 'w', revision_id: 'rev', seq: 2, state: 'verified',
  base_commit: 'b'.repeat(40), content_digest: 'a'.repeat(64),
}
const detail: Detail = {
  work: { work_id: 'w', repo_id: 'repo', title: 'Test', goal: '', state: 'open', worktree_path: '/example',
    branch_name: 'work', base_commit: revision.base_commit, target_branch: 'main' },
  revisions: [revision], interactions: [], runs: [], checks: [], decisions: [], deliveries: [], allowed_actions: [], blockers: [],
}
const file: DiffFile = {
  path: 'src/price.go', change: 'modified', additions: 100, deletions: 2, binary: false, truncated: true,
  patch: 'diff --git a/src/price.go b/src/price.go\n--- a/src/price.go\n+++ b/src/price.go\n' +
    '@@ -9,2 +12,2 @@\n stable\n-old\n+new\n@@ -10001 +10222 @@\n-second\n+replacement\n',
}
const page = { revision_id: revision.revision_id, content_digest: revision.content_digest, files: [file] }
const report = vi.fn()
const refresh = vi.fn()
const button = (name: string | RegExp) => screen.getByRole<HTMLButtonElement>('button', { name })
const view = (props = detail) => <Review detail={props} tab="diff" onTab={vi.fn()}/>

beforeEach(() => {
  vi.mocked(useControls, { partial: true }).mockReturnValue({ report, refresh })
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

test('shows loaded totals from the engine and navigates files with the list or preview folded', async () => {
  const user = userEvent.setup()
  const second = { ...file, path: 'tests/price.go', truncated: false, additions: 3, deletions: 1, patch: '@@ -1 +1 @@\n-before\n+after\n' }
  const diff = vi.spyOn(api, 'diff').mockResolvedValue({ ...page, files: [file, second] })
  render(view())
  await screen.findByRole('navigation', { name: 'Changed files' })
  expect(screen.getByText('+103')).toBeTruthy()
  expect(screen.getByText('−3')).toBeTruthy()
  expect(screen.getByText(/Patch truncated/)).toBeTruthy()
  await user.click(button('2 files'))
  expect(screen.queryByRole('navigation')).toBeNull()
  expect(button('Previous file').disabled).toBe(true)
  await user.click(button(/src\/.*price\.go/))
  expect(screen.queryByRole('region', { name: 'Unified diff' })).toBeNull()
  expect(screen.getByText(/Patch truncated/)).toBeTruthy()
  await user.click(button('Next file'))
  expect(screen.getByRole('heading', { name: /tests\/.*price\.go/ })).toBeTruthy()
  expect(screen.getByRole('region', { name: 'Unified diff' }).textContent).toContain('+after')
  expect(screen.queryByText(/Patch truncated/)).toBeNull()
  expect(button('Next file').disabled).toBe(true)
  await user.click(button('2 files'))
  const files = within(screen.getByRole('navigation', { name: 'Changed files' }))
  expect(files.getByRole('button', { current: true }).title).toBe('tests/price.go')
  await user.click(files.getByRole('button', { name: /src\// }))
  expect(screen.getByText(/Patch truncated/)).toBeTruthy()
  expect(diff).toHaveBeenCalledTimes(1)
})

test('retains Git headers, mode changes and multi-hunk offsets when hiding context in split view', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'diff').mockResolvedValue({ ...page, files: [
    { ...file, patch: file.patch!.replace('---', 'old mode 100644\nnew mode 100755\n---') },
  ] })
  render(view())
  const modes = await screen.findByText('old mode 100644 · new mode 100755')
  await user.click(modes)
  expect(modes.closest('details')?.open).toBe(true)
  expect(screen.getByText(/diff --git/).textContent).toContain('+++ b/src/price.go')
  await user.click(button('Split'))
  await user.click(button('Hide context'))
  const diff = within(screen.getByRole('region', { name: 'Split diff' }))
  expect(diff.queryByText('stable')).toBeNull()
  expect(diff.getAllByTitle('Original line').map(el => el.textContent)).toEqual(['10', '10001'])
  expect(diff.getAllByTitle('New line').map(el => el.textContent)).toEqual(['13', '10222'])
  await user.click(button('Show context'))
  expect(diff.getAllByText('stable')).toHaveLength(2)
})

test('keeps the loaded preview on page failure and retries the same cursor without double-counting', async () => {
  const user = userEvent.setup()
  const error = new ApiError(409, 'STALE_REVISION', 'Out of date')
  const diff = vi.spyOn(api, 'diff').mockResolvedValueOnce({ ...page, next_cursor: 'page2' })
    .mockRejectedValueOnce(error).mockResolvedValueOnce({ ...page, files: [
      { ...file, path: 'logo.png', binary: true, additions: 0, deletions: 0, patch: undefined, truncated: false },
    ] })
  render(view())
  await screen.findByRole('button', { name: '1 file loaded' })
  await user.click(button('Load more files'))
  expect(report).toHaveBeenCalledWith(error, revision.revision_id)
  expect(refresh).toHaveBeenCalledTimes(1)
  expect(screen.getByRole('region', { name: 'Unified diff' })).toBeTruthy()
  await user.click(button('Retry diff'))
  await screen.findByRole('button', { name: '2 files' })
  expect(diff.mock.calls.map(call => call[2])).toEqual(['', 'page2', 'page2'])
  expect(within(screen.getByRole('navigation')).getAllByRole('button')).toHaveLength(2)
  expect(screen.queryByRole('button', { name: 'Load more files' })).toBeNull()
})

test('rejects a mismatched page and replaces a previous preview when the revision fingerprint changes', async () => {
  const user = userEvent.setup()
  const updated = { ...revision, content_digest: 'c'.repeat(64) }
  const diff = vi.spyOn(api, 'diff').mockResolvedValueOnce(page).mockResolvedValueOnce(page)
    .mockResolvedValueOnce({ ...page, content_digest: updated.content_digest, files: null })
  const { rerender } = render(view())
  await screen.findByRole('region', { name: 'Unified diff' })
  rerender(view({ ...detail, revisions: [updated] }))
  await screen.findByRole('button', { name: 'Retry diff' })
  expect(report).toHaveBeenCalledWith(expect.objectContaining({ message: expect.stringMatching(/fingerprint/) }), 'rev')
  expect(screen.queryByText('-old')).toBeNull()
  await user.click(button('Retry diff'))
  await screen.findByText('No file changes.')
  expect(diff.mock.calls[2].slice(0, 3)).toEqual(['rev', updated.content_digest, ''])
})

test('reveals and copies only the selected fingerprint and reports clipboard failure', async () => {
  const user = userEvent.setup()
  const write = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValueOnce().mockRejectedValueOnce(Error('denied'))
  const older = { ...revision, seq: 1, revision_id: 'old', content_digest: 'd'.repeat(64) }
  vi.spyOn(api, 'diff').mockImplementation(async (revision_id, content_digest) => ({ revision_id, content_digest, files: [] }))
  render(view({ ...detail, revisions: [older, revision] }))
  expect(screen.queryByText(revision.content_digest)).toBeNull()
  await user.click(button('Revision fingerprint'))
  expect(screen.getByText(revision.content_digest)).toBeTruthy()
  await user.click(button('Copy'))
  expect(write).toHaveBeenCalledWith(revision.content_digest)
  await user.selectOptions(screen.getByLabelText('Revision'), 'old')
  expect(screen.getByText(older.content_digest)).toBeTruthy()
  await user.click(button('Copy'))
  expect(write).toHaveBeenLastCalledWith(older.content_digest)
  expect(report).toHaveBeenCalledWith(expect.objectContaining({ message: expect.stringMatching(/Clipboard unavailable/) }))
})
