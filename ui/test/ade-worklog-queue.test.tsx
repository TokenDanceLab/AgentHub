import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useRef } from 'react'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { PromptDrafts } from '@/components/ai-elements/PromptDrafts'
import { WorkGroup } from '@/components/ai-elements/WorkLog'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { useComposer } from '@/features/run/useComposer'
import { SettingsView } from '@/features/settings/SettingsView'
import { Engine } from '@/features/shell/controls'
import { api, type EngineSnapshot, type RunItem, type Thread, type ThreadDetail } from '@/lib/api'
import { detectModelVendor, formatEffortName, formatModelName } from '@/lib/modelFormat'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('modelFormat', () => {
  test('formats raw slugs into canonical CamelCase names and detects vendors', () => {
    expect(formatModelName('opus', 'opus')).toBe('Claude Opus')
    expect(formatModelName('auto/minimax-m4[1m]', 'auto/minimax-m4[1m]')).toBe('[Auto] MiniMax M4 (1M)')
    expect(formatModelName('gpt-5.3-codex')).toBe('GPT-5.3 Codex')
    expect(formatModelName('deepseek/deepseek-r1')).toBe('DeepSeek R1')
    expect(formatEffortName('xhigh')).toBe('Extra High')
    expect(detectModelVendor('auto/minimax-m4[1m]', '', 'claude-acp')).toBe('minimax')
    expect(detectModelVendor('gpt-5.3-codex', '', 'codex-acp')).toBe('openai')
    expect(detectModelVendor('opus', '', 'claude-acp')).toBe('anthropic')
  })
})

describe('WorkGroup', () => {
  const sampleItems: RunItem[] = [
    { item_id: 'r1', kind: 'reasoning', text: 'Checking package layout\nMore reasoning detail', started_at: 1000, finished_at: 2000 },
    { item_id: 't1', kind: 'tool', tool_kind: 'read', title: 'Read file', paths: ['src/main.go'], status: 'completed', started_at: 2000, finished_at: 3000 },
    { item_id: 't2', kind: 'tool', tool_kind: 'execute', title: 'PowerShell', command: 'go test ./...', status: 'failed', output_preview: 'FAIL engine/app', started_at: 3000, finished_at: 6000 },
  ]

  test('renders live bounded log when active and auto-collapses once settled', () => {
    const { rerender } = render(<WorkGroup items={sampleItems} active={true}/>)
    expect(screen.getByLabelText('Agent activity log')).toBeTruthy()
    expect(screen.getByText('src/main.go')).toBeTruthy()
    expect(screen.getByText('go test ./...')).toBeTruthy()

    // Settling auto-collapses into a compact summary row with failure count.
    rerender(<WorkGroup items={sampleItems} active={false}/>)
    expect(screen.queryByLabelText('Agent activity log')).toBeNull()
    const summaryBtn = screen.getByRole('button', { name: /3 steps · 1 read, 1 command · 5s/i })
    expect(summaryBtn.textContent).toContain('1 failed')

    // Expanding shows the failed tool and clicking reveals its output preview.
    fireEvent.click(summaryBtn)
    expect(screen.getByLabelText('Agent activity log')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /go test/i }))
    expect(screen.getByText('FAIL engine/app')).toBeTruthy()
  })

  test('renders notice items as readable rows without counting them as tool calls', () => {
    const items: RunItem[] = [
      { item_id: 'n1', kind: 'notice', text: 'Worktree setup completed' },
      { item_id: 't1', kind: 'tool', tool_kind: 'read', title: 'Read file', paths: ['src/main.go'], status: 'completed' },
    ]
    const { rerender } = render(<WorkGroup items={items} active={true}/>)
    expect(screen.getByText('Worktree setup completed')).toBeTruthy()
    expect(screen.queryByText(/Tool call/)).toBeNull()

    rerender(<WorkGroup items={items} active={false}/>)
    const summary = screen.getByRole('button', { name: /2 steps · 1 read/i })
    expect(summary.textContent).not.toContain('tool')

    rerender(<WorkGroup items={[items[0]]} active={false}/>)
    const noticeSummary = screen.getByRole('button', { name: /^1 step$/ })
    expect(noticeSummary.textContent).not.toContain('Tool call')
  })
})

