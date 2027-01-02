import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import type { ComponentProps } from 'react'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { App } from '@/App'
import { PromptDrafts } from '@/components/ai-elements/PromptDrafts'
import { DelegatedTasksStrip } from '@/features/run/DelegatedTasksStrip'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import {
  api, type ContextRef, type DelegationSummary, type EngineSnapshot, type Project, type Run, type Thread,
  type ThreadDetail,
} from '@/lib/api'
import type { StreamHandlers } from '@/lib/events'
import { createEngineClient } from '@/runtime/client'

vi.mock('@/lib/events', () => ({
  subscribe(handlers: StreamHandlers) {
    handlers.connection(true)
    return () => {}
  },
}))

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  localStorage.clear()
  document.title = ''
})

const harnesses = [
  { id: 'claude-acp', display_name: 'Claude Code (ACP)', capabilities: { interactive_permissions: true, session_resume: true } },
  { id: 'codex-acp', display_name: 'Codex (ACP)', capabilities: { interactive_permissions: true, session_resume: true } },
]

const project: Project = {
  project_id: 'p1',
  name: 'repo',
  workspace_root: '/work/repo',
  state: 'active',
  vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main'] },
  created_at: 1,
  updated_at: 1,
}

function makeThread(partial: Partial<Thread> & { thread_id: string }): Thread {
  return {
    project_id: 'p1',
    title: partial.thread_id,
    env_mode: 'local',
    runtime_mode: 'auto_edit',
    workspace_path: '/work/repo',
    state: 'active',
    created_at: 1,
    updated_at: 1,
    ...partial,
  }
}

function makeRun(partial: Partial<Run> & { run_id: string }): Run {
  return {
    thread_id: 't-parent',
    attempt: 1,
    kind: 'agent',
    harness_id: 'claude-acp',
    instruction: 'work',
    state: 'completed',
    resource_state: 'quiescent',
    created_at: 1000,
    finished_at: 2000,
    ...partial,
  }
}

function makeDetail(thread: Thread, runs: Run[] = []): ThreadDetail {
  return {
    thread,
    runs,
    queue: [],
    interactions: [],
    revisions: [],
    checks: [],
    decisions: [],
    deliveries: [],
    allowed_actions: ['start_run', 'cancel_run', 'decide_interaction'],
    blockers: [],
  }
}

function paneProps(
  detail: ThreadDetail,
  overrides: Partial<ComponentProps<typeof ExecutionPane>> = {},
): ComponentProps<typeof ExecutionPane> {
  return {
    detail,
    harnesses,
    defaultHarnessId: 'claude-acp',
    online: true,
    desktop: true,
    liveDelta: null,
    onChanged: () => {},
    onError: () => {},
    ...overrides,
  }
}

function mockPaneApis() {
  vi.spyOn(api, 'listChildDelegations').mockResolvedValue({ children: [] })
  vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r', content: '', items: [], truncated: false })
}

function mockAppApis() {
  vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: 't-parent',
    summary: { files_changed: 0, added: 0, modified: 0, deleted: 0, additions: 0, deletions: 0 },
    files: [],
  })
  vi.spyOn(api, 'output').mockImplementation(async runId => ({
    run_id: runId,
    content: '',
    items: [],
    truncated: false,
  }))
}

