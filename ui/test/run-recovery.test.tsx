import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { RunOutput } from '@/features/run/RunOutput'
import { classifyRunFailure, displayRunFailure } from '@/features/run/runFailure'
import { setLocalePreference } from '@/i18n'
import { api, type Run, type ThreadDetail } from '@/lib/api'

const harnesses = [
  {
    id: 'claude-acp',
    display_name: 'Claude Code',
    protocol: 'acp' as const,
    capabilities: { interactive_permissions: true, session_resume: true },
  },
]

const failedRun: Run = {
  run_id: 'run-1',
  thread_id: 'th-err',
  attempt: 1,
  kind: 'agent',
  harness_id: 'claude-acp',
  instruction: 'Refactor store',
  state: 'failed',
  resource_state: 'quiescent',
  error_message: 'TOKENDANCE_API_KEY is not set',
}

function detailWith(runs: Run[]): ThreadDetail {
  return {
    thread: {
      thread_id: 'th-err',
      project_id: 'proj-1',
      title: 'Auth fail',
      state: 'active',
      env_mode: 'local',
      runtime_mode: 'auto_edit',
      workspace_path: '/tmp/repo',
      created_at: 1,
      updated_at: 1,
    },
    runs,
    revisions: [],
    checks: [],
    interactions: [],
    deliveries: [],
    decisions: [],
    blockers: [],
    allowed_actions: ['start_run'],
  }
}

function renderFailedTurn(patch: Partial<Run> & { error_message: string }) {
  const onManageAgents = vi.fn()
  const onChanged = vi.fn()
  render(
    <ExecutionPane
      detail={detailWith([{ ...failedRun, ...patch }])}
      harnesses={harnesses}
      defaultHarnessId="claude-acp"
      online={true}
      desktop={true}
      liveDelta={null}
      onChanged={onChanged}
      onError={() => {}}
      onManageAgents={onManageAgents}
    />,
  )
  return { onManageAgents, onChanged }
}

const CONFIGURE = 'Open Agents & Models'

beforeEach(() => {
  setLocalePreference('en')
  vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'run-1', content: '', truncated: false })
  vi.spyOn(api, 'startRun').mockResolvedValue(failedRun)
})

afterEach(() => {
  cleanup()
  setLocalePreference('auto')
  vi.restoreAllMocks()
})

test('classifyRunFailure separates setup problems, crashes and generic errors', () => {
  expect(classifyRunFailure('TOKENDANCE_API_KEY is not set')).toBe('auth_or_config')
  expect(classifyRunFailure('request failed: 401 unauthorized')).toBe('auth_or_config')
  expect(classifyRunFailure('missing model: TOKENDANCE_MODEL')).toBe('auth_or_config')
  expect(classifyRunFailure('spawn claude ENOENT: executable file not found')).toBe('missing_binary')
  expect(classifyRunFailure('codex is not installed')).toBe('missing_binary')
  expect(classifyRunFailure('acp: unexpected EOF')).toBe('crashed')
  expect(classifyRunFailure('agent process crashed')).toBe('crashed')
  expect(classifyRunFailure('upstream returned 503')).toBe('generic')
  expect(classifyRunFailure()).toBe('generic')
})

test('displayRunFailure drops only the internal code prefix and keeps the diagnostic', () => {
  expect(displayRunFailure('HARNESS_UNAVAILABLE: TOKENDANCE_API_KEY is not set')).toBe('TOKENDANCE_API_KEY is not set')
  expect(displayRunFailure('ENOENT: no such file or directory')).toBe('ENOENT: no such file or directory')
  expect(displayRunFailure('HARNESS_UNAVAILABLE: ')).toBe('HARNESS_UNAVAILABLE:')
})

test('a missing API key offers Retry and agent setup, and Retry re-runs the failed instruction once', async () => {
  const { onManageAgents, onChanged } = renderFailedTurn({ error_message: 'HARNESS_UNAVAILABLE: TOKENDANCE_API_KEY is not set' })

  expect(screen.getByText('TOKENDANCE_API_KEY is not set')).toBeTruthy()
  expect(screen.queryByText(/HARNESS_UNAVAILABLE/)).toBeNull()
  expect(screen.queryByRole('button', { name: 'Show full error' })).toBeNull()

  const retry = screen.getByRole('button', { name: 'Retry' })
  fireEvent.click(retry)
  fireEvent.click(retry)
  await waitFor(() => expect(api.startRun).toHaveBeenCalledTimes(1))
  expect(api.startRun).toHaveBeenCalledWith('th-err', 'claude-acp', 'Refactor store', false, 'auto_edit')
  expect(onChanged).toHaveBeenCalled()

  fireEvent.click(screen.getByRole('button', { name: CONFIGURE }))
  expect(onManageAgents).toHaveBeenCalledExactlyOnceWith()
})

test('a missing agent binary offers Retry and agent setup', () => {
  const { onManageAgents } = renderFailedTurn({ error_message: 'spawn claude ENOENT: executable file not found' })
  expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: CONFIGURE }))
  expect(onManageAgents).toHaveBeenCalledExactlyOnceWith()
})

test('a transient failure offers Retry without sending the user to agent setup', async () => {
  const { onManageAgents } = renderFailedTurn({ error_message: 'upstream returned 503' })
  expect(screen.queryByRole('button', { name: CONFIGURE })).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  await waitFor(() => expect(api.startRun).toHaveBeenCalledTimes(1))
  expect(onManageAgents).not.toHaveBeenCalled()
})