describe('ExecutionPane active composer & engine queue', () => {
  function queuedDetail(): ThreadDetail {
    return {
      thread: {
        thread_id: 't1',
        project_id: 'p1',
        title: 'Refactor',
        env_mode: 'local',
        runtime_mode: 'auto_edit',
        model: 'opus',
        reasoning_effort: 'medium',
        workspace_path: '/repo',
        state: 'active',
        created_at: 1000,
        updated_at: 1000,
      },
      runs: [
        {
          run_id: 'r1',
          thread_id: 't1',
          attempt: 1,
          kind: 'agent',
          harness_id: 'claude-acp',
          model: 'opus',
          reasoning_effort: 'medium',
          instruction: 'Fix bug',
          state: 'running',
          resource_state: 'active',
          created_at: 1000,
        },
      ],
      queue: [
        {
          queue_id: 'q0',
          thread_id: 't1',
          position: 1,
          harness_id: 'claude-acp',
          model: 'opus',
          runtime_mode: 'auto_edit',
          resume_session: true,
          instruction: 'Existing queued step',
          created_at: 1001,
        },
      ],
      interactions: [],
      revisions: [],
      checks: [],
      decisions: [],
      deliveries: [],
      allowed_actions: ['cancel_run'],
      blockers: [],
    }
  }

  const harnesses = [
    { id: 'claude-acp', display_name: 'Claude Code (ACP)', capabilities: { interactive_permissions: true, session_resume: true } },
  ]

  test('keeps composer editable while running and enqueues follow-up to engine', async () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: 'working...', truncated: false })
    const enqueueSpy = vi.spyOn(api, 'enqueueTurn').mockResolvedValue({
      queue_id: 'q1',
      thread_id: 't1',
      position: 1,
      harness_id: 'claude-acp',
      runtime_mode: 'auto_edit',
      resume_session: true,
      instruction: 'Also update docs',
      created_at: Date.now(),
    })
    const deleteSpy = vi.spyOn(api, 'deleteQueuedTurn').mockResolvedValue({ ok: true })
    const onChanged = vi.fn()

    render(
      <PromptDrafts>
        <ExecutionPane
          detail={queuedDetail()}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={onChanged}
          onError={() => {}}
        />
      </PromptDrafts>,
    )

    // Existing queued turn is visible and removable.
    expect(screen.getByText('Existing queued step')).toBeTruthy()
    fireEvent.click(screen.getByLabelText('Remove queued message'))
    await waitFor(() => expect(deleteSpy).toHaveBeenCalledWith('t1', 'q0'))

    // Composer remains enabled while run is active, and submitting calls api.enqueueTurn.
    const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement
    expect(textarea.disabled).toBe(false)
    fireEvent.change(textarea, { target: { value: 'Also update docs' } })
    fireEvent.click(screen.getByRole('button', { name: 'Queue follow-up' }))
    await waitFor(() => expect(enqueueSpy).toHaveBeenCalledWith('t1', 'claude-acp', 'Also update docs', false, 'auto_edit', { model: 'opus', reasoning_effort: 'medium' }))
    expect(onChanged).toHaveBeenCalled()
  })

  test('edits a queued message without deleting it early and saves through updateQueuedTurn', async () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: '', truncated: false })
    const deleteSpy = vi.spyOn(api, 'deleteQueuedTurn').mockResolvedValue({ ok: true })
    const updateSpy = vi.spyOn(api, 'updateQueuedTurn').mockResolvedValue({
      queue_id: 'q0',
      thread_id: 't1',
      position: 1,
      harness_id: 'claude-acp',
      model: 'opus',
      runtime_mode: 'auto_edit',
      resume_session: true,
      instruction: 'Edited queued step',
      created_at: 1001,
    })
    const onChanged = vi.fn()

    render(
      <PromptDrafts>
        <ExecutionPane
          detail={queuedDetail()}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={onChanged}
          onError={() => {}}
        />
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByLabelText('Edit queued message'))
    expect(deleteSpy).not.toHaveBeenCalled()
    expect(screen.getByText('Editing')).toBeTruthy()
    const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement
    expect(textarea.value).toBe('Existing queued step')

    fireEvent.change(textarea, { target: { value: 'Edited queued step' } })
    fireEvent.click(screen.getByRole('button', { name: 'Queue follow-up' }))
    await waitFor(() =>
      expect(updateSpy).toHaveBeenCalledWith('t1', 'q0', expect.objectContaining({
        instruction: 'Edited queued step',
        harness_id: 'claude-acp',
      })),
    )
    expect(updateSpy.mock.calls[0][2]).not.toHaveProperty('runtime_mode')
    expect(deleteSpy).not.toHaveBeenCalled()
    expect(onChanged).toHaveBeenCalled()
    await waitFor(() => expect(screen.queryByText('Editing')).toBeNull())
  })

  test('does not escalate a supervised queued turn to the thread runtime_mode when editing only text', async () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: 'working...', truncated: false })
    const updateSpy = vi.spyOn(api, 'updateQueuedTurn').mockResolvedValue({
      queue_id: 'q0',
      thread_id: 't1',
      position: 1,
      harness_id: 'claude-acp',
      model: 'opus',
      runtime_mode: 'supervised',
      resume_session: true,
      instruction: 'Only text changed',
      created_at: 1001,
    })
    const detail: ThreadDetail = {
      thread: {
        thread_id: 't1',
        project_id: 'p1',
        title: 'Refactor',
        env_mode: 'local',
        runtime_mode: 'full_access',
        workspace_path: '/repo',
        state: 'active',
        created_at: 1000,
        updated_at: 1000,
      },
      runs: [{
        run_id: 'r1',
        thread_id: 't1',
        attempt: 1,
        kind: 'agent',
        harness_id: 'claude-acp',
        state: 'running',
        resource_state: 'active',
        instruction: 'active',
        created_at: 1000,
      }],
      queue: [{
        queue_id: 'q0',
        thread_id: 't1',
        position: 1,
        harness_id: 'claude-acp',
        runtime_mode: 'supervised',
        resume_session: true,
        instruction: 'Existing queued step',
        created_at: 1001,
      }],
      interactions: [],
      revisions: [],
      checks: [],
      decisions: [],
      deliveries: [],
      allowed_actions: ['start_run'],
      blockers: [],
    }

    render(
      <PromptDrafts>
        <ExecutionPane
          detail={detail}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={() => {}}
          onError={() => {}}
        />
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByLabelText('Edit queued message'))
    const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement
    expect(textarea.value).toBe('Existing queued step')
    fireEvent.change(textarea, { target: { value: 'Only text changed' } })
    fireEvent.click(screen.getByRole('button', { name: 'Queue follow-up' }))

    await waitFor(() => expect(updateSpy).toHaveBeenCalledTimes(1))
    const payload = updateSpy.mock.calls[0][2]
    expect(payload).toMatchObject({ instruction: 'Only text changed', harness_id: 'claude-acp' })
    expect(payload).not.toHaveProperty('runtime_mode')
    expect(payload).not.toMatchObject({ runtime_mode: 'full_access' })
  })

  test('keeps the queued turn on the server when the window closes mid-edit', () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: '', truncated: false })
    const deleteSpy = vi.spyOn(api, 'deleteQueuedTurn').mockResolvedValue({ ok: true })
    const view = render(
      <PromptDrafts>
        <ExecutionPane
          detail={queuedDetail()}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={() => {}}
          onError={() => {}}
        />
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByLabelText('Edit queued message'))
    expect((screen.getByLabelText('Message') as HTMLTextAreaElement).value).toBe('Existing queued step')
    view.unmount()
    expect(deleteSpy).not.toHaveBeenCalled()
  })

  test('sendQueuedNow dispatches atomically without startRun or deleteQueuedTurn', async () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: '', truncated: false })
    const dispatchSpy = vi.spyOn(api, 'dispatchQueuedTurn').mockResolvedValue({
      run_id: 'r2',
      thread_id: 't1',
      attempt: 1,
      kind: 'agent',
      harness_id: 'claude-acp',
      model: 'opus',
      instruction: 'Existing queued step',
      state: 'running',
      resource_state: 'active',
      created_at: 1002,
    })
    const startSpy = vi.spyOn(api, 'startRun')
    const deleteSpy = vi.spyOn(api, 'deleteQueuedTurn')
    const onChanged = vi.fn()
    const onError = vi.fn()
    const detail = queuedDetail()
    detail.runs = [{
      ...detail.runs![0],
      state: 'completed',
      resource_state: 'quiescent',
    }]
    detail.allowed_actions = ['start_run', 'cancel_run']

    render(
      <PromptDrafts>
        <ExecutionPane
          detail={detail}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={onChanged}
          onError={onError}
        />
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByLabelText('Edit queued message'))
    expect(screen.getByText('Editing')).toBeTruthy()
    fireEvent.click(screen.getByLabelText('Send queued message now'))

    await waitFor(() => expect(dispatchSpy).toHaveBeenCalledTimes(1))
    expect(dispatchSpy).toHaveBeenCalledWith('t1', 'q0')
    expect(startSpy).not.toHaveBeenCalled()
    expect(deleteSpy).not.toHaveBeenCalled()
    expect(onError).not.toHaveBeenCalled()
    expect(onChanged).toHaveBeenCalled()
    await waitFor(() => expect(screen.queryByText('Editing')).toBeNull())
  })

  test('sendQueuedNow failure reports the error and keeps editing state', async () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: '', truncated: false })
    const dispatchSpy = vi.spyOn(api, 'dispatchQueuedTurn').mockRejectedValue(new Error('busy'))
    const deleteSpy = vi.spyOn(api, 'deleteQueuedTurn')
    const onChanged = vi.fn()
    const onError = vi.fn()
    const detail = queuedDetail()
    detail.runs = [{
      ...detail.runs![0],
      state: 'completed',
      resource_state: 'quiescent',
    }]
    detail.allowed_actions = ['start_run', 'cancel_run']

    render(
      <PromptDrafts>
        <ExecutionPane
          detail={detail}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={onChanged}
          onError={onError}
        />
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByLabelText('Edit queued message'))
    fireEvent.click(screen.getByLabelText('Send queued message now'))

    await waitFor(() => expect(dispatchSpy).toHaveBeenCalledTimes(1))
    expect(deleteSpy).not.toHaveBeenCalled()
    expect(onChanged).not.toHaveBeenCalled()
    expect(onError).toHaveBeenCalled()
    expect(screen.getByText('Editing')).toBeTruthy()
  })

  test('collapses multiple queued follow-ups to the first item and expands all on demand', async () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: '', truncated: false })
    const deleteSpy = vi.spyOn(api, 'deleteQueuedTurn').mockResolvedValue({ ok: true })
    const detail = queuedDetail()
    const base = detail.queue![0]
    detail.queue = [
      { ...base, queue_id: 'q0', position: 1, instruction: 'First queued step' },
      { ...base, queue_id: 'q1', position: 2, instruction: 'Second queued step' },
      { ...base, queue_id: 'q2', position: 3, instruction: 'Third queued step' },
    ]

    render(
      <PromptDrafts>
        <ExecutionPane
          detail={detail}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={() => {}}
          onError={() => {}}
        />
      </PromptDrafts>,
    )

    expect(screen.getByText('Queued next (3)')).toBeTruthy()
    expect(screen.getByText('First queued step')).toBeTruthy()
    expect(screen.queryByText('Second queued step')).toBeNull()
    expect(screen.queryByText('Third queued step')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Collapse queue' })).toBeNull()

    const toggle = screen.getByRole('button', { name: '+2 more' })
    expect(toggle.getAttribute('aria-expanded')).toBe('false')
    fireEvent.click(toggle)
    expect(toggle.getAttribute('aria-expanded')).toBe('true')
    expect(toggle.textContent).toContain('Collapse queue')
    expect(screen.getByText('Second queued step')).toBeTruthy()
    expect(screen.getByText('Third queued step')).toBeTruthy()

    const removeButtons = screen.getAllByLabelText('Remove queued message')
    expect(removeButtons).toHaveLength(3)
    fireEvent.click(removeButtons[2])
    await waitFor(() => expect(deleteSpy).toHaveBeenCalledWith('t1', 'q2'))

    fireEvent.click(toggle)
    expect(toggle.getAttribute('aria-expanded')).toBe('false')
    expect(screen.queryByText('Third queued step')).toBeNull()
  })

  test('keeps the queued item being edited visible while the queue is collapsed', async () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: '', truncated: false })
    const detail = queuedDetail()
    const base = detail.queue![0]
    detail.queue = [
      { ...base, queue_id: 'q0', position: 1, instruction: 'First queued step' },
      { ...base, queue_id: 'q1', position: 2, instruction: 'Second queued step' },
    ]

    render(
      <PromptDrafts>
        <ExecutionPane
          detail={detail}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={() => {}}
          onError={() => {}}
        />
      </PromptDrafts>,
    )

    const toggle = screen.getByRole('button', { name: '+1 more' })
    fireEvent.click(toggle)
    fireEvent.click(screen.getAllByLabelText('Edit queued message')[1])
    fireEvent.click(toggle)

    const queuedTexts = () => Array.from(document.querySelectorAll('.queue-row-text')).map(el => el.textContent)
    expect(queuedTexts()).toEqual(['Second queued step'])
    expect(screen.getByText('Editing')).toBeTruthy()
  })

  test('shows a single queued follow-up without an expand toggle', () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: '', truncated: false })
    render(
      <PromptDrafts>
        <ExecutionPane
          detail={queuedDetail()}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={() => {}}
          onError={() => {}}
        />
      </PromptDrafts>,
    )

    expect(screen.getByText('Existing queued step')).toBeTruthy()
    expect(screen.queryByRole('button', { name: /more|Collapse queue/ })).toBeNull()
  })

  test('keeps completed turn headers quiet and surfaces only model changes plus tooltip details', async () => {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r1', content: '', truncated: false })
    const detail = queuedDetail()
    detail.queue = []
    detail.allowed_actions = ['start_run', 'cancel_run']
    detail.runs = [
      {
        run_id: 'r1',
        thread_id: 't1',
        attempt: 1,
        kind: 'agent',
        harness_id: 'claude-acp',
        model: 'opus',
        reasoning_effort: 'medium',
        instruction: 'First',
        state: 'completed',
        resource_state: 'quiescent',
        created_at: 1000,
        finished_at: 5000,
      },
      {
        run_id: 'r2',
        thread_id: 't1',
        attempt: 2,
        kind: 'agent',
        harness_id: 'claude-acp',
        model: 'sonnet',
        reasoning_effort: 'high',
        instruction: 'Second',
        state: 'completed',
        resource_state: 'quiescent',
        created_at: 6000,
        finished_at: 63000,
      },
      {
        run_id: 'r3',
        thread_id: 't1',
        attempt: 3,
        kind: 'agent',
        harness_id: 'claude-acp',
        model: 'sonnet',
        reasoning_effort: 'high',
        instruction: 'Third',
        state: 'failed',
        resource_state: 'quiescent',
        error_message: 'worker crashed',
        created_at: 70000,
        finished_at: 71000,
      },
    ]

    render(
      <PromptDrafts>
        <ExecutionPane
          detail={detail}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={() => {}}
          onError={() => {}}
        />
      </PromptDrafts>,
    )

    await waitFor(() => expect(document.querySelectorAll('.turn-heading')).toHaveLength(3))
    const headings = Array.from(document.querySelectorAll('.turn-heading'))

    expect(headings[0].querySelector('.text-success')).toBeNull()
    expect(headings[0].textContent).not.toContain('Claude Opus')
    expect(headings[0].textContent).not.toContain('Medium')
    expect(headings[0].getAttribute('title')).toBe('Claude Opus · Medium · 4s')

    expect(headings[1].textContent).toContain('Claude Sonnet')
    expect(headings[1].textContent).not.toContain('High')
    expect(headings[1].getAttribute('title')).toBe('Claude Sonnet · High · 57s')

    expect(headings[2].textContent).toContain('Failed')
    expect(headings[2].querySelector('.text-destructive')).toBeTruthy()
    expect(screen.getByText('worker crashed')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Reuse prompt from turn 3' })).toBeTruthy()
  })
})

