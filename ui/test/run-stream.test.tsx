import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { RunOutput } from '@/features/run/RunOutput'
import { api, type Interaction, type Run, type ThreadDetail } from '@/lib/api'
import type { ExecutionPaneProps } from '@/types/workbench'

const run: Run = {
  run_id: 'r', thread_id: 't', attempt: 1, kind: 'agent', harness_id: 'demo', instruction: 'Fix the sum',
  state: 'running', resource_state: 'active',
}
const permission: Interaction = {
  interaction_id: 'i', run_id: 'r', kind: 'permission', state: 'pending', tier: 'T1',
  scope_key: 'edit', action_summary: 'Edit file', payload_json: '{"paths":["sum.go"],"private":"hidden"}',
}
const detail: ThreadDetail = {
  thread: {
    thread_id: 't', project_id: 'p1', title: 'Sum', goal: 'Fix', env_mode: 'worktree',
    runtime_mode: 'auto_edit', workspace_path: '/tree', branch_name: 'agenthub/thread-t',
    base_commit: 'abc', target_branch: 'main', state: 'active', created_at: 1, updated_at: 1,
  },
  runs: [run], interactions: [permission], revisions: null, checks: null, decisions: null,
  deliveries: null, blockers: null, allowed_actions: ['cancel_run', 'decide_interaction'],
}
const props: ExecutionPaneProps = {
  detail, online: true, desktop: false, liveDelta: null, defaultHarnessId: 'demo',
  onChanged: vi.fn(), onError: vi.fn(),
  harnesses: [{ id: 'demo', display_name: 'Local demo', capabilities: { interactive_permissions: true, session_resume: false } }],
}
const page = { run_id: 'r', content: '', truncated: false }
const outputProps = { run, online: true, liveDelta: null, onError: props.onError }

beforeEach(() => {
  vi.spyOn(api, 'output').mockResolvedValue(page)
  vi.spyOn(api, 'decideInteraction').mockResolvedValue({ ok: true })
})
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.clearAllMocks(); vi.unstubAllGlobals() })

test('merges buffered deltas with replay and drops repeated sequences and unrelated runs', async () => {
  let resolve!: (value: typeof page & { next_cursor: string }) => void
  vi.mocked(api.output).mockReturnValueOnce(new Promise(done => { resolve = done }))
  const { rerender } = render(<ExecutionPane {...props}/>)
  function delta(id: number, seq: number, text: string, runId = 'r') {
    rerender(<ExecutionPane {...props} liveDelta={{ id, seq, text, run: runId }}/>)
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

test('groups legacy thinking and tool traces into collapsible WorkGroup and keeps fenced traces inert', async () => {
  const user = userEvent.setup()
  vi.mocked(api.output).mockResolvedValue({
    ...page,
    content: '[thinking] Inspect inputs\n[tool_call] Read sum.go\n[tool_result] found sum\n```go\n[tool_call] example\n```\n![offsite](https://example.com/x)',
  })
  render(<ExecutionPane {...props}/>)
  // Legacy traces before final message auto-collapse into a single WorkGroup summary button.
  const summary = await screen.findByRole('button', { name: /2 steps/i })
  expect(summary.getAttribute('aria-expanded')).toBe('false')
  await user.click(summary)
  expect(screen.getByLabelText('Agent activity log')).toBeTruthy()
  expect(screen.getByText('Inspect inputs')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /Read sum\.go/i }))
  expect(screen.getByText('found sum')).toBeTruthy()
  expect(screen.queryByRole('img')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Copy code' }))
  expect(await navigator.clipboard.readText()).toBe('[tool_call] example')
})

test.each([
  ['Allow once', 'approved_once'],
  ['Allow for run', 'approved_for_run'],
  ['Deny', 'rejected'],
])('T1 %s binds the pending request and prevents duplicate submission', async (name, decision) => {
  render(<ExecutionPane {...props}/>)
  expect(screen.getByText('sum.go')).toBeTruthy()
  expect(screen.queryByText(/hidden/)).toBeNull()
  const button = screen.getByRole('button', { name })
  fireEvent.click(button)
  fireEvent.click(button)
  await screen.findByText('Response sent')
  expect(api.decideInteraction).toHaveBeenCalledExactlyOnceWith(permission, decision, undefined)
})

test('T2 blocks run grants and implicit Enter, and submits explicit Alt+A shortcut', async () => {
  const item = { ...permission, tier: 'T2' as const }
  render(<ExecutionPane {...props} detail={{ ...detail, interactions: [item] }}/>)
  expect(screen.queryByText('Allow for run')).toBeNull()
  const allow = screen.getByText('Allow once')
  fireEvent.keyDown(allow, { key: 'r', altKey: true })
  expect(fireEvent.keyDown(allow, { key: 'Enter' })).toBe(false)
  expect(api.decideInteraction).not.toHaveBeenCalled()
  fireEvent.keyDown(allow, { key: 'a', altKey: true })
  await screen.findByText('Response sent')
  expect(api.decideInteraction).toHaveBeenCalledExactlyOnceWith(item, 'approved_once', undefined)
})

test('offline actions are inert and stop targets the active agent, ignoring checks', async () => {
  const cancel = vi.spyOn(api, 'cancelRun').mockResolvedValue({ ok: true })
  const { rerender } = render(<ExecutionPane {...props} online={false}/>)
  fireEvent.click(screen.getByText('Stop'))
  fireEvent.click(screen.getByText('Allow once'))
  expect(api.decideInteraction).not.toHaveBeenCalled()
  expect(cancel).not.toHaveBeenCalled()
  rerender(<ExecutionPane {...props} detail={{ ...detail, runs: [run, { ...run, run_id: 'check', kind: 'check' }] }}/>)
  fireEvent.click(screen.getByText('Stop'))
  await waitFor(() => expect(props.onChanged).toHaveBeenCalledOnce())
  expect(cancel).toHaveBeenCalledExactlyOnceWith('r')
})

test('preserves a failed draft, respects IME and Shift+Enter, then clears on successful send', async () => {
  const start = vi.spyOn(api, 'startRun').mockRejectedValueOnce(new Error('retry')).mockResolvedValue(run)
  const user = userEvent.setup()
  render(<ExecutionPane {...props} detail={{ ...detail, interactions: [], runs: [], allowed_actions: ['start_run'] }}/>)
  const input = screen.getByLabelText('Message') as HTMLTextAreaElement
  await user.type(input, 'One{Shift>}{Enter}{/Shift}Two')
  fireEvent.keyDown(input, { key: 'Enter', isComposing: true })
  expect(start).not.toHaveBeenCalled()
  await user.keyboard('{Enter}')
  await waitFor(() => expect(props.onError).toHaveBeenCalledOnce())
  expect(input.value).toBe('One\nTwo')
  await user.click(screen.getByLabelText('Start thread'))
  await waitFor(() => expect(input.value).toBe(''))
  expect(start).toHaveBeenLastCalledWith('t', 'demo', 'One\nTwo', false, 'auto_edit')
})

test('a terminal snapshot replaces live output even at the same cursor and ignores late frames', async () => {
  vi.mocked(api.output)
    .mockResolvedValueOnce({ ...page, content: 'Prefix', next_cursor: '1' })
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
  rerender(<RunOutput {...outputProps} run={done}/>)
  await screen.findByText('Output unavailable for this run.')
  await act(async () => resolve({ ...page, content: 'late', next_cursor: '3' }))
  expect(screen.queryByText(/late/)).toBeNull()
  rerender(<RunOutput {...outputProps} run={{ ...done, run_id: 'other' }}/>)
  await screen.findByText('No output recorded.')
})
