import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'
import { App } from '@/App'
import { api, type Detail, type Run } from '@/lib/api'
import type { StreamHandlers } from '@/lib/events'

let stream: StreamHandlers
vi.mock('@/lib/events', () => ({
  subscribe(handlers: StreamHandlers) {
    stream = handlers
    handlers.connection(true)
    return () => {}
  },
}))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  localStorage.clear()
})

const run: Run = {
  run_id: 'one', attempt: 1, kind: 'agent', harness_id: 'first', instruction: 'Initial instruction',
  state: 'completed', resource_state: 'quiescent',
}
function detail(title: string): Detail {
  return {
    work: { work_id: title, title, repo_id: 'repo', worktree_path: '/sample/' + title, goal: '',
      target_branch: 'main', branch_name: title, base_commit: 'abc', state: 'open' },
    runs: [], interactions: null, revisions: null, checks: null, decisions: null, deliveries: null,
    blockers: null, allowed_actions: ['start_run'],
  }
}
const input = () => screen.getByLabelText<HTMLTextAreaElement>('Follow-up instruction')
const harness = () => screen.getByRole('combobox', { name: 'Harness' })

async function open() {
  const user = userEvent.setup()
  const alpha = detail('Alpha')
  const beta = detail('Beta')
  const harnesses = ['first', 'second'].map(id => ({ id, display_name: id,
    capabilities: { interactive_permissions: true, session_resume: true } }))
  const start = vi.spyOn(api, 'start').mockResolvedValue(run)
  vi.spyOn(api, 'snapshot').mockImplementation(async id => ({
    seq: 1, selected: id === 'Beta' ? beta : alpha, works: [alpha.work, beta.work], check_templates: [],
    repos: [{ repo_id: 'repo', root_path: '/sample', default_branch: 'main', state: 'active' }],
    harnesses: [...harnesses],
  }))
  vi.spyOn(api, 'output').mockImplementation(async run_id => ({ run_id, content: '', truncated: false }))
  render(<App/>)
  await screen.findByRole('heading', { name: 'Alpha' })
  async function choose(work: string) {
    await user.click(screen.getByRole('button', { name: new RegExp('^' + work) }))
    await screen.findByRole('heading', { name: work })
  }
  async function selectSecond() {
    await user.click(harness())
    await user.click(screen.getByRole('option', { name: 'second' }))
  }
  return { user, alpha, harnesses, choose, selectSecond, start }
}

test('offline dialogs cannot probe or launch, and reconnect rechecks only the selected runner', async () => {
  const probe = vi.spyOn(api, 'probeHarness').mockImplementation(async harness_id => ({
    harness_id, available: true, protocol: 'acp', version: '0.5.0', session_resume: true, session_resume_method: 'resume',
  }))
  const { user } = await open()
  await user.click(screen.getByRole('button', { name: 'Harnesses' }))
  const dialog = () => within(screen.getByRole('dialog'))
  await act(async () => stream.connection(false))
  expect(dialog().getByRole<HTMLButtonElement>('button', { name: 'Probe all' }).disabled).toBe(true)
  await act(async () => { stream.connection(true); await stream.refresh() })
  expect(probe).not.toHaveBeenCalled()
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'New Work' }))
  await dialog().findByText(/0\.5\.0.*session\/resume/)
  const create = dialog().getByRole<HTMLButtonElement>('button', { name: 'Create work' })
  expect(create.disabled).toBe(false)
  await act(async () => stream.connection(false))
  expect(create.disabled).toBe(true)
  expect(dialog().getByRole('status').textContent).toMatch(/Offline/)
  await user.click(dialog().getByRole('combobox', { name: 'Harness' }))
  await user.click(screen.getByRole('option', { name: 'second' }))
  expect(probe).toHaveBeenCalledExactlyOnceWith('first')
  await act(async () => { stream.connection(true); await stream.refresh() })
  expect(probe.mock.calls).toEqual([['first'], ['second']])
  expect(create.disabled).toBe(false)
})

test('keeps text and agent per Work through review and switching, scoped to one workbench', async () => {
  const { user, choose, selectSecond } = await open()
  const storage = JSON.stringify(localStorage)
  await selectSecond()
  await user.type(input(), '  One{Shift>}{Enter}{/Shift}Two  ')
  await user.click(screen.getByRole('button', { name: 'Review' }))
  await screen.findByRole('region', { name: 'Review' })
  await user.click(screen.getByRole('button', { name: 'Conversation' }))
  expect(input().value).toBe('  One\nTwo  ')
  expect(harness().textContent).toBe('second')
  await choose('Beta')
  expect(input().value).toBe('')
  expect(harness().textContent).toBe('first')
  await user.type(input(), 'Separate draft')
  await choose('Alpha')
  expect(input().value).toBe('  One\nTwo  ')
  expect(harness().textContent).toBe('second')
  await choose('Beta')
  expect(input().value).toBe('Separate draft')
  expect(JSON.stringify(localStorage)).toBe(storage)
  const other = within(render(<App/>).container)
  await other.findByRole('heading', { name: 'Alpha' })
  expect(other.getByLabelText<HTMLTextAreaElement>('Follow-up instruction').value).toBe('')
  expect(other.getByRole('combobox', { name: 'Harness' }).textContent).toBe('first')
})