function RuntimeModeHarness({
  detail,
  onChanged,
  onError,
}: {
  detail: ThreadDetail
  onChanged: () => void
  onError: (error: unknown) => void
}) {
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const composer = useComposer({
    detail,
    harnesses: [{
      id: 'claude-acp',
      display_name: 'Claude Code',
      capabilities: { interactive_permissions: true, session_resume: true },
    }],
    online: true,
    inputRef,
    onChanged,
    onError,
  })
  return (
    <div>
      <span data-testid="runtime-mode">{composer.runtimeMode}</span>
      <button type="button" onClick={() => void composer.changeRuntimeMode('supervised')}>to-supervised</button>
      <button type="button" onClick={() => void composer.changeRuntimeMode('full_access')}>to-full</button>
      <button type="button" onClick={() => void composer.changeRuntimeMode('auto_edit')}>to-auto</button>
      <button type="button" onClick={() => detail.queue?.[0] && composer.editQueuedItem(detail.queue[0])}>edit-q0</button>
      <button type="button" onClick={() => void composer.enqueue('claude-acp', 'updated text', false, composer.runtimeMode)}>save-q0</button>
    </div>
  )
}

describe('useComposer runtime mode', () => {
  test('rolls back optimistic runtimeMode when updateThread fails', async () => {
    vi.spyOn(api, 'listSkills').mockResolvedValue({ skills: [] })
    let rejectUpdate: (reason?: unknown) => void = () => {}
    const updateSpy = vi.spyOn(api, 'updateThread').mockImplementation(
      () => new Promise<Thread>((_, reject) => {
        rejectUpdate = reject
      }),
    )
    const onError = vi.fn()
    const onChanged = vi.fn()
    const detail: ThreadDetail = {
      thread: {
        thread_id: 't1',
        project_id: 'p1',
        title: 'Refactor',
        env_mode: 'local',
        runtime_mode: 'auto_edit',
        workspace_path: '/repo',
        state: 'active',
        created_at: 1000,
        updated_at: 1000,
      },
      runs: [],
      queue: [],
      interactions: [],
      revisions: [],
      checks: [],
      decisions: [],
      deliveries: [],
      allowed_actions: ['start_run'],
      blockers: [],
    }

    render(
      <PromptDrafts>
        <RuntimeModeHarness detail={detail} onChanged={onChanged} onError={onError}/>
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'to-full' }))
    expect(screen.getByTestId('runtime-mode').textContent).toBe('full_access')
    expect(updateSpy).toHaveBeenCalledWith('t1', { runtime_mode: 'full_access' })

    await act(async () => {
      rejectUpdate(new Error('write failed'))
    })
    expect(screen.getByTestId('runtime-mode').textContent).toBe('auto_edit')
    expect(onError).toHaveBeenCalled()
    expect(onChanged).not.toHaveBeenCalled()
  })

  test('rolls back consecutive failed runtimeMode updates to the last server-confirmed mode', async () => {
    vi.spyOn(api, 'listSkills').mockResolvedValue({ skills: [] })
    const rejecters: Array<(reason?: unknown) => void> = []
    const updateSpy = vi.spyOn(api, 'updateThread').mockImplementation(
      () => new Promise<Thread>((_, reject) => {
        rejecters.push(reject)
      }),
    )
    const onError = vi.fn()
    const onChanged = vi.fn()
    const detail: ThreadDetail = {
      thread: {
        thread_id: 't1',
        project_id: 'p1',
        title: 'Refactor',
        env_mode: 'local',
        runtime_mode: 'supervised',
        workspace_path: '/repo',
        state: 'active',
        created_at: 1000,
        updated_at: 1000,
      },
      runs: [],
      queue: [],
      interactions: [],
      revisions: [],
      checks: [],
      decisions: [],
      deliveries: [],
      allowed_actions: ['start_run'],
      blockers: [],
    }

    render(
      <PromptDrafts>
        <RuntimeModeHarness detail={detail} onChanged={onChanged} onError={onError}/>
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'to-full' }))
    await waitFor(() => expect(updateSpy).toHaveBeenCalledWith('t1', { runtime_mode: 'full_access' }))
    expect(screen.getByTestId('runtime-mode').textContent).toBe('full_access')

    fireEvent.click(screen.getByRole('button', { name: 'to-auto' }))
    await waitFor(() => expect(updateSpy).toHaveBeenCalledWith('t1', { runtime_mode: 'auto_edit' }))
    expect(screen.getByTestId('runtime-mode').textContent).toBe('auto_edit')

    await act(async () => {
      rejecters[0](new Error('write failed'))
    })
    expect(screen.getByTestId('runtime-mode').textContent).toBe('auto_edit')

    await act(async () => {
      rejecters[1](new Error('write failed'))
    })
    expect(screen.getByTestId('runtime-mode').textContent).toBe('supervised')
    expect(onError).toHaveBeenCalled()
    expect(onChanged).not.toHaveBeenCalled()
  })

  test('ignores out-of-order stale updateThread success when rolling back a later failure', async () => {
    vi.spyOn(api, 'listSkills').mockResolvedValue({ skills: [] })
    const resolvers: Array<(v: Thread) => void> = []
    const rejecters: Array<(r?: unknown) => void> = []
    const baseThread: Thread = {
      thread_id: 't1',
      project_id: 'p1',
      title: 'Refactor',
      env_mode: 'local',
      runtime_mode: 'supervised',
      workspace_path: '/repo',
      state: 'active',
      created_at: 1000,
      updated_at: 1000,
    }
    vi.spyOn(api, 'updateThread').mockImplementation(
      () => new Promise<Thread>((resolve, reject) => {
        resolvers.push(resolve)
        rejecters.push(reject)
      }),
    )
    const detail: ThreadDetail = {
      thread: baseThread,
      runs: [],
      queue: [],
      interactions: [],
      revisions: [],
      checks: [],
      decisions: [],
      deliveries: [],
      allowed_actions: ['start_run'],
      blockers: [],
    }
    render(
      <PromptDrafts>
        <RuntimeModeHarness detail={detail} onChanged={() => {}} onError={() => {}}/>
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'to-full' }))
    fireEvent.click(screen.getByRole('button', { name: 'to-auto' }))
    // Newer request (#2: auto_edit) resolves first, then stale request (#1: full_access) arrives late.
    await act(async () => {
      resolvers[1]({ ...baseThread, runtime_mode: 'auto_edit' })
    })
    await act(async () => {
      resolvers[0]({ ...baseThread, runtime_mode: 'full_access' })
    })
    // A subsequent failed update must roll back to auto_edit, NOT the stale full_access.
    fireEvent.click(screen.getByRole('button', { name: 'to-supervised' }))
    await act(async () => {
      rejecters[2](new Error('write failed'))
    })
    expect(screen.getByTestId('runtime-mode').textContent).toBe('auto_edit')
  })

  test('changing mode while editing a queued turn isolates it from the wider thread mode and never calls updateThread', async () => {
    vi.spyOn(api, 'listSkills').mockResolvedValue({ skills: [] })
    const threadSpy = vi.spyOn(api, 'updateThread').mockRejectedValue(new Error('should not be called'))
    const queueSpy = vi.spyOn(api, 'updateQueuedTurn').mockResolvedValue({
      queue_id: 'q0',
      thread_id: 't1',
      position: 1,
      harness_id: 'claude-acp',
      runtime_mode: 'auto_edit',
      resume_session: true,
      instruction: 'updated text',
      created_at: 1001,
    })
    const detail: ThreadDetail = {
      thread: {
        thread_id: 't1',
        project_id: 'p1',
        title: 'Refactor',
        env_mode: 'local',
        runtime_mode: 'full_access',
        workspace_path: '/repo',
        state: 'active',
        created_at: 1000,
        updated_at: 1000,
      },
      runs: [{
        run_id: 'r1',
        thread_id: 't1',
        attempt: 1,
        kind: 'agent',
        harness_id: 'claude-acp',
        state: 'running',
        resource_state: 'active',
        instruction: 'active',
        created_at: 1000,
      }],
      queue: [{
        queue_id: 'q0',
        thread_id: 't1',
        position: 1,
        harness_id: 'claude-acp',
        runtime_mode: 'supervised',
        resume_session: true,
        instruction: 'Existing queued step',
        created_at: 1001,
      }],
      interactions: [],
      revisions: [],
      checks: [],
      decisions: [],
      deliveries: [],
      allowed_actions: ['start_run'],
      blockers: [],
    }

    render(
      <PromptDrafts>
        <RuntimeModeHarness detail={detail} onChanged={() => {}} onError={() => {}}/>
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'edit-q0' }))
    expect(screen.getByTestId('runtime-mode').textContent).toBe('supervised')

    fireEvent.click(screen.getByRole('button', { name: 'to-auto' }))
    expect(threadSpy).not.toHaveBeenCalled()
    expect(screen.getByTestId('runtime-mode').textContent).toBe('auto_edit')

    fireEvent.click(screen.getByRole('button', { name: 'save-q0' }))
    await waitFor(() => expect(queueSpy).toHaveBeenCalledWith('t1', 'q0', expect.objectContaining({
      instruction: 'updated text',
      runtime_mode: 'auto_edit',
    })))
    await waitFor(() => expect(screen.getByTestId('runtime-mode').textContent).toBe('full_access'))
  })
})

