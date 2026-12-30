import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { RunOutput } from '@/features/run/RunOutput'
import { api, type Detail, type Interaction, type Run } from '@/lib/api'
import type { ExecutionPaneProps } from '@/types/workbench'

const run: Run = {
  run_id: 'r', attempt: 1, kind: 'agent', harness_id: 'demo', instruction: 'Fix the sum',
  state: 'running', resource_state: 'active',
}
const permission: Interaction = {
  interaction_id: 'i', run_id: 'r', kind: 'permission', state: 'pending', tier: 'T1',
  scope_key: 'edit', action_summary: 'Edit file', payload_json: '{"paths":["sum.go"],"private":"hidden"}',
}
const detail: Detail = {
  work: { work_id: 'w', repo_id: 'repo', worktree_path: '/tree', title: 'Sum', goal: 'Fix',
    target_branch: 'main', base_commit: 'abc', branch_name: 'work', state: 'open' },
  runs: [run], interactions: [permission], revisions: null, checks: null, decisions: null,
  deliveries: null, blockers: null, allowed_actions: ['cancel_run', 'decide_interaction'],
}
const props: ExecutionPaneProps = {
  detail, online: true, liveDelta: null, defaultHarnessId: 'demo', onChanged: vi.fn(), onError: vi.fn(),
  harnesses: [{ id: 'demo', display_name: 'Local demo',
    capabilities: { interactive_permissions: true, session_resume: false } }],
}
const page = { run_id: 'r', content: '', truncated: false }
const outputProps = { run, online: true, liveDelta: null, onError: props.onError }
beforeEach(() => {
  vi.spyOn(api, 'output').mockResolvedValue(page)
  vi.spyOn(api, 'decide').mockResolvedValue({ ok: true })
})
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.clearAllMocks(); vi.unstubAllGlobals() })

test('merges buffered deltas with replay and drops repeated sequences and unrelated runs', async () => {
  let resolve!: (value: typeof page & { next_cursor: string }) => void
  vi.mocked(api.output).mockReturnValueOnce(new Promise(done => { resolve = done }))
  const { rerender } = render(<ExecutionPane {...props}/>)
  function delta(id: number, seq: number, text: string, run = 'r') {
    rerender(<ExecutionPane {...props} liveDelta={{ id, seq, text, run }}/>)
  }
  delta(1, 1, 'Hello')
  delta(2, 2, ' world')
  resolve({ ...page, content: 'Hello', next_cursor: '1' })
  await screen.findByText('Hello world')
  delta(3, 2, ' world')
  delta(4, 3, 'ignored', 'other')
  delta(5, 3, '!')
  expect(screen.getByText('Hello world!')).toBeTruthy()
})

