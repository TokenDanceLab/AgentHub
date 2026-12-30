import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'
import { Rail, RepoForm, WorkForm } from '@/features/works/Works'
import { useControls } from '@/features/shell/controls'
import { api, ApiError, type HarnessProbeResult } from '@/lib/api'

vi.mock('@/features/shell/controls', () => ({ useControls: vi.fn() }))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const repo = { repo_id: 'one', root_path: '/one', default_branch: 'trunk', state: 'active' }
const available = { harness_id: 'a', protocol: 'acp', available: true }

function controls(ids: string[]) {
  vi.mocked(useControls).mockReturnValue({
    snapshot: {
      repos: [repo, { ...repo, repo_id: 'two', root_path: '/two', default_branch: 'stable' }],
      harnesses: ids.map(id => ({ id, display_name: id })),
    },
    locked: false,
    submit: async (command: () => Promise<unknown>) => { await command(); return true },
  } as ReturnType<typeof useControls>)
}

function open(ids = ['a', 'b']) {
  controls(ids)
  const choose = vi.fn()
  const create = vi.spyOn(api, 'create').mockResolvedValue({
    work: { work_id: 'new', repo_id: 'one', title: 'Fix', goal: 'Test', state: 'open',
      target_branch: 'trunk', base_commit: 'abc', branch_name: 'fix', worktree_path: '/fix' },
    run: null,
  })
  render(<WorkForm filter="one" harness={ids[0] || ''} choose={choose}/>)
  fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Fix' } })
  fireEvent.change(screen.getByLabelText('First instruction'), { target: { value: 'Test' } })
  const button = screen.getByRole<HTMLButtonElement>('button', { name: 'Create work' })
  return { user: userEvent.setup(), button, choose, create }
}

test('registration sends an empty branch for engine detection', async () => {
  controls([])
  const registered = vi.fn()
  const register = vi.spyOn(api, 'register').mockResolvedValue(repo)
  render(<RepoForm registered={registered}/>)
  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Repository path'), ' /one ')
  await user.type(screen.getByLabelText('Default branch'), '  ')
  await user.click(screen.getByRole('button', { name: 'Register repository' }))
  expect(register).toHaveBeenCalledWith('/one', '')
  expect(registered).toHaveBeenCalledWith(repo)
})

test('switching repositories resets the override and submits the new default implicitly', async () => {
  vi.spyOn(api, 'probeHarness').mockResolvedValue(available)
  const { user, button, choose, create } = open()
  await user.type(screen.getByPlaceholderText('trunk'), 'old')
  await user.click(screen.getByRole('combobox', { name: 'Repository' }))
  await user.click(screen.getByRole('option', { name: '/two' }))
  expect(screen.getByPlaceholderText<HTMLInputElement>('stable').value).toBe('')
  await user.type(screen.getByLabelText('Target branch'), '  ')
  await user.click(button)
  expect(create.mock.calls).toStrictEqual([[{ repo_id: 'two', harness_id: 'a', start_run: true, title: 'Fix', goal: 'Test' }]])
  expect(choose).toHaveBeenCalledWith('new')
})

test('a failed probe blocks submission until retry succeeds, preserving the override', async () => {
  const probe = vi.spyOn(api, 'probeHarness').mockRejectedValueOnce(Error('Engine offline')).mockResolvedValue(available)
  const { user, button, create } = open()
  await user.type(screen.getByLabelText('Target branch'), ' release/1 ')
  expect(screen.getByRole('status').textContent).toContain('Engine offline')
  expect(button.disabled).toBe(true)
  fireEvent.submit(button.form!)
  expect(create).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  expect(probe.mock.calls).toEqual([['a'], ['a']])
  expect(create).not.toHaveBeenCalled()
  await user.click(button)
  expect(create).toHaveBeenCalledWith(expect.objectContaining({ target_branch: 'release/1', start_run: true }))
})

test('a late successful probe cannot unlock another harness', async () => {
  let resolve!: (value: HarnessProbeResult) => void
  const pending = new Promise<HarnessProbeResult>(done => { resolve = done })
  const probe = vi.spyOn(api, 'probeHarness').mockReturnValueOnce(pending)
    .mockResolvedValue({ ...available, harness_id: 'b', available: false, reason: 'CLI missing' })
  const { user, button, create } = open()
  expect(button.disabled).toBe(true)
  await user.click(screen.getByRole('combobox', { name: 'Harness' }))
  await user.click(screen.getByRole('option', { name: 'b' }))
  expect(probe.mock.calls).toEqual([['a'], ['b']])
  await act(async () => resolve(available))
  expect(screen.getByRole('status').textContent).toContain('CLI missing')
  expect(button.disabled).toBe(true)
  await user.click(screen.getByRole('checkbox'))
  await user.click(button)
  expect(create).toHaveBeenCalledWith(expect.objectContaining({ harness_id: 'b', start_run: false }))
})