describe('SettingsView custom agent builder', () => {
  test('submits custom_harnesses via updateEnvironmentSettings', async () => {
    const updateSpy = vi.spyOn(api, 'updateEnvironmentSettings').mockResolvedValue({
      environment_id: 'env1',
      epoch: 1,
      settings: { default_env_mode: 'local', worktree_root: '', branch_prefix: 'agenthub/', default_runtime_mode: 'auto_edit' },
      created_at: 1,
      updated_at: 2,
    })

    const snapshot: EngineSnapshot = {
      seq: 1,
      environment: {
        environment_id: 'env1',
        epoch: 1,
        settings: { default_env_mode: 'local', worktree_root: '', branch_prefix: 'agenthub/', default_runtime_mode: 'auto_edit' },
        created_at: 1,
        updated_at: 1,
      },
      projects: [],
      threads: [],
      harnesses: [{ id: 'claude-acp', display_name: 'Claude Code (ACP)', protocol: 'acp', capabilities: { interactive_permissions: true, session_resume: true } }],
      check_templates: [],
    }

    render(
      <Engine.Provider
        value={{
          snapshot,
          online: true,
          reconnecting: false,
          busy: false,
          notice: '',
          liveDelta: null,
          draftProjectID: '',
          select: () => {},
          startDraft: () => {},
          refresh: async () => {},
          report: () => {},
          submit: async fn => { await fn(); return true },
          dismiss: () => {},
          locked: false,
          stale: false,
          moved: false,
          sync: async () => true,
        }}
      >
        <SettingsView
          section="agents"
          onSectionChange={() => {}}
          host={{ mode: 'desktop', baseURL: 'http://127.0.0.1:9999', demoMode: false, canExitDemo: false }}
          themePreference="dark"
          onSetThemePreference={() => {}}
          harnessStatus={{}}
          probingHarnessId=""
          favorites={[]}
          onProbeHarness={() => {}}
          onToggleFavorite={() => {}}
          onOpenDirectory={() => {}}
          onOpenTerminal={() => {}}
          onClose={() => {}}
        />
      </Engine.Provider>,
    )

    fireEvent.click(screen.getByRole('button', { name: /Add custom agent/i }))
    fireEvent.change(screen.getByLabelText('Display name'), { target: { value: 'My Local Agent' } })
    fireEvent.change(screen.getByLabelText('Executable'), { target: { value: 'my-agent' } })
    fireEvent.change(screen.getByLabelText(/Arguments/i), { target: { value: 'acp --fast' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save agent' }))

    await waitFor(() => expect(updateSpy).toHaveBeenCalledTimes(1))
    const payload = updateSpy.mock.calls[0][0]
    expect(payload.custom_harnesses).toEqual([
      expect.objectContaining({
        id: 'my-local-agent',
        display_name: 'My Local Agent',
        protocol: 'acp',
        executable: 'my-agent',
        args: ['acp', '--fast'],
        custom: true,
      }),
    ])
  })
})