test('a crashed agent retries by resuming its session and keeps the composer draft', async () => {
  const { onChanged } = renderFailedTurn({ error_message: 'acp: unexpected EOF', harness_session_ref: 'session-7' })
  const input = screen.getByLabelText('Message') as HTMLTextAreaElement
  fireEvent.change(input, { target: { value: 'half-written follow-up' } })

  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  await waitFor(() => expect(api.startRun).toHaveBeenCalledTimes(1))
  expect(api.startRun).toHaveBeenCalledWith('th-err', 'claude-acp', 'Refactor store', true, 'auto_edit')
  expect(input.value).toBe('half-written follow-up')
  expect(onChanged).toHaveBeenCalled()
})

test('Retry stays hidden while another turn is still active', () => {
  const active: Run = {
    ...failedRun,
    run_id: 'run-2',
    attempt: 2,
    instruction: 'Next step',
    state: 'running',
    resource_state: 'active',
    error_message: undefined,
  }
  render(
    <ExecutionPane
      detail={detailWith([failedRun, active])}
      harnesses={harnesses}
      defaultHarnessId="claude-acp"
      online={true}
      desktop={true}
      liveDelta={null}
      onChanged={() => {}}
      onError={() => {}}
    />,
  )
  expect(screen.getByText('TOKENDANCE_API_KEY is not set')).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull()
})

test('a rate-limited turn offers Retry without sending the user to agent setup', () => {
  const { onManageAgents } = renderFailedTurn({
    error_message: 'RATE_LIMITED: upstream rate limit exceeded',
    error_code: 'RATE_LIMITED',
  })
  expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy()
  expect(screen.queryByRole('button', { name: CONFIGURE })).toBeNull()
  expect(onManageAgents).not.toHaveBeenCalled()
})

test('an unfinished turn is retried only by discarding it, and the retry resumes the session', async () => {
  const { onManageAgents } = renderFailedTurn({
    error_message: 'HARNESS_UNFINISHED_TURN: The previous turn was interrupted with unfinished tool calls (exec, edit). Discard them and retry to continue this session.',
    error_code: 'HARNESS_UNFINISHED_TURN',
    harness_session_ref: 'session-7',
  })

  expect(screen.getByText('The previous turn was interrupted with unfinished tool calls (exec, edit). Discard them and retry to continue this session.')).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull()
  expect(screen.queryByRole('button', { name: CONFIGURE })).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'Discard & retry' }))
  await waitFor(() => expect(api.startRun).toHaveBeenCalledTimes(1))
  expect(api.startRun).toHaveBeenCalledWith('th-err', 'claude-acp', 'Refactor store', true, 'auto_edit', {
    model: undefined,
    reasoning_effort: undefined,
    discard_unfinished_turn: true,
  })
  expect(onManageAgents).not.toHaveBeenCalled()
})

test('a long diagnostic is clamped until the reader asks for the full error', () => {
  const stderr = Array.from({ length: 12 }, (_, index) => `stderr line ${index + 1}`).join('\n')
  renderFailedTurn({ error_message: `HARNESS_UNAVAILABLE: ACP initialize failed (exit code 1, stderr: ${stderr})` })

  const paragraph = screen.getByText(/ACP initialize failed/)
  expect(paragraph.getAttribute('data-clamped')).toBe('')

  fireEvent.click(screen.getByRole('button', { name: 'Show full error' }))
  expect(paragraph.getAttribute('data-clamped')).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'Show less' }))
  expect(paragraph.getAttribute('data-clamped')).toBe('')
})

test('revealing earlier turns stays revealed when a new turn arrives', () => {
  const turn = (n: number): Run => ({
    ...failedRun,
    run_id: `run-${n}`,
    attempt: n,
    instruction: `step ${n}`,
    state: 'completed',
    error_message: undefined,
  })
  const pane = (runs: Run[]) => (
    <ExecutionPane
      detail={detailWith(runs)}
      harnesses={harnesses}
      defaultHarnessId="claude-acp"
      online={true}
      desktop={true}
      liveDelta={null}
      onChanged={() => {}}
      onError={() => {}}
    />
  )
  const { rerender } = render(pane([1, 2, 3, 4, 5, 6].map(turn)))

  expect(screen.getByText('step 6')).toBeTruthy()
  expect(screen.queryByText('step 1')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: /Show earlier turns/ }))
  expect(screen.getByText('step 1')).toBeTruthy()
  expect(screen.queryByRole('button', { name: /Show earlier turns/ })).toBeNull()

  rerender(pane([1, 2, 3, 4, 5, 6, 7].map(turn)))
  expect(screen.getByText('step 7')).toBeTruthy()
  expect(screen.getByText('step 1')).toBeTruthy()
  expect(screen.queryByRole('button', { name: /Show earlier turns/ })).toBeNull()
})

const TRUNCATED_HINT = 'Earlier output was dropped — only the latest part of this run is kept.'

test.each([
  [true, true],
  [false, false],
])('settled run output with truncated=%s shows the dropped-output hint=%s', async (truncated, visible) => {
  vi.mocked(api.output).mockResolvedValue({ run_id: 'run-1', content: 'tail of the log', truncated })
  render(
    <RunOutput run={failedRun} online={true} liveDelta={null} onError={() => {}}/>,
  )
  await screen.findByText('tail of the log')
  expect(!!screen.queryByText(TRUNCATED_HINT)).toBe(visible)
})
