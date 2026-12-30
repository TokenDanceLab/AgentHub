import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'
import { App } from '@/App'
import { api, type Detail, type Run } from '@/lib/api'
import type { StreamHandlers } from '@/lib/events'
import type { WorkbenchState } from '@/lib/host'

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
  vi.unstubAllGlobals()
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

async function open(ids = ['first', 'second']) {
  const user = userEvent.setup()
  const alpha = detail('Alpha')
  const beta = detail('Beta')
  const harnesses = ids.map(id => ({ id, display_name: id,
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
  return { user, alpha, beta, harnesses, choose, selectSecond, start }
}

function desktop(initial: WorkbenchState = { work_id: '', drafts: [] }) {
  let state = initial
  let page = 0
  const call = vi.fn(async (method: string, ...args: unknown[]) => {
    if (method === 'HostService.Bootstrap') return { base_url: 'http://localhost:8899', bearer_token: 'fixture' }
    if (method === 'HostService.RestoreWorkbench') return { page: ++page, state }
    if (method === 'HostService.SaveWorkbench') state = structuredClone(args[2] as WorkbenchState)
  })
  vi.stubGlobal('mygo', { call })
  return { call, saved: () => state }
}

async function reload(work: string) {
  cleanup()
  render(<App/>)
  await screen.findByRole('heading', { name: work })
}

test('desktop reload restores the selected Work and independent unsent drafts without replay', async () => {
  const { call, saved } = desktop()
  const { user, choose, beta, selectSecond, start } = await open()
  const storage = JSON.stringify([localStorage, sessionStorage])
  await user.type(input(), 'For Alpha')
  beta.runs = [
    { ...run, harness_id: 'second', harness_session_ref: 'session' },
    { ...run, run_id: 'two', attempt: 2 },
  ]
  await choose('Beta')
  await selectSecond()
  await user.click(screen.getByLabelText('Resume session'))
  await user.type(input(), '  改动{Shift>}{Enter}{/Shift}二  ')
  expect(saved()).toEqual({ work_id: 'Beta', drafts: [
    { work_id: 'Beta', text: '  改动\n二  ', harness_id: 'second', fresh_sessions: ['second'] },
    { work_id: 'Alpha', text: 'For Alpha', harness_id: '', fresh_sessions: [] },
  ] })
  const writes = call.mock.calls.filter(([method]) => method === 'HostService.SaveWorkbench')
  expect(writes.map(([, page, seq]) => [page, seq])).toEqual(writes.map((_, i) => [1, i + 1]))
  await reload('Beta')
  expect(input().value).toBe('  改动\n二  ')
  expect(harness().textContent).toBe('second')
  expect(screen.getByLabelText<HTMLInputElement>('Resume session').checked).toBe(false)
  expect(start).not.toHaveBeenCalled()
  expect(JSON.stringify([localStorage, sessionStorage])).toBe(storage)
  await user.click(screen.getByRole('button', { name: 'Send follow-up' }))
  expect(start).toHaveBeenCalledExactlyOnceWith('Beta', 'second', '改动\n二', false)
  await waitFor(() => expect(input().value).toBe(''))
  await reload('Beta')
  expect(input().value).toBe('')
  expect(screen.getByLabelText<HTMLInputElement>('Resume session').checked).toBe(true)
  await choose('Alpha')
  expect(input().value).toBe('For Alpha')
  await user.clear(input())
  await reload('Alpha')
  expect(input().value).toBe('')
  expect(saved().drafts.some(d => d.text)).toBe(false)
  expect(start).toHaveBeenCalledTimes(1)
})

test('desktop keeps long configured runner IDs and fresh-session choices across reloads', async () => {
  const id = '界'.repeat(85) + 'ab'
  const ids = Array.from({ length: 17 }, (_, n) => 'runner-' + n)
  const { saved } = desktop({ work_id: 'Alpha', drafts: [
    { work_id: 'Beta', text: '', harness_id: 'first', fresh_sessions: ids },
  ] })
  const { user, choose, harnesses, beta, start } = await open(['first', ...ids, id])
  harnesses.at(-1)!.display_name = 'Custom runner'
  beta.runs = [
    { ...run, harness_id: id, harness_session_ref: 'prior' },
    { ...run, run_id: 'two', attempt: 2 },
  ]
  await choose('Beta')
  await user.click(harness())
  await user.click(screen.getByRole('option', { name: 'Custom runner' }))
  await user.click(screen.getByLabelText('Resume session'))
  await user.type(input(), 'Keep this draft')
  const draft = saved().drafts[0]
  expect(draft.harness_id).toBe(id)
  expect(draft.fresh_sessions).toEqual([...ids, id])
  await reload('Beta')
  expect(input().value).toBe('Keep this draft')
  expect(harness().textContent).toBe('Custom runner')
  expect(screen.getByLabelText<HTMLInputElement>('Resume session').checked).toBe(false)
  expect(saved().drafts[0].fresh_sessions).toEqual([...ids, id])
  expect(start).not.toHaveBeenCalled()
})

test('desktop restores text when the host has no session preferences', async () => {
  desktop({ work_id: 'Alpha', drafts: [
    { work_id: 'Alpha', text: 'Keep the text', harness_id: '', fresh_sessions: null },
  ] })
  const { start } = await open()
  expect(input().value).toBe('Keep the text')
  expect(start).not.toHaveBeenCalled()
})

test('desktop ignores removed Works and runners, preserving text only for the matching Work', async () => {
  const { saved } = desktop({ work_id: 'gone', drafts: [
    { work_id: 'gone', text: 'Other task', harness_id: 'second', fresh_sessions: [] },
    { work_id: 'Beta', text: 'Still here', harness_id: 'removed', fresh_sessions: ['removed'] },
  ] })
  const { choose, start } = await open()
  expect(api.snapshot).not.toHaveBeenCalledWith('gone', expect.anything())
  expect(input().value).toBe('')
  expect(saved()).toEqual({ work_id: 'Alpha', drafts: [
    { work_id: 'Beta', text: 'Still here', harness_id: '', fresh_sessions: [] },
  ] })
  await choose('Beta')
  expect(input().value).toBe('Still here')
  expect(harness().textContent).toBe('first')
  expect(start).not.toHaveBeenCalled()
})

test('desktop keeps rejected input but does not restore an in-flight submission or lock', async () => {
  desktop()
  const { user, start } = await open()
  let finish!: (r: Run) => void
  start.mockRejectedValueOnce(new Error('Rejected')).mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  await user.type(input(), 'Original{Enter}')
  await screen.findByRole('alert')
  await reload('Alpha')
  expect(input().value).toBe('Original')
  await user.click(screen.getByRole('button', { name: 'Start run' }))
  await reload('Alpha')
  expect(input().value).toBe('')
  await user.type(input(), 'Next')
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Start run' }).disabled).toBe(false)
  await act(async () => finish(run))
  await reload('Alpha')
  expect(input().value).toBe('Next')
  expect(start).toHaveBeenCalledTimes(2)
})

test('desktop recovers a new edit while the previous submission is still awaiting a receipt', async () => {
  desktop()
  const { user, start, choose } = await open()
  let finish!: (r: Run) => void
  start.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  await user.type(input(), 'Submitted{Enter}')
  await choose('Beta')
  await choose('Alpha')
  await user.clear(input())
  await user.type(input(), 'New draft')
  await reload('Alpha')
  await act(async () => finish(run))
  expect(input().value).toBe('New draft')
  expect(start).toHaveBeenCalledExactlyOnceWith('Alpha', 'first', 'Submitted', false)
})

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
  screen.getByRole('textbox', { description: '' })
  await user.type(input(), 'Continue')
  const previous = { ...run, harness_id: 'second', harness_session_ref: 'confirmed' }
  alpha.runs = [previous, { ...run, run_id: 'two', attempt: 2, resource_state: 'active', state: 'running' }]
  await act(async () => stream.refresh())
  expect(input().disabled).toBe(true)
  screen.getByRole('textbox', { description: '' })
  expect(input().value).toBe('Continue')
  alpha.runs = [previous, { ...run, run_id: 'two', attempt: 2 }]
  await act(async () => stream.refresh())
  expect(harness().textContent).toBe('second')
  expect(screen.getByLabelText<HTMLInputElement>('Resume session').checked).toBe(true)
  screen.getByRole('textbox', { description: '' })
  alpha.runs.push({ ...run, run_id: 'three', attempt: 3, harness_id: 'second' })
  await act(async () => stream.refresh())
  expect(screen.queryByLabelText('Resume session')).toBeNull()
  screen.getByRole('textbox', { description: /starts a new session/ })
  await user.click(screen.getByRole('button', { name: 'Send follow-up' }))
  expect(start).toHaveBeenCalledExactlyOnceWith('Alpha', 'second', 'Continue', false)
  await waitFor(() => expect(input().value).toBe(''))
})

test('a saved first instruction can be edited when launch failed before creating a turn', async () => {
  const { user, alpha, start } = await open()
  alpha.work.goal = 'Fix search\nTest the empty result'
  await act(async () => stream.refresh())
  const reuse = screen.getByRole<HTMLButtonElement>('button', { name: /Use in draft.*first instruction/ })
  await user.type(input(), '  ')
  expect(reuse.disabled).toBe(true)
  await user.clear(input())
  await user.click(reuse)
  expect(input().value).toBe(alpha.work.goal)
  expect(document.activeElement).toBe(input())
  expect(start).not.toHaveBeenCalled()
  expect(screen.queryByLabelText('Resume session')).toBeNull()
  await user.keyboard(' too{Enter}')
  expect(start).toHaveBeenCalledExactlyOnceWith('Alpha', 'first', alpha.work.goal + ' too', false)
})

test('stopped turns copy only their instruction into an empty draft without switching agents or replaying', async () => {
  const { user, alpha, choose, selectSecond, start } = await open()
  const storage = JSON.stringify(localStorage)
  alpha.runs = ['failed', 'cancelled', 'interrupted'].map((state, i) => ({
    ...run, work_id: 'Alpha', run_id: state, attempt: i + 1, state,
    harness_id: i === 1 ? 'second' : 'first', harness_session_ref: state + '-session',
    instruction: '  Original ' + state + '\nKeep formatting  ',
  }))
  alpha.runs.push(
    { ...run, kind: 'check', run_id: 'check', attempt: 4, state: 'failed', instruction: 'Check only' },
    { ...run, work_id: 'Beta', run_id: 'other', attempt: 5, state: 'failed', instruction: 'Foreign instruction' },
  )
  await act(async () => stream.refresh())
  const reuse = (n: number) => screen.getByRole<HTMLButtonElement>('button', { name: 'Use in draft from turn ' + n })
  const resume = () => screen.getByLabelText<HTMLInputElement>('Resume session')
  expect(screen.queryByText(/Check only|Foreign instruction/)).toBeNull()
  expect(screen.getAllByRole('button', { name: /Use in draft/ })).toHaveLength(3)
  expect(resume().checked).toBe(true)
  screen.getByRole('textbox', { description: /uncheck it to start fresh/ })
  await user.click(resume())
  screen.getByRole('textbox', { description: /starts a new session/ })
  await user.type(input(), 'Unsent')
  await user.click(reuse(1))
  expect(input().value).toBe('Unsent')
  for (const n of [1, 3, 2]) {
    await user.clear(input())
    reuse(n).focus()
    await user.keyboard('{Enter}')
    expect(document.activeElement).toBe(input())
    fireEvent.keyDown(input(), { key: 'Enter', repeat: true })
    expect(input().value).toBe(alpha.runs[n - 1].instruction)
    expect(harness().textContent).toBe('first')
    expect(resume().checked).toBe(false)
    expect(reuse(n).disabled).toBe(true)
  }
  expect(start).not.toHaveBeenCalled()
  await choose('Beta')
  expect(input().value).toBe('')
  expect(screen.queryByLabelText('Resume session')).toBeNull()
  expect(screen.queryByRole('button', { name: /Use in draft/ })).toBeNull()
  await choose('Alpha')
  expect(input().value).toBe(alpha.runs[1].instruction)
  await selectSecond()
  expect(resume().checked).toBe(true)
  await user.click(screen.getByRole('button', { name: 'Send follow-up' }))
  expect(start).toHaveBeenCalledExactlyOnceWith('Alpha', 'second', alpha.runs[1].instruction.trim(), true)
  expect(JSON.stringify(localStorage)).toBe(storage)
})

test('completion without changes allows a follow-up and only the selected runner’s own history gets a hint', async () => {
  const { user, alpha, harnesses, selectSecond, start } = await open()
  harnesses[0].capabilities.session_resume = false
  alpha.runs = [{ ...run, work_id: 'Alpha', harness_session_ref: 'old' }]
  await act(async () => stream.refresh())
  expect(screen.queryByRole('button', { name: /Use in draft|files? changed/ })).toBeNull()
  expect(screen.queryByRole('alert')).toBeNull()
  expect(screen.queryByLabelText('Resume session')).toBeNull()
  screen.getByRole('textbox', { description: /starts a new session/ })
  await selectSecond()
  expect(screen.queryByText(/new session/)).toBeNull()
  expect(screen.queryByLabelText('Resume session')).toBeNull()
  await user.type(input(), 'Follow up{Enter}')
  expect(start).toHaveBeenCalledExactlyOnceWith('Alpha', 'second', 'Follow up', false)
})

test('offline actions stay inert and manual capture works when no runners remain', async () => {
  const { user, alpha, harnesses, start } = await open()
  const capture = vi.spyOn(api, 'capture').mockResolvedValue({
    work_id: 'Alpha', revision_id: 'r1', seq: 1, base_commit: 'abc', content_digest: 'abc', state: 'draft',
  })
  alpha.allowed_actions = ['start_run', 'capture_revision']
  alpha.runs = [{ ...run, state: 'interrupted', harness_session_ref: 'saved' }]
  await act(async () => stream.refresh())
  await act(async () => stream.connection(false))
  const captureButton = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Capture' })
  const reuse = () => screen.getByRole<HTMLButtonElement>('button', { name: /Use in draft/ })
  expect(reuse().disabled).toBe(true)
  expect(screen.getByLabelText<HTMLInputElement>('Resume session').disabled).toBe(true)
  expect(input().disabled).toBe(true)
  await user.click(captureButton())
  expect(capture).not.toHaveBeenCalled()
  await act(async () => { stream.connection(true); await stream.refresh() })
  await user.click(reuse())
  expect(input().value).toBe(run.instruction)
  harnesses.length = 0
  await act(async () => stream.refresh())
  expect(input().disabled).toBe(true)
  expect(input().value).toBe(run.instruction)
  expect(screen.queryByLabelText('Resume session')).toBeNull()
  screen.getByRole('textbox', { description: /isolated worktree.*Capture/ })
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Send follow-up' }).disabled).toBe(true)
  await user.click(captureButton())
  expect(capture).toHaveBeenCalledExactlyOnceWith('Alpha')
  expect(start).not.toHaveBeenCalled()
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