test('re-enabling automatic start requires a fresh successful probe', async () => {
  vi.spyOn(api, 'probeHarness').mockResolvedValueOnce(available).mockReturnValue(new Promise(() => {}))
  const { user, button, create } = open()
  await screen.findByText('Harness available.')
  await user.click(screen.getByRole('checkbox'))
  await user.click(screen.getByRole('checkbox'))
  expect(button.disabled).toBe(true)
  await user.click(screen.getByRole('checkbox'))
  await user.click(button)
  expect(create).toHaveBeenCalledWith(expect.objectContaining({ start_run: false }))
})

test('work can be created without a configured harness', async () => {
  const probe = vi.spyOn(api, 'probeHarness')
  const { user, button, create } = open([])
  expect(button.disabled).toBe(true)
  await user.click(screen.getByRole('checkbox'))
  await user.click(button)
  expect(probe).not.toHaveBeenCalled()
  expect(create).toHaveBeenCalledWith(expect.objectContaining({ harness_id: '', start_run: false }))
})

test('a saved work item remains selected if its run cannot start', async () => {
  const { user, button, choose, create } = open(['demo'])
  create.mockRejectedValueOnce(new ApiError(503, 'STORE_BUSY', 'Work saved', { created_work_id: 'saved' }))
  await user.click(button)
  expect(choose).toHaveBeenCalledWith('saved', 'Work saved')
  expect(create).toHaveBeenCalledOnce()
})

test('parallel work keeps each outcome and runner attached to the right keyboard target', async () => {
  const choose = vi.fn()
  const user = userEvent.setup()
  controls(['Pi', 'Codex'])
  const snapshot = vi.mocked(useControls)().snapshot!
  snapshot.works = ['first', 'second', 'manual'].map(id => ({
    work_id: id, repo_id: 'one', title: 'Fix search', goal: '', state: 'open',
    target_branch: 'trunk', base_commit: 'abc', branch_name: id, worktree_path: '/' + id,
  }))
  snapshot.work_summaries = {
    first: { badge: 'capture_failed', harness_id: 'Pi' },
    second: { badge: 'waiting_interaction', harness_id: 'Codex' },
  }
  const rail = () => <Rail filter="one" choose={choose} onFilter={vi.fn()} create={vi.fn()}
    add={vi.fn()} search={vi.fn()} demo={false}/>
  const view = render(rail())
  screen.getByRole('button', { name: /Fix search, Capture failed, Pi/ })
  screen.getByRole('button', { name: /Fix search, Ready to start, trunk/ })
  const waiting = screen.getByRole('button', { name: /Fix search, Needs approval, Codex/ })
  waiting.focus()
  snapshot.work_summaries.first.badge = 'checking'
  snapshot.works.reverse()
  view.rerender(rail())
  screen.getByRole('button', { name: /Fix search, Checking, Pi/ })
  await user.keyboard('{Enter}')
  expect(choose).toHaveBeenCalledWith('second')
})

test('runner icons are local, decorative and bound to the profile ID', async () => {
  vi.spyOn(api, 'probeHarness').mockImplementation(async id => ({ ...available, harness_id: id }))
  const ids = ['codex-acp', 'claude-acp', 'opencode-acp', 'agy', 'pi', 'dsh']
  const { user, create, button } = open([...ids, 'custom'])
  const trigger = screen.getByRole('combobox', { name: 'Harness' })
  await user.click(trigger)
  const images = ids.map(name => screen.getByRole('option', { name }).querySelector('img')!)
  expect(new Set(images.map(image => image.src)).size).toBe(ids.length)
  for (const image of images) {
    expect(image.alt).toBe('')
    expect(new URL(image.src).origin).toBe(location.origin)
  }
  const custom = screen.getByRole('option', { name: 'custom' })
  expect(custom.querySelector('img')).toBeNull()
  await user.click(screen.getByRole('option', { name: 'pi' }))
  expect(trigger.querySelector('img')?.src).toBe(images[4].src)
  await user.click(button)
  expect(create).toHaveBeenCalledWith(expect.objectContaining({ harness_id: 'pi' }))
})