test('expands thinking and tool output separately and keeps fenced traces inert', async () => {
  const user = userEvent.setup()
  vi.mocked(api.output).mockResolvedValue({ ...page, content:
    '[thinking] Inspect inputs\n[tool_call] Read sum.go\n[tool_result] found sum\n```go\n[tool_call] example\n```\n![offsite](https://example.com/x)' })
  render(<ExecutionPane {...props}/>)
  const thinking = await screen.findByRole('button', { name: /Thinking/ })
  expect(screen.queryByText('Inspect inputs')).toBeNull()
  await user.click(thinking)
  expect(screen.getByText('Inspect inputs')).toBeTruthy()
  await user.click(thinking)
  expect(screen.queryByText('Inspect inputs')).toBeNull()
  expect(screen.queryByText('found sum')).toBeNull()
  await user.click(screen.getByRole('button', { name: /Read sum.go/ }))
  expect(screen.getByText('found sum')).toBeTruthy()
  expect(screen.queryByRole('img')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Copy code' }))
  expect(await navigator.clipboard.readText()).toBe('[tool_call] example')
})

test.each([['Approve once', 'approved_once'], ['Allow for this run', 'approved_for_run'], ['Reject', 'rejected']])(
  'T1 %s binds the pending request and prevents duplicate submission', async (name, decision) => {
    render(<ExecutionPane {...props}/>)
    expect(screen.getByText('sum.go')).toBeTruthy()
    expect(screen.queryByText(/hidden/)).toBeNull()
    const button = screen.getByRole('button', { name })
    fireEvent.click(button)
    fireEvent.click(button)
    await screen.findByText('Decision sent')
    expect(api.decide).toHaveBeenCalledExactlyOnceWith(permission, decision, undefined)
  })

test('T2 blocks run grants and implicit Enter, and submits explicit shortcuts through the normal decision path', async () => {
  const item = { ...permission, tier: 'T2' as const }
  render(<ExecutionPane {...props} detail={{ ...detail, interactions: [item] }}/>)
  expect(screen.queryByText('Allow for this run')).toBeNull()
  const approve = screen.getByText('Approve once')
  fireEvent.keyDown(approve, { key: 'r', altKey: true })
  expect(fireEvent.keyDown(approve, { key: 'Enter' })).toBe(false)
  expect(api.decide).not.toHaveBeenCalled()
  fireEvent.keyDown(approve, { key: 'a', altKey: true })
  await screen.findByText('Decision sent')
  expect(api.decide).toHaveBeenCalledExactlyOnceWith(item, 'approved_once', undefined)
})

test('offline actions are inert and stop targets the active agent, ignoring checks', async () => {
  const cancel = vi.spyOn(api, 'cancel').mockResolvedValue({ ok: true })
  const { rerender } = render(<ExecutionPane {...props} online={false}/>)
  fireEvent.click(screen.getByText('Stop run'))
  fireEvent.click(screen.getByText('Approve once'))
  expect(api.decide).not.toHaveBeenCalled()
  expect(cancel).not.toHaveBeenCalled()
  rerender(<ExecutionPane {...props} detail={{ ...detail, runs: [run, { ...run, run_id: 'check', kind: 'check' }] }}/>)
  fireEvent.click(screen.getByText('Stop run'))
  await waitFor(() => expect(props.onChanged).toHaveBeenCalledOnce())
  expect(cancel).toHaveBeenCalledExactlyOnceWith('r')
})

test('draft recovery waits for quiescence and leaves the active approval untouched', async () => {
  const user = userEvent.setup()
  const start = vi.spyOn(api, 'start').mockResolvedValue(run)
  vi.mocked(api.output).mockImplementation(async run_id => ({ ...page, run_id }))
  const failed: Run = { ...run, run_id: 'previous', state: 'failed', resource_state: 'draining' }
  const { rerender } = render(<ExecutionPane {...props} detail={{ ...detail, runs: [failed] }}/>)
  expect(screen.queryByRole('button', { name: /Use in draft/ })).toBeNull()
  rerender(<ExecutionPane {...props} detail={{ ...detail,
    runs: [{ ...failed, resource_state: 'quiescent' }, { ...run, attempt: 2 }] }}/>)
  const reuse = screen.getByRole<HTMLButtonElement>('button', { name: /Use in draft/ })
  expect(reuse.disabled).toBe(true)
  await user.click(reuse)
  expect(screen.getByLabelText<HTMLTextAreaElement>('Follow-up instruction').value).toBe('')
  expect(start).not.toHaveBeenCalled()
  expect(api.decide).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Approve once' }))
  expect(api.decide).toHaveBeenCalledExactlyOnceWith(permission, 'approved_once', undefined)
})

test('preserves a failed draft, respects IME and Shift+Enter, then clears on successful send', async () => {
  const start = vi.spyOn(api, 'start').mockRejectedValueOnce(new Error('retry')).mockResolvedValue(run)
  const user = userEvent.setup()
  render(<ExecutionPane {...props} detail={{ ...detail, interactions: [], runs: [], allowed_actions: ['start_run'] }}/>)
  const input = screen.getByLabelText('Follow-up instruction') as HTMLTextAreaElement
  await user.type(input, 'One{Shift>}{Enter}{/Shift}Two')
  fireEvent.keyDown(input, { key: 'Enter', isComposing: true })
  expect(start).not.toHaveBeenCalled()
  await user.keyboard('{Enter}')
  await waitFor(() => expect(props.onError).toHaveBeenCalledOnce())
  expect(input.value).toBe('One\nTwo')
  await user.click(screen.getByLabelText('Start run'))
  await waitFor(() => expect(input.value).toBe(''))
  expect(start).toHaveBeenLastCalledWith('w', 'demo', 'One\nTwo', false)
})

test('recovers a missing frame while the initial replay is still in flight', async () => {
  vi.mocked(api.output)
    .mockResolvedValueOnce({ ...page, content: 'one', next_cursor: '1' })
    .mockResolvedValueOnce({ ...page, content: ' two three', next_cursor: '3' })
  render(<ExecutionPane {...props} liveDelta={{ run: 'r', id: 1, seq: 3, text: ' three' }}/>)
  expect(await screen.findByText('one two three')).toBeTruthy()
  expect(api.output).toHaveBeenLastCalledWith('r', '1', expect.any(AbortSignal))
})

test('failed decisions remain actionable and clarification submits only a trimmed answer', async () => {
  const item = { ...permission, kind: 'clarification' as const }
  vi.mocked(api.decide).mockRejectedValueOnce(new Error('offline'))
  const user = userEvent.setup()
  render(<ExecutionPane {...props} detail={{ ...detail, interactions: [item] }}/>)
  await user.type(screen.getByLabelText('Answer'), '  Keep both  {Enter}')
  await waitFor(() => expect(props.onError).toHaveBeenCalledOnce())
  await user.click(screen.getByRole('button', { name: 'Answer' }))
  await screen.findByText('Decision sent')
  expect(api.decide).toHaveBeenLastCalledWith(item, 'answered', 'Keep both')
})

test('capture follows engine actions and is scoped to the selected work', async () => {
  const capture = vi.spyOn(api, 'capture').mockRejectedValue(new Error('stale work'))
  const { rerender } = render(<ExecutionPane {...props}/>)
  fireEvent.click(screen.getByText('Capture'))
  expect(capture).not.toHaveBeenCalled()
  rerender(<ExecutionPane {...props} detail={{ ...detail, runs: [], interactions: [], allowed_actions: ['capture_revision'] }}/>)
  fireEvent.click(screen.getByText('Capture'))
  await waitFor(() => expect(props.onError).toHaveBeenCalledOnce())
  expect(capture).toHaveBeenCalledExactlyOnceWith('w')
  expect(props.onChanged).not.toHaveBeenCalled()
})

test('a follow-up keeps earlier turns in the same conversation without inheriting a stale session', async () => {
  const user = userEvent.setup()
  const start = vi.spyOn(api, 'start').mockResolvedValue(run)
  const harnesses = [{ ...props.harnesses[0], capabilities: { interactive_permissions: true, session_resume: true } }]
  const previous = { ...run, harness_session_ref: 'previous', resource_state: 'quiescent' as const }
  const last = { ...run, run_id: 'last', attempt: 2, resource_state: 'quiescent' as const }
  const selected = { ...detail, runs: [previous], interactions: [], allowed_actions: ['start_run'] }
  vi.mocked(api.output).mockImplementation(async id => ({ ...page, run_id: id, content: 'Transcript ' + id }))
  const { rerender } = render(<ExecutionPane {...props} detail={selected} harnesses={harnesses}/>)
  await screen.findByText('Transcript r')
  expect(screen.getByLabelText('Resume session')).toBeTruthy()
  rerender(<ExecutionPane {...props} harnesses={harnesses} detail={{ ...selected, runs: [previous, last] }}/>)
  await screen.findByText('Transcript last')
  expect(screen.getAllByText('Transcript r')).toHaveLength(1)
  expect(screen.getAllByRole('region', { name: 'Conversation' })).toHaveLength(1)
  expect(screen.queryByLabelText('Resume session')).toBeNull()
  await user.type(screen.getByLabelText('Follow-up instruction'), 'Try again{Enter}')
  expect(start).toHaveBeenCalledWith('w', 'demo', 'Try again', false)
})

test('a failed resume before binding can retry the confirmed session', async () => {
  const user = userEvent.setup()
  const start = vi.spyOn(api, 'start').mockResolvedValue(run)
  const latest = { ...run, state: 'failed', error_message: 'Launcher unavailable',
    harness_session_ref: 'confirmed', resource_state: 'quiescent' as const }
  const harnesses = [{ ...props.harnesses[0], capabilities: { interactive_permissions: true, session_resume: true } }]
  render(<ExecutionPane {...props} harnesses={harnesses}
    detail={{ ...detail, runs: [latest], interactions: [], allowed_actions: ['start_run'] }}/>)
  await user.type(screen.getByLabelText('Follow-up instruction'), 'Try again{Enter}')
  expect(start).toHaveBeenCalledWith('w', 'demo', 'Try again', true)
})

test('returning to an earlier harness resumes its session', async () => {
  const user = userEvent.setup()
  const start = vi.spyOn(api, 'start').mockResolvedValue(run)
  const previous = { ...run, harness_session_ref: 'session', resource_state: 'quiescent' as const }
  const latest = { ...previous, run_id: 'next', harness_id: 'other', harness_session_ref: undefined }
  const resumable = { ...props.harnesses[0], capabilities: { interactive_permissions: true, session_resume: true } }
  render(<ExecutionPane {...props} harnesses={[resumable, { ...resumable, id: 'other' }]}
    detail={{ ...detail, runs: [previous, latest], interactions: [], allowed_actions: ['start_run'] }}/>)
  await user.click(screen.getByRole('combobox', { name: 'Harness' }))
  await user.click(screen.getAllByRole('option')[0])
  await user.type(screen.getByLabelText('Follow-up instruction'), 'Continue{Enter}')
  expect(start).toHaveBeenCalledWith('w', 'demo', 'Continue', true)
})

test('a terminal snapshot replaces live output even at the same cursor and ignores late frames', async () => {
  vi.mocked(api.output).mockResolvedValueOnce({ ...page, content: 'Prefix', next_cursor: '1' })
    .mockResolvedValue({ ...page, content: 'Redacted', next_cursor: '2', truncated: true })
  const { rerender } = render(<ExecutionPane {...props}/>)
  await screen.findByText('Prefix')
  rerender(<ExecutionPane {...props} liveDelta={{ id: 1, run: 'r', seq: 2, text: ' private' }}/>)
  expect(screen.getByText('Prefix private')).toBeTruthy()
  const done = { ...detail, runs: [{ ...run, state: 'failed', resource_state: 'draining' as const }] }
  rerender(<ExecutionPane {...props} detail={done}/>)
  expect(screen.queryByText(/private/)).toBeNull()
  await screen.findByText('Redacted')
  expect(api.output).toHaveBeenLastCalledWith('r', '', expect.any(AbortSignal))
  expect(screen.getByText(/Earlier output was truncated/)).toBeTruthy()
  rerender(<ExecutionPane {...props} detail={done} liveDelta={{ id: 2, run: 'r', seq: 3, text: ' late' }}/>)
  expect(screen.getByText('Redacted')).toBeTruthy()
  expect(api.output).toHaveBeenCalledTimes(2)
})

test('recovers sparse sequences once, orders overlapping live frames and honors a cursor reset', async () => {
  let resolve!: (value: typeof page & { next_cursor: string }) => void
  vi.mocked(api.output)
    .mockResolvedValueOnce({ ...page, content: 'first', next_cursor: '1' })
    .mockReturnValueOnce(new Promise(done => { resolve = done }))
    .mockResolvedValueOnce({ ...page, content: 'new tail', next_cursor: '20', reset: true, truncated: true })
  const { rerender } = render(<ExecutionPane {...props}/>)
  await screen.findByText('first')
  function delta(id: number, seq: number, text: string) {
    rerender(<ExecutionPane {...props} liveDelta={{ id, seq, text, run: 'r' }}/>)
  }
  delta(1, 7, ' seventh')
  delta(2, 9, ' ninth')
  delta(3, 8, ' eighth')
  delta(4, 9, ' duplicate')
  expect(api.output).toHaveBeenCalledTimes(2)
  resolve({ ...page, content: ' seventh', next_cursor: '7' })
  await screen.findByText('first seventh eighth ninth')
  delta(5, 2, ' stale')
  delta(6, 20, ' twentieth')
  await screen.findByText('new tail')
  expect(api.output).toHaveBeenLastCalledWith('r', '9', expect.any(AbortSignal))
  expect(api.output).toHaveBeenCalledTimes(3)
  expect(screen.queryByText(/first/)).toBeNull()
  expect(screen.getByText(/Earlier output was truncated/)).toBeTruthy()
})

test('disconnect cancels catch-up and a terminal reconnect distinguishes unavailable from empty output', async () => {
  let resolve!: (value: typeof page & { next_cursor: string }) => void
  vi.mocked(api.output)
    .mockResolvedValueOnce({ ...page, content: 'first', next_cursor: '1' })
    .mockReturnValueOnce(new Promise(done => { resolve = done }))
    .mockResolvedValueOnce({ ...page, unavailable: true })
    .mockResolvedValueOnce({ ...page, run_id: 'other' })
  const { rerender } = render(<RunOutput {...outputProps}/>)
  await screen.findByText('first')
  rerender(<RunOutput {...outputProps} liveDelta={{ run: 'r', id: 1, seq: 3, text: ' third' }}/>)
  const signal = vi.mocked(api.output).mock.calls[1][2]
  const done = { ...run, state: 'interrupted', resource_state: 'quiescent' as const }
  rerender(<RunOutput {...outputProps} run={done} online={false}/>)
  expect(signal?.aborted).toBe(true)
  expect(screen.queryByText('first')).toBeNull()
  expect(api.output).toHaveBeenCalledTimes(2)
  rerender(<RunOutput {...outputProps} run={done}/>)
  await screen.findByText('Output unavailable for this run.')
  expect(api.output).toHaveBeenLastCalledWith('r', '', expect.any(AbortSignal))
  await act(async () => resolve({ ...page, content: 'late', next_cursor: '3' }))
  expect(screen.queryByText(/late/)).toBeNull()
  expect(screen.queryByText('No output recorded.')).toBeNull()
  rerender(<RunOutput {...outputProps} run={{ ...done, run_id: 'other' }}/>)
  await screen.findByText('No output recorded.')
  expect(api.output).toHaveBeenLastCalledWith('other', '', expect.any(AbortSignal))
  expect(screen.queryByText(/unavailable/)).toBeNull()
})

test('a live reconnect requests just the missing output, while re-entry requests a fresh window', async () => {
  vi.mocked(api.output).mockRestore()
  const network = vi.fn()
    .mockResolvedValueOnce(Response.json({ ...page, content: 'one', next_cursor: '1' }))
    .mockResolvedValueOnce(Response.json({ ...page, content: ' three', next_cursor: '3' }))
    .mockResolvedValueOnce(Response.json({ ...page, content: 'saved', next_cursor: '3' }))
  vi.stubGlobal('fetch', network)
  const { rerender, unmount } = render(<RunOutput {...outputProps}/>)
  await screen.findByText('one')
  rerender(<RunOutput {...outputProps} liveDelta={{ run: 'r', id: 1, seq: 2, text: ' two' }}/>)
  rerender(<RunOutput {...outputProps} online={false} liveDelta={{ run: 'r', id: 2, seq: 3, text: ' stale' }}/>)
  expect(screen.getByText('one two')).toBeTruthy()
  expect(network).toHaveBeenCalledOnce()
  rerender(<RunOutput {...outputProps}/>)
  await screen.findByText('one two three')
  unmount()
  render(<RunOutput {...outputProps}/>)
  await screen.findByText('saved')
  expect(network.mock.calls.map(([url]) => url)).toEqual([
    '/v2/runs/r/output', '/v2/runs/r/output?cursor=2', '/v2/runs/r/output',
  ])
})

test('keeps the latest 256 KiB of live UTF-8 without splitting a character', async () => {
  vi.mocked(api.output).mockResolvedValueOnce({ ...page, content: 'old', next_cursor: '1' })
  const { rerender } = render(<ExecutionPane {...props}/>)
  await screen.findByText('old')
  const tail = '界'.repeat(87380) + '末'
  rerender(<ExecutionPane {...props} liveDelta={{ run: 'r', id: 1, seq: 2, text: '🙂' + tail }}/>)
  const output = screen.getByLabelText('Run output')
  expect(output.textContent?.endsWith(tail)).toBe(true)
  expect(output.textContent).not.toMatch(/old|🙂|�/)
  expect(screen.getByText(/Earlier output was truncated/)).toBeTruthy()
  expect(api.output).toHaveBeenCalledOnce()
})

test('an oversized frame during catch-up causes one more cursor read, without guessing the missing text', async () => {
  let resolve!: (value: typeof page & { next_cursor: string }) => void
  vi.mocked(api.output)
    .mockResolvedValueOnce({ ...page, content: 'one', next_cursor: '1' })
    .mockReturnValueOnce(new Promise(done => { resolve = done }))
    .mockResolvedValueOnce({ ...page, content: 'last', next_cursor: '8', reset: true, truncated: true })
  const { rerender } = render(<RunOutput {...outputProps}/>)
  await screen.findByText('one')
  rerender(<RunOutput {...outputProps} liveDelta={{ run: 'r', id: 1, seq: 5, text: ' five' }}/>)
  rerender(<RunOutput {...outputProps} liveDelta={{ run: 'r', id: 2, seq: 8, text: 'x'.repeat(300000) }}/>)
  resolve({ ...page, content: ' five', next_cursor: '5' })
  await screen.findByText('last')
  expect(api.output).toHaveBeenLastCalledWith('r', '5', expect.any(AbortSignal))
  expect(api.output).toHaveBeenCalledTimes(3)
})

test('an unsequenced frame refreshes the snapshot once instead of duplicating text', async () => {
  vi.mocked(api.output)
    .mockResolvedValueOnce({ ...page, content: 'one', next_cursor: '1' })
    .mockResolvedValueOnce({ ...page, content: 'one one', next_cursor: '2' })
  const { rerender } = render(<RunOutput {...outputProps}/>)
  await screen.findByText('one')
  const event = { run: 'r', id: 1, text: ' one' }
  rerender(<RunOutput {...outputProps} liveDelta={event}/>)
  await screen.findByText('one one')
  rerender(<RunOutput {...outputProps} liveDelta={{ ...event }}/>)
  expect(api.output).toHaveBeenLastCalledWith('r', '', expect.any(AbortSignal))
  expect(api.output).toHaveBeenCalledTimes(2)
})

test('a mismatched terminal response can be retried without showing another run or claiming an empty result', async () => {
  vi.mocked(api.output)
    .mockResolvedValueOnce({ ...page, run_id: 'other', content: 'foreign' })
    .mockResolvedValueOnce({ ...page, content: 'saved' })
  render(<RunOutput {...outputProps} run={{ ...run, state: 'completed', resource_state: 'quiescent' }}/>)
  const retry = await screen.findByRole('button', { name: 'Retry output' })
  expect(props.onError).toHaveBeenCalledOnce()
  expect(screen.queryByText(/foreign|No output recorded/)).toBeNull()
  fireEvent.click(retry)
  await screen.findByText('saved')
  expect(api.output).toHaveBeenLastCalledWith('r', '', expect.any(AbortSignal))
  expect(api.output).toHaveBeenCalledTimes(2)
})

test('only loads recent agent runs, expands older turns on demand and excludes checks', async () => {
  const user = userEvent.setup()
  const runs = Array.from({ length: 6 }, (_, n) => ({
    ...run, run_id: String(n), attempt: n + 1, instruction: 'Request ' + n,
    resource_state: 'quiescent' as const, state: 'completed',
  }))
  vi.mocked(api.output).mockImplementation(async id => ({ ...page, run_id: id, content: 'Response ' + id }))
  render(<ExecutionPane {...props} detail={{ ...detail, interactions: [],
    runs: [...runs, { ...run, run_id: 'check', kind: 'check' }] }}/>)
  await screen.findByText('Response 5')
  expect(screen.queryByText('Request 2')).toBeNull()
  expect(api.output).toHaveBeenCalledTimes(3)
  await user.click(screen.getByRole('button', { name: /Show earlier turns/ }))
  await screen.findByText('Response 0')
  expect(screen.getAllByRole('article')).toHaveLength(6)
  expect(api.output).toHaveBeenCalledTimes(6)
  expect(screen.queryByText('Response check')).toBeNull()
})

test.each([['/tree', '/'], ['C:\\work\\tree', '\\']])('approvals show relative targets and keep the worktree visible (%s)', async (root, sep) => {
  const paths = [root + sep + 'sum.go', root + '-other' + sep + 'math.go']
  const request = { ...permission, tier: 'T2' as const, payload_json: JSON.stringify({ paths }) }
  render(<ExecutionPane {...props} detail={{ ...detail, work: { ...detail.work, worktree_path: root }, interactions: [request] }}/>)
  const card = screen.getByRole('region', { name: 'Approval required' })
  expect(card.textContent).toContain('sum.go\n' + paths[1])
  expect(card.textContent).not.toContain(paths[0])
  expect(screen.getByText(root)).toBeTruthy()
  expect(screen.queryByText('Allow for this run')).toBeNull()
})