test('uses the available fallback without discarding an explicit agent choice', async () => {
  const { user, selectSecond, harnesses } = await open()
  await selectSecond()
  await user.type(input(), 'Draft')
  const second = harnesses.pop()!
  await act(async () => stream.refresh())
  expect(harness().textContent).toBe('first')
  harnesses.push(second)
  await act(async () => stream.refresh())
  expect(harness().textContent).toBe('second')
  expect(input().value).toBe('Draft')
})

test('keeps a draft across runs and rechecks the latest session for the selected agent', async () => {
  const { user, alpha, selectSecond, start } = await open()
  await selectSecond()
  await user.type(input(), 'Continue')
  const previous = { ...run, harness_id: 'second', harness_session_ref: 'confirmed' }
  alpha.runs = [previous, { ...run, run_id: 'two', attempt: 2, resource_state: 'active', state: 'running' }]
  await act(async () => stream.refresh())
  expect(input().disabled).toBe(true)
  expect(input().value).toBe('Continue')
  alpha.runs = [previous, { ...run, run_id: 'two', attempt: 2 }]
  await act(async () => stream.refresh())
  expect(harness().textContent).toBe('second')
  expect(screen.getByLabelText<HTMLInputElement>('Resume session').checked).toBe(true)
  alpha.runs.push({ ...run, run_id: 'three', attempt: 3, harness_id: 'second' })
  await act(async () => stream.refresh())
  expect(screen.queryByLabelText('Resume session')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Send follow-up' }))
  expect(start).toHaveBeenCalledExactlyOnceWith('Alpha', 'second', 'Continue', false)
  await waitFor(() => expect(input().value).toBe(''))
})

test('retains rejected input and clears only the submitted Work when a retry succeeds after switching', async () => {
  const { user, choose, selectSecond, start } = await open()
  let finish!: (run: Run) => void
  start.mockRejectedValueOnce(new Error('Rejected')).mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  await selectSecond()
  await user.type(input(), '  Retry  {Enter}')
  await screen.findByRole('alert')
  expect(input().value).toBe('  Retry  ')
  await choose('Beta')
  await user.type(input(), '  Retry  ')
  await choose('Alpha')
  await user.click(screen.getByRole('button', { name: 'Start run' }))
  expect(start).toHaveBeenCalledTimes(2)
  expect(start).toHaveBeenLastCalledWith('Alpha', 'second', 'Retry', false)
  expect(input().value).toBe('  Retry  ')
  await choose('Beta')
  await act(async () => finish(run))
  expect(input().value).toBe('  Retry  ')
  await choose('Alpha')
  expect(input().value).toBe('')
  expect(harness().textContent).toBe('second')
})

test.each(['New draft', 'Original'])('a late success preserves a newly typed "%s" after returning', async text => {
  const { user, choose, start } = await open()
  let finish!: (run: Run) => void
  start.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  await user.type(input(), 'Original{Enter}')
  expect(start).toHaveBeenCalledExactlyOnceWith('Alpha', 'first', 'Original', false)
  await choose('Beta')
  await choose('Alpha')
  expect(input().value).toBe('Original')
  await user.clear(input())
  await user.type(input(), text)
  await act(async () => finish(run))
  expect(input().value).toBe(text)
})

test('switching back during a late receipt cannot resubmit the pending instruction', async () => {
  const { user, choose, start, alpha } = await open()
  let finish!: (r: Run) => void
  start.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  await user.type(input(), 'Apply once{Enter}')
  await choose('Beta')
  alpha.runs = [run]
  await choose('Alpha')
  await user.click(input())
  await user.keyboard('{Enter}')
  expect(start).toHaveBeenCalledTimes(1)
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Send follow-up' }).disabled).toBe(true)
  await user.type(input(), ' more')
  await act(async () => finish(run))
  expect(input().value).toBe('Apply once more')
  await user.keyboard('{Enter}')
  expect(start).toHaveBeenCalledTimes(2)
})

test('a fresh-session choice stays with the draft and harness across work switches', async () => {
  const { alpha, user, start, choose, selectSecond } = await open()
  alpha.runs = [
    { ...run, harness_id: 'second', harness_session_ref: 'second-session' },
    { ...run, run_id: 'two', attempt: 2, harness_session_ref: 'first-session' },
  ]
  await act(async () => stream.refresh())
  const resume = () => screen.getByLabelText<HTMLInputElement>('Resume session')
  await user.type(input(), 'New context')
  await user.click(resume())
  await choose('Beta')
  await choose('Alpha')
  expect(resume().checked).toBe(false)
  await selectSecond()
  expect(resume().checked).toBe(true)
  await user.click(harness())
  await user.click(screen.getByRole('option', { name: 'first' }))
  expect(resume().checked).toBe(false)
  await user.click(screen.getByRole('button', { name: 'Send follow-up' }))
  expect(start).toHaveBeenCalledExactlyOnceWith('Alpha', 'first', 'New context', false)
})