describe('Delegation wire contract', () => {
  test('delegates, lists children, sends to a thread, and cancels a thread tree at the locked endpoints', async () => {
    const client = createEngineClient(() => ({ baseURL: 'http://127.0.0.1:4321', bearerToken: 'local-test' }))
    const fetchMock = vi.fn().mockImplementation(async () => Response.json({}))
    vi.stubGlobal('fetch', fetchMock)

    await client.delegateTask('t/1', { task: 'Audit auth', harness_id: 'codex-acp', isolation: 'worktree' })
    let [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/delegate')
    expect(init.method).toBe('POST')
    expect(init.headers).toMatchObject({ 'X-AgentHub-CSRF': '1', 'Content-Type': 'application/json' })
    expect(JSON.parse(init.body)).toEqual({ task: 'Audit auth', harness_id: 'codex-acp', isolation: 'worktree' })

    await client.listChildDelegations('t/1')
    ;[url, init] = fetchMock.mock.calls[1]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/children')
    expect(init.method).toBeUndefined()

    const refs: ContextRef[] = [{ kind: 'thread', thread_id: 't-done', title: 'Auth audit' }]
    await client.sendToThread('t/2', { instruction: 'continue', mode: 'queue', context_refs: refs })
    ;[url, init] = fetchMock.mock.calls[2]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F2/send')
    expect(init.method).toBe('POST')
    expect(JSON.parse(init.body)).toEqual({ instruction: 'continue', mode: 'queue', context_refs: refs })

    await client.cancelThreadTree('t/2')
    ;[url, init] = fetchMock.mock.calls[3]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F2/cancel-tree')
    expect(init.method).toBe('POST')
    expect(JSON.parse(init.body)).toEqual({})

    const rollupResult = {
      parent_thread_id: 't/1',
      included_count: 2,
      pending_count: 0,
      summary: 'All children settled',
      context_refs: refs,
    }
    fetchMock.mockResolvedValueOnce(Response.json(rollupResult))
    await expect(client.rollupChildDelegations('t/1', { auto_deliver: 'draft' })).resolves.toEqual(rollupResult)
    ;[url, init] = fetchMock.mock.calls[4]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/children/rollup')
    expect(init.method).toBe('POST')
    expect(init.headers).toMatchObject({ 'X-AgentHub-CSRF': '1', 'Content-Type': 'application/json' })
    expect(JSON.parse(init.body)).toEqual({ auto_deliver: 'draft' })

    await client.rollupChildDelegations('t/1')
    init = fetchMock.mock.calls[5][1]
    expect(JSON.parse(init.body)).toEqual({})

    await client.delegateTask('t/1', { task: 'Audit auth', harness_id: 'codex-acp', auto_wakeup: true })
    init = fetchMock.mock.calls[6][1]
    expect(JSON.parse(init.body)).toEqual({ task: 'Audit auth', harness_id: 'codex-acp', auto_wakeup: true })
  })
})

describe('Delegated child provenance', () => {
  test('labels a delegate child as Delegated from its parent and keeps Bring back', async () => {
    mockPaneApis()
    const parent = makeThread({ thread_id: 't-parent', title: 'Parent thread' })
    const child = makeThread({
      thread_id: 't-child',
      title: 'Audit auth',
      parent_thread_id: 't-parent',
      origin_kind: 'delegate',
    })
    const done = makeRun({ run_id: 'r-child', thread_id: 't-child' })
    render(
      <PromptDrafts>
        <ExecutionPane {...paneProps(makeDetail(child, [done]), {
          threads: [parent],
          onChooseThread: () => {},
        })}/>
      </PromptDrafts>,
    )

    expect(screen.getByRole('button', { name: 'Delegated from Parent thread' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: /Forked from/ })).toBeNull()
    expect(screen.getByRole('button', { name: 'Bring back' })).toBeTruthy()
    expect(screen.queryByRole('region', { name: 'Delegated tasks' })).toBeNull()
  })
})

describe('/delegate command and compact Delegate Task dialog', () => {
  test('/delegate opens the dialog, submits the task, and keeps the parent tab active', async () => {
    mockAppApis()
    const parent = makeThread({ thread_id: 't-parent', title: 'Parent thread', updated_at: 1 })
    const child = makeThread({
      thread_id: 't-child',
      title: 'Audit auth',
      parent_thread_id: 't-parent',
      origin_kind: 'delegate',
      updated_at: 20,
    })
    const childRun = makeRun({
      run_id: 'r-child',
      thread_id: 't-child',
      harness_id: 'codex-acp',
      state: 'running',
      resource_state: 'active',
    })
    let delegated = false
    const snapshotSpy = vi.spyOn(api, 'snapshot').mockResolvedValue({
      seq: 1,
      projects: [project],
      threads: [parent],
      harnesses,
      check_templates: [],
      selected: makeDetail(parent, []),
    } satisfies EngineSnapshot)
    const childrenSpy = vi.spyOn(api, 'listChildDelegations').mockImplementation(async () => ({
      children: delegated
        ? [{ thread: child, work_state: 'working', latest_run: childRun } satisfies DelegationSummary]
        : [],
    }))
    const delegateSpy = vi.spyOn(api, 'delegateTask').mockImplementation(async () => {
      delegated = true
      return { thread: child, run: childRun }
    })

    render(<App/>)
    await screen.findByRole('heading', { name: 'Parent thread' })

    const composer = screen.getByLabelText('Message') as HTMLTextAreaElement
    fireEvent.change(composer, { target: { value: '/delegate', selectionStart: 9 } })
    const menu = screen.getByRole('listbox', { name: 'Slash commands' })
    expect(within(menu).getByRole('option', { name: /\/delegate/ })).toBeTruthy()
    fireEvent.keyDown(composer, { key: 'Enter' })

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('heading', { name: 'Delegate task' })).toBeTruthy()
    const taskBox = within(dialog).getByLabelText('Task') as HTMLTextAreaElement
    await waitFor(() => expect(document.activeElement).toBe(taskBox))
    const agentSelect = within(dialog).getByLabelText('Agent') as HTMLSelectElement
    expect(agentSelect.value).toBe('claude-acp')
    fireEvent.change(agentSelect, { target: { value: 'codex-acp' } })

    const shared = within(dialog).getByRole('button', { name: 'Shared folder' })
    const worktree = within(dialog).getByRole('button', { name: 'Isolated worktree' })
    expect(shared.getAttribute('aria-pressed')).toBe('true')
    fireEvent.click(worktree)
    expect(worktree.getAttribute('aria-pressed')).toBe('true')
    expect(shared.getAttribute('aria-pressed')).toBe('false')

    fireEvent.change(taskBox, { target: { value: '  Audit the auth module  ' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Start' }))

    await waitFor(() => expect(delegateSpy).toHaveBeenCalledWith('t-parent', {
      task: 'Audit the auth module',
      harness_id: 'codex-acp',
      isolation: 'worktree',
    }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(screen.getByRole('heading', { name: 'Parent thread' })).toBeTruthy()
    expect(snapshotSpy.mock.calls.some(([id]) => id === 't-child')).toBe(false)
    expect(childrenSpy).toHaveBeenCalledWith('t-parent', expect.anything())
    const strip = await screen.findByRole('region', { name: 'Delegated tasks' })
    expect(within(strip).getByRole('button', { name: 'Audit auth' })).toBeTruthy()
  })

  test('the composer plus menu opens the dialog, defaults to the thread agent and shared folder, and Ctrl+Enter submits', async () => {
    mockAppApis()
    vi.spyOn(api, 'listChildDelegations').mockResolvedValue({ children: [] })
    const parentRun = makeRun({ run_id: 'r-parent', thread_id: 't-parent', harness_id: 'codex-acp' })
    const parent = makeThread({ thread_id: 't-parent', title: 'Parent thread', updated_at: 1 })
    const child = makeThread({
      thread_id: 't-child',
      title: 'Check flaky tests',
      parent_thread_id: 't-parent',
      origin_kind: 'delegate',
    })
    vi.spyOn(api, 'snapshot').mockResolvedValue({
      seq: 1,
      projects: [project],
      threads: [parent],
      harnesses,
      check_templates: [],
      selected: makeDetail(parent, [parentRun]),
    } satisfies EngineSnapshot)
    const delegateSpy = vi.spyOn(api, 'delegateTask').mockResolvedValue({
      thread: child,
      run: makeRun({ run_id: 'r-child', thread_id: 't-child', harness_id: 'codex-acp', state: 'running', resource_state: 'active' }),
    })

    render(<App/>)
    await screen.findByRole('heading', { name: 'Parent thread' })
    fireEvent.click(screen.getByRole('button', { name: 'Attach files or images' }))
    const item = await screen.findByRole('menuitem', { name: 'Delegate task' })
    fireEvent.click(item)

    const dialog = await screen.findByRole('dialog')
    expect((within(dialog).getByLabelText('Agent') as HTMLSelectElement).value).toBe('codex-acp')
    const taskBox = within(dialog).getByLabelText('Task') as HTMLTextAreaElement
    fireEvent.change(taskBox, { target: { value: 'Check flaky tests' } })
    fireEvent.keyDown(taskBox, { key: 'Enter', ctrlKey: true })

    await waitFor(() => expect(delegateSpy).toHaveBeenCalledWith('t-parent', {
      task: 'Check flaky tests',
      harness_id: 'codex-acp',
      isolation: 'shared',
    }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(screen.getByRole('heading', { name: 'Parent thread' })).toBeTruthy()
  })
})

describe('DelegatedTasksStrip in the parent conversation', () => {
  test('shows running and completed children, supports Cancel, Bring back, and jumping into the child', async () => {
    mockAppApis()
    const parent = makeThread({ thread_id: 't-parent', title: 'Parent thread', updated_at: 1 })
    const workChild = makeThread({
      thread_id: 't-work',
      title: 'Codex audit',
      parent_thread_id: 't-parent',
      origin_kind: 'delegate',
      updated_at: 10,
    })
    const doneChild = makeThread({
      thread_id: 't-done',
      title: 'Auth audit',
      parent_thread_id: 't-parent',
      origin_kind: 'delegate',
      updated_at: 12,
    })
    const workRun = makeRun({
      run_id: 'r-work',
      thread_id: 't-work',
      harness_id: 'codex-acp',
      state: 'running',
      resource_state: 'active',
    })
    const doneRun = makeRun({ run_id: 'r-done', thread_id: 't-done', harness_id: 'claude-acp' })
    const children: DelegationSummary[] = [
      { thread: workChild, work_state: 'working', latest_run: workRun },
      {
        thread: doneChild,
        work_state: 'result_available',
        latest_run: doneRun,
        summary: 'Found three auth gaps',
        touched_files: ['auth.go'],
      },
    ]
    const snapshotFor = (id: string): EngineSnapshot => ({
      seq: 1,
      projects: [project],
      threads: [parent, workChild, doneChild],
      harnesses,
      check_templates: [],
      selected: id === 't-work'
        ? makeDetail(workChild, [workRun])
        : id === 't-done'
          ? makeDetail(doneChild, [doneRun])
          : makeDetail(parent, []),
    })
    const snapshotSpy = vi.spyOn(api, 'snapshot').mockImplementation(async (id = '') => snapshotFor(id))
    const childrenSpy = vi.spyOn(api, 'listChildDelegations').mockImplementation(async id => ({
      children: id === 't-parent' ? children : [],
    }))
    const cancelSpy = vi.spyOn(api, 'cancelThreadTree').mockResolvedValue({ cancelled_runs: 1 })
    const mergeSpy = vi.spyOn(api, 'mergeBackThread').mockResolvedValue({
      target_thread_id: 't-parent',
      context_ref: {
        kind: 'thread',
        thread_id: 't-done',
        run_id: 'r-done',
        title: 'Auth audit',
        excerpt: 'Found three auth gaps',
      },
    })

    render(<App/>)
    await screen.findByRole('heading', { name: 'Parent thread' })
    const strip = await screen.findByRole('region', { name: 'Delegated tasks' })
    expect(within(strip).getByText('1/2')).toBeTruthy()
    expect(within(strip).queryByText('All ready')).toBeNull()
    expect(within(strip).queryByRole('button', { name: 'Bring all back' })).toBeNull()
    expect(within(strip).getByRole('img', { name: 'Working' })).toBeTruthy()
    expect(within(strip).getByRole('img', { name: 'Result ready' })).toBeTruthy()
    expect(within(strip).getByRole('button', { name: 'Codex audit' })).toBeTruthy()
    expect(within(strip).getByRole('button', { name: 'Auth audit' })).toBeTruthy()
    expect(within(strip).getByText('Found three auth gaps')).toBeTruthy()
    expect(within(strip).getByRole('button', { name: 'Cancel Codex audit' })).toBeTruthy()
    expect(within(strip).queryByRole('button', { name: 'Cancel Auth audit' })).toBeNull()
    expect(within(strip).getByRole('button', { name: 'View Codex audit' })).toBeTruthy()

    const callsBefore = childrenSpy.mock.calls.length
    fireEvent.click(within(strip).getByRole('button', { name: 'Cancel Codex audit' }))
    await waitFor(() => expect(cancelSpy).toHaveBeenCalledWith('t-work'))
    await waitFor(() => expect(childrenSpy.mock.calls.length).toBeGreaterThan(callsBefore))

    fireEvent.click(within(strip).getByRole('button', { name: 'Bring back' }))
    await waitFor(() => expect(mergeSpy).toHaveBeenCalledWith('t-done'))
    expect(screen.getByRole('heading', { name: 'Parent thread' })).toBeTruthy()
    const chips = await screen.findByLabelText('Referenced threads')
    expect(within(chips).getByText('Auth audit')).toBeTruthy()

    fireEvent.click(within(strip).getByRole('button', { name: 'Codex audit' }))
    await screen.findByRole('heading', { name: 'Codex audit' })
    expect(snapshotSpy).toHaveBeenCalledWith('t-work', expect.anything())
    expect(screen.getByRole('button', { name: 'Delegated from Parent thread' })).toBeTruthy()
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Delegated tasks' })).toBeNull())
  })
})

describe('Delegation convergence and one-click Bring all back', () => {
  test('shows All ready and Bring all back once children converge, attaching every ref without touching typed text', async () => {
    mockAppApis()
    const parent = makeThread({ thread_id: 't-parent', title: 'Parent thread', updated_at: 1 })
    const childA = makeThread({
      thread_id: 't-done-a', title: 'Auth audit', parent_thread_id: 't-parent', origin_kind: 'delegate', updated_at: 10,
    })
    const childB = makeThread({
      thread_id: 't-done-b', title: 'Perf audit', parent_thread_id: 't-parent', origin_kind: 'delegate', updated_at: 12,
    })
    const children: DelegationSummary[] = [
      {
        thread: childA,
        work_state: 'result_available',
        latest_run: makeRun({ run_id: 'r-a', thread_id: 't-done-a' }),
        summary: 'Auth done',
      },
      {
        thread: childB,
        work_state: 'result_available',
        latest_run: makeRun({ run_id: 'r-b', thread_id: 't-done-b' }),
        summary: 'Perf done',
      },
    ]
    vi.spyOn(api, 'snapshot').mockResolvedValue({
      seq: 1,
      projects: [project],
      threads: [parent, childA, childB],
      harnesses,
      check_templates: [],
      selected: makeDetail(parent, []),
    } satisfies EngineSnapshot)
    vi.spyOn(api, 'listChildDelegations').mockResolvedValue({ children })
    const refs: ContextRef[] = [
      { kind: 'thread', thread_id: 't-done-a', run_id: 'r-a', title: 'Auth audit', excerpt: 'Auth done' },
      { kind: 'thread', thread_id: 't-done-b', run_id: 'r-b', title: 'Perf audit', excerpt: 'Perf done' },
    ]
    const rollupSpy = vi.spyOn(api, 'rollupChildDelegations').mockResolvedValue({
      parent_thread_id: 't-parent',
      included_count: 2,
      pending_count: 0,
      summary: 'Combined child summary',
      context_refs: refs,
    })

    render(<App/>)
    await screen.findByRole('heading', { name: 'Parent thread' })
    const strip = await screen.findByRole('region', { name: 'Delegated tasks' })
    expect(within(strip).getByText('All ready')).toBeTruthy()
    const bringAll = within(strip).getByRole('button', { name: 'Bring all back' })

    const composer = screen.getByLabelText('Message') as HTMLTextAreaElement
    fireEvent.change(composer, { target: { value: 'my in-progress draft', selectionStart: 10 } })
    composer.focus()
    fireEvent.click(bringAll)

    await waitFor(() => expect(rollupSpy).toHaveBeenCalledWith('t-parent', { auto_deliver: 'draft' }))
    const chips = await screen.findByLabelText('Referenced threads')
    expect(within(chips).getByText('Auth audit')).toBeTruthy()
    expect(within(chips).getByText('Perf audit')).toBeTruthy()
    expect(composer.value).toBe('my in-progress draft')
    expect(document.activeElement).toBe(composer)
    expect(within(strip).getByRole('status').textContent).toBe('Added to composer')
  })

  test('counts waiting children as running in the progress fraction and keeps Bring all back hidden', async () => {
    const children: DelegationSummary[] = [
      {
        thread: makeThread({ thread_id: 't-wait', title: 'Waiting task', parent_thread_id: 't-parent', origin_kind: 'delegate' }),
        work_state: 'waiting_interaction',
        latest_run: makeRun({ run_id: 'r-wait', thread_id: 't-wait', state: 'waiting_interaction', resource_state: 'active' }),
      },
      {
        thread: makeThread({ thread_id: 't-ready', title: 'Ready task', parent_thread_id: 't-parent', origin_kind: 'delegate' }),
        work_state: 'result_available',
        latest_run: makeRun({ run_id: 'r-ready', thread_id: 't-ready' }),
      },
    ]
    vi.spyOn(api, 'listChildDelegations').mockResolvedValue({ children })
    render(
      <DelegatedTasksStrip
        threadId="t-parent"
        online
        onOpenChild={() => {}}
        onBringBack={() => {}}
        onBringAllBack={() => {}}
        onError={() => {}}
      />,
    )
    const strip = await screen.findByRole('region', { name: 'Delegated tasks' })
    expect(within(strip).getByText('1/2')).toBeTruthy()
    expect(within(strip).queryByText('All ready')).toBeNull()
    expect(within(strip).queryByRole('button', { name: 'Bring all back' })).toBeNull()
  })

  test('renders a quiet 1.5s Added to composer confirmation without any modal', async () => {
    const children: DelegationSummary[] = [
      {
        thread: makeThread({ thread_id: 't-one', title: 'Ready one', parent_thread_id: 't-parent', origin_kind: 'delegate' }),
        work_state: 'result_available',
        latest_run: makeRun({ run_id: 'r-one', thread_id: 't-one' }),
      },
      {
        thread: makeThread({ thread_id: 't-two', title: 'Ready two', parent_thread_id: 't-parent', origin_kind: 'delegate' }),
        work_state: 'result_available',
        latest_run: makeRun({ run_id: 'r-two', thread_id: 't-two' }),
      },
    ]
    const refs: ContextRef[] = [
      { kind: 'thread', thread_id: 't-one', title: 'Ready one' },
      { kind: 'thread', thread_id: 't-two', title: 'Ready two' },
    ]
    vi.spyOn(api, 'listChildDelegations').mockResolvedValue({ children })
    const rollupSpy = vi.spyOn(api, 'rollupChildDelegations').mockResolvedValue({
      parent_thread_id: 't-parent',
      included_count: 2,
      pending_count: 0,
      summary: 'Combined',
      context_refs: refs,
    })
    const onBringAllBack = vi.fn()
    render(
      <DelegatedTasksStrip
        threadId="t-parent"
        online
        onOpenChild={() => {}}
        onBringBack={() => {}}
        onBringAllBack={onBringAllBack}
        onError={() => {}}
      />,
    )
    const bringAll = await screen.findByRole('button', { name: 'Bring all back' })
    vi.useFakeTimers()
    fireEvent.click(bringAll)
    await act(async () => {
      await Promise.resolve()
    })
    expect(rollupSpy).toHaveBeenCalledWith('t-parent', { auto_deliver: 'draft' })
    expect(onBringAllBack).toHaveBeenCalledWith('t-parent', refs, 'Combined')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('status').textContent).toBe('Added to composer')
    act(() => {
      vi.advanceTimersByTime(1500)
    })
    expect(screen.queryByRole('status')).toBeNull()
  })
})

describe('Delegate dialog auto wakeup opt-in', () => {
  test('defaults off, sends auto_wakeup true when checked, and resets on reopen', async () => {
    mockAppApis()
    const parent = makeThread({ thread_id: 't-parent', title: 'Parent thread', updated_at: 1 })
    const child = makeThread({
      thread_id: 't-child',
      title: 'Audit auth',
      parent_thread_id: 't-parent',
      origin_kind: 'delegate',
    })
    vi.spyOn(api, 'snapshot').mockResolvedValue({
      seq: 1,
      projects: [project],
      threads: [parent],
      harnesses,
      check_templates: [],
      selected: makeDetail(parent, []),
    } satisfies EngineSnapshot)
    vi.spyOn(api, 'listChildDelegations').mockResolvedValue({ children: [] })
    const delegateSpy = vi.spyOn(api, 'delegateTask').mockResolvedValue({
      thread: child,
      run: makeRun({ run_id: 'r-child', thread_id: 't-child', harness_id: 'claude-acp', state: 'running', resource_state: 'active' }),
    })

    render(<App/>)
    await screen.findByRole('heading', { name: 'Parent thread' })
    fireEvent.click(screen.getByRole('button', { name: 'Attach files or images' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Delegate task' }))

    let dialog = await screen.findByRole('dialog')
    let checkbox = within(dialog).getByRole('checkbox', { name: 'Continue parent when all finish' }) as HTMLInputElement
    expect(checkbox.checked).toBe(false)
    fireEvent.change(within(dialog).getByLabelText('Task'), { target: { value: 'Audit auth' } })
    fireEvent.click(checkbox)
    expect(checkbox.checked).toBe(true)
    fireEvent.click(within(dialog).getByRole('button', { name: 'Start' }))

    await waitFor(() => expect(delegateSpy).toHaveBeenCalledWith('t-parent', expect.objectContaining({
      task: 'Audit auth',
      isolation: 'shared',
      auto_wakeup: true,
    })))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())

    fireEvent.click(screen.getByRole('button', { name: 'Attach files or images' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Delegate task' }))
    dialog = await screen.findByRole('dialog')
    checkbox = within(dialog).getByRole('checkbox', { name: 'Continue parent when all finish' }) as HTMLInputElement
    expect(checkbox.checked).toBe(false)
  })

  test('omits auto_wakeup when left unchecked', async () => {
    mockAppApis()
    const parent = makeThread({ thread_id: 't-parent', title: 'Parent thread', updated_at: 1 })
    const child = makeThread({
      thread_id: 't-child',
      title: 'Audit auth',
      parent_thread_id: 't-parent',
      origin_kind: 'delegate',
    })
    vi.spyOn(api, 'snapshot').mockResolvedValue({
      seq: 1,
      projects: [project],
      threads: [parent],
      harnesses,
      check_templates: [],
      selected: makeDetail(parent, []),
    } satisfies EngineSnapshot)
    vi.spyOn(api, 'listChildDelegations').mockResolvedValue({ children: [] })
    const delegateSpy = vi.spyOn(api, 'delegateTask').mockResolvedValue({
      thread: child,
      run: makeRun({ run_id: 'r-child', thread_id: 't-child', harness_id: 'claude-acp', state: 'running', resource_state: 'active' }),
    })

    render(<App/>)
    await screen.findByRole('heading', { name: 'Parent thread' })
    fireEvent.click(screen.getByRole('button', { name: 'Attach files or images' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Delegate task' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByLabelText('Task'), { target: { value: 'Audit auth' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Start' }))

    await waitFor(() => expect(delegateSpy).toHaveBeenCalledWith('t-parent', expect.objectContaining({
      task: 'Audit auth',
      isolation: 'shared',
    })))
    const payload = delegateSpy.mock.calls[0][1]
    expect(payload.auto_wakeup).toBeUndefined()
  })
})
