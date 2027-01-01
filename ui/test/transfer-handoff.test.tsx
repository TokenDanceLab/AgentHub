import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import type { ComponentProps } from 'react'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { App } from '@/App'
import { PromptDrafts } from '@/components/ai-elements/PromptDrafts'
import { ProjectsRail } from '@/features/projects/ProjectsRail'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { Engine } from '@/features/shell/controls'
import {
  api, type ContextRef, type EngineSnapshot, type Project, type QueuedTurn, type Run, type Thread, type ThreadDetail,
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
    thread_id: 't-cur',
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

function makeDetail(thread: Thread, runs: Run[] = [], queue: QueuedTurn[] = []): ThreadDetail {
  return {
    thread,
    runs,
    queue,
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

describe('Seamless mid-thread agent handoff', () => {
  test('renders a handoff hairline only when harness_id changes between consecutive agent turns', () => {
    const thread = makeThread({ thread_id: 't-handoff', title: 'Handoff' })
    const mixed = [
      makeRun({ run_id: 'r1', thread_id: 't-handoff', attempt: 1, harness_id: 'claude-acp', instruction: 'first' }),
      makeRun({ run_id: 'r2', thread_id: 't-handoff', attempt: 2, harness_id: 'codex-acp', instruction: 'second' }),
      makeRun({ run_id: 'r3', thread_id: 't-handoff', attempt: 3, harness_id: 'codex-acp', instruction: 'third' }),
    ]
    const { rerender } = render(
      <PromptDrafts>
        <ExecutionPane {...paneProps(makeDetail(thread, mixed))}/>
      </PromptDrafts>,
    )

    const dividers = document.querySelectorAll('.turn-handoff')
    expect(dividers).toHaveLength(1)
    expect(dividers[0].getAttribute('aria-label')).toBe('Continued with Codex')
    expect(dividers[0].textContent).toContain('Continued with Codex')
    expect(dividers[0].querySelector('.turn-handoff-label img')?.getAttribute('width')).toBe('12')
    expect(dividers[0].previousElementSibling?.getAttribute('data-turn-id')).toBe('r1')
    expect(dividers[0].nextElementSibling?.getAttribute('data-turn-id')).toBe('r2')

    const uniform = [
      makeRun({ run_id: 'r1', thread_id: 't-handoff', attempt: 1, harness_id: 'claude-acp', instruction: 'first' }),
      makeRun({ run_id: 'r2', thread_id: 't-handoff', attempt: 2, harness_id: 'claude-acp', instruction: 'second' }),
    ]
    rerender(
      <PromptDrafts>
        <ExecutionPane {...paneProps(makeDetail(thread, uniform))}/>
      </PromptDrafts>,
    )
    expect(document.querySelectorAll('.turn-handoff')).toHaveLength(0)
  })
})

describe('Fork and merge-back wire contract', () => {
  test('forkThread and mergeBackThread post to the locked endpoints', async () => {
    const client = createEngineClient(() => ({ baseURL: 'http://127.0.0.1:4321', bearerToken: 'local-test' }))
    const forked = makeThread({
      thread_id: 't-fork',
      title: 'Forked exploration',
      parent_thread_id: 't/1',
      origin_kind: 'fork',
      fork_after_run_id: 'r1',
    })
    const ref: ContextRef = {
      kind: 'thread',
      thread_id: 't-fork',
      run_id: 'r2',
      title: 'Forked exploration',
      excerpt: 'Explored the fork',
    }
    const fetchMock = vi.fn().mockImplementation(async () => Response.json({ thread: forked }))
    vi.stubGlobal('fetch', fetchMock)

    await expect(client.forkThread('t/1', { after_run_id: 'r1' })).resolves.toEqual({ thread: forked })
    let [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/fork')
    expect(init.method).toBe('POST')
    expect(JSON.parse(init.body)).toEqual({ after_run_id: 'r1' })

    fetchMock.mockResolvedValueOnce(Response.json({ target_thread_id: 't/1', context_ref: ref }))
    await expect(client.mergeBackThread('t-fork')).resolves.toEqual({ target_thread_id: 't/1', context_ref: ref })
    ;[url, init] = fetchMock.mock.calls[1]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t-fork/merge-back')
    expect(init.method).toBe('POST')
    expect(JSON.parse(init.body)).toEqual({})
  })

  test('updateQueuedTurn forwards context_refs including clearing with an empty list', async () => {
    const client = createEngineClient(() => ({ baseURL: 'http://127.0.0.1:4321', bearerToken: 'local-test' }))
    const fetchMock = vi.fn().mockImplementation(async () => Response.json({ queue_id: 'q1' }))
    vi.stubGlobal('fetch', fetchMock)
    const refs: ContextRef[] = [{ kind: 'thread', thread_id: 't-auth', title: 'Auth migration' }]

    await client.updateQueuedTurn('t/1', 'q/1', { context_refs: [] })
    let [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/queue/q%2F1')
    expect(init.method).toBe('PATCH')
    expect(JSON.parse(init.body)).toEqual({ context_refs: [] })

    await client.updateQueuedTurn('t/1', 'q/1', { context_refs: refs })
    ;[url, init] = fetchMock.mock.calls[1]
    expect(JSON.parse(init.body)).toEqual({ context_refs: refs })
  })
})

describe('Fork from here and Bring back', () => {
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

  test('Fork from here calls forkThread with after_run_id and navigates to the new thread', async () => {
    mockAppApis()
    const parent = makeThread({ thread_id: 't-parent', title: 'Parent thread', updated_at: 1 })
    const run = makeRun({ run_id: 'r1', thread_id: 't-parent', instruction: 'Plan the work' })
    const forked = makeThread({
      thread_id: 't-fork',
      title: 'Forked exploration',
      parent_thread_id: 't-parent',
      origin_kind: 'fork',
      fork_after_run_id: 'r1',
      updated_at: 5,
    })
    const snapshotFor = (id: string): EngineSnapshot => ({
      seq: 1,
      projects: [project],
      threads: id === 't-fork' ? [parent, forked] : [parent],
      harnesses,
      check_templates: [],
      selected: id === 't-fork'
        ? makeDetail(forked, [])
        : makeDetail(parent, [run]),
    })
    const snapshotSpy = vi.spyOn(api, 'snapshot').mockImplementation(async id => snapshotFor(id === 't-fork' ? 't-fork' : 't-parent'))
    const forkSpy = vi.spyOn(api, 'forkThread').mockResolvedValue({ thread: forked })

    render(<App/>)
    await screen.findByRole('heading', { name: 'Parent thread' })

    fireEvent.click(screen.getByRole('button', { name: 'Fork from here' }))

    await waitFor(() => expect(forkSpy).toHaveBeenCalledWith('t-parent', { after_run_id: 'r1' }))
    await screen.findByRole('heading', { name: 'Forked exploration' })
    expect(snapshotSpy).toHaveBeenCalledWith('t-fork', expect.anything())
    expect(screen.getByRole('button', { name: 'Forked from Parent thread' })).toBeTruthy()
  })

  test('Bring back calls mergeBackThread, pre-fills the parent composer chip, and switches to the parent', async () => {
    mockAppApis()
    const parent = makeThread({ thread_id: 't-parent', title: 'Parent thread', updated_at: 1 })
    const forked = makeThread({
      thread_id: 't-fork',
      title: 'Forked exploration',
      parent_thread_id: 't-parent',
      origin_kind: 'fork',
      fork_after_run_id: 'r1',
      updated_at: 5,
    })
    const forkRun = makeRun({ run_id: 'r2', thread_id: 't-fork', instruction: 'Explore the fork' })
    const ref: ContextRef = {
      kind: 'thread',
      thread_id: 't-fork',
      run_id: 'r2',
      title: 'Forked exploration',
      excerpt: 'Explored the fork',
    }
    const snapshotFor = (id: string): EngineSnapshot => ({
      seq: 1,
      projects: [project],
      threads: [parent, forked],
      harnesses,
      check_templates: [],
      selected: id === 't-parent'
        ? makeDetail(parent, [])
        : makeDetail(forked, [forkRun]),
    })
    const snapshotSpy = vi.spyOn(api, 'snapshot').mockImplementation(async id => snapshotFor(id === 't-parent' ? 't-parent' : 't-fork'))
    const mergeSpy = vi.spyOn(api, 'mergeBackThread').mockResolvedValue({ target_thread_id: 't-parent', context_ref: ref })

    render(<App/>)
    await screen.findByRole('heading', { name: 'Forked exploration' })
    expect(screen.getByRole('button', { name: 'Forked from Parent thread' })).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: 'Bring back' }))

    await waitFor(() => expect(mergeSpy).toHaveBeenCalledWith('t-fork'))
    await screen.findByRole('heading', { name: 'Parent thread' })
    expect(snapshotSpy).toHaveBeenCalledWith('t-parent', expect.anything())
    const chips = await screen.findByLabelText('Referenced threads')
    expect(within(chips).getByText('Forked exploration')).toBeTruthy()
  })

  test('provenance falls back when parent is missing and hides Bring back until a turn completes', () => {
    const archivedParent = makeThread({ thread_id: 't-parent', title: 'Archived parent', state: 'archived' })
    const forked = makeThread({ thread_id: 't-fork', title: 'Fork', parent_thread_id: 't-parent' })
    const completed = makeRun({ run_id: 'r2', thread_id: 't-fork' })
    const { rerender } = render(
      <PromptDrafts>
        <ExecutionPane {...paneProps(makeDetail(forked, [completed]), {
          threads: [archivedParent],
          onChooseThread: () => {},
        })}/>
      </PromptDrafts>,
    )
    expect(screen.getByRole('button', { name: 'Forked from Archived parent' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Bring back' })).toBeNull()

    rerender(
      <PromptDrafts>
        <ExecutionPane {...paneProps(makeDetail(forked, [completed]), {
          threads: [],
          onChooseThread: () => {},
        })}/>
      </PromptDrafts>,
    )
    expect(screen.getByRole('button', { name: 'Forked from parent thread' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Bring back' })).toBeNull()

    const activeParent = makeThread({ thread_id: 't-parent', title: 'Active parent' })
    const running = makeRun({ run_id: 'r3', thread_id: 't-fork', state: 'running', resource_state: 'active' })
    rerender(
      <PromptDrafts>
        <ExecutionPane {...paneProps(makeDetail(forked, [running]), {
          threads: [activeParent],
          onChooseThread: () => {},
        })}/>
      </PromptDrafts>,
    )
    expect(screen.getByRole('button', { name: 'Forked from Active parent' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Bring back' })).toBeNull()
  })
})

function renderRail(snapshot: EngineSnapshot) {
  return render(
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
        submit: async fn => {
          await fn()
          return true
        },
        dismiss: () => {},
        locked: false,
        stale: false,
        moved: false,
        sync: async () => true,
      }}
    >
      <ProjectsRail
        choose={() => {}}
        newThread={() => {}}
        addFolder={() => {}}
        search={() => {}}
        openProjectSettings={() => {}}
        onOpenDirectory={() => {}}
        onOpenTerminal={() => {}}
        desktop={false}
        demo={false}
      />
    </Engine.Provider>,
  )
}

function railRows() {
  return Array.from(document.querySelectorAll<HTMLButtonElement>('button.thread-row'))
}

function railRow(title: string) {
  return railRows().find(row => row.querySelector('.thread-row-line .truncate')?.textContent === title)
}

function railTitles() {
  return railRows().map(row => row.querySelector('.thread-row-line .truncate')?.textContent)
}

describe('ProjectsRail child threads', () => {
  function railSnapshot(): EngineSnapshot {
    const parent = makeThread({ thread_id: 't-parent', project_id: 'p1', title: 'Parent', updated_at: 5, model: 'opus' })
    const child = makeThread({
      thread_id: 't-child',
      project_id: 'p1',
      title: 'Child fork',
      parent_thread_id: 't-parent',
      origin_kind: 'fork',
      updated_at: 8,
      model: 'sonnet',
    })
    const root = makeThread({ thread_id: 't-root', project_id: 'p1', title: 'Root after', updated_at: 3 })
    const orphan = makeThread({
      thread_id: 't-orphan',
      project_id: 'p1',
      title: 'Orphan',
      parent_thread_id: 't-gone',
      updated_at: 2,
    })
    const archived = makeThread({ thread_id: 't-gone', project_id: 'p1', title: 'Archived parent', state: 'archived', updated_at: 9 })
    return {
      seq: 1,
      projects: [{ ...project, project_id: 'p1' }],
      threads: [child, parent, root, orphan, archived],
      thread_summaries: {
        't-parent': { badge: 'verified' },
        't-child': { badge: 'failed' },
        't-root': { badge: 'verified' },
        't-orphan': { badge: 'verified' },
      },
      harnesses: [],
      check_templates: [],
    }
  }

  test('places children directly beneath their parent, keeps orphans visible, and honors both density modes', async () => {
    renderRail(railSnapshot())

    expect(railTitles()).toEqual(['Parent', 'Child fork', 'Root after', 'Orphan'])
    const parentRow = railRow('Parent')!
    const childRow = railRow('Child fork')!
    const orphanRow = railRow('Orphan')!
    expect(parentRow.getAttribute('data-child')).toBeNull()
    expect(childRow.getAttribute('data-child')).toBe('true')
    expect(childRow.closest('.thread-row-wrap')?.getAttribute('data-child')).toBe('true')
    expect(childRow.querySelector('.thread-child-icon')).toBeTruthy()
    expect(orphanRow.getAttribute('data-child')).toBeNull()

    expect(parentRow.getAttribute('data-density')).toBe('compact')
    expect(childRow.getAttribute('data-density')).toBe('compact')
    expect(document.querySelectorAll('.thread-subline')).toHaveLength(0)

    fireEvent.click(screen.getByRole('button', { name: /Filter threads:/ }))
    fireEvent.click(screen.getByRole('menuitemradio', { name: 'Two lines' }))
    expect(railRow('Parent')?.getAttribute('data-density')).toBe('detailed')
    expect(railRow('Child fork')?.getAttribute('data-density')).toBe('detailed')
    expect(railRow('Parent')?.querySelector('.thread-subline')).toBeTruthy()
    expect(railRow('Child fork')?.querySelector('.thread-subline')).toBeTruthy()
  })

  test('renders a child at top level when its parent is filtered out', () => {
    renderRail(railSnapshot())

    fireEvent.click(screen.getByRole('button', { name: /Filter threads:/ }))
    fireEvent.click(screen.getByRole('menuitemradio', { name: 'Needs input' }))

    expect(railTitles()).toEqual(['Child fork'])
    expect(railRow('Child fork')?.getAttribute('data-child')).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: /Filter threads:/ }))
    fireEvent.click(screen.getByRole('menuitemradio', { name: 'All' }))
    expect(railTitles()).toEqual(['Parent', 'Child fork', 'Root after', 'Orphan'])
    expect(railRow('Child fork')?.getAttribute('data-child')).toBe('true')
  })
})

describe('Queued turn context_refs editing', () => {
  const curThread = makeThread({ thread_id: 't-cur', project_id: 'p1', title: 'Current thread', updated_at: 10 })
  const sidebarThread = makeThread({ thread_id: 't-side', project_id: 'p1', title: 'Sidebar refactor', updated_at: 30 })
  const authThread = makeThread({ thread_id: 't-auth', project_id: 'p1', title: 'Auth migration', updated_at: 20 })
  const activeRun = makeRun({
    run_id: 'r-active',
    thread_id: 't-cur',
    state: 'running',
    resource_state: 'active',
    instruction: 'Working',
  })

  function queuedDetail(refs?: ContextRef[]): ThreadDetail {
    return makeDetail(curThread, [activeRun], [{
      queue_id: 'q0',
      thread_id: 't-cur',
      position: 1,
      harness_id: 'claude-acp',
      runtime_mode: 'auto_edit',
      resume_session: true,
      instruction: 'Existing queued step',
      context_refs: refs,
      created_at: 1001,
    }])
  }

  function mockUpdate() {
    vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r-active', content: '', items: [], truncated: false })
    return vi.spyOn(api, 'updateQueuedTurn').mockResolvedValue({
      queue_id: 'q0',
      thread_id: 't-cur',
      position: 1,
      harness_id: 'claude-acp',
      runtime_mode: 'auto_edit',
      resume_session: true,
      instruction: 'Edited queued step',
      created_at: 1001,
    })
  }

  test('clearing chips sends context_refs: [] in the queue PATCH', async () => {
    const updateSpy = mockUpdate()
    render(
      <PromptDrafts>
        <ExecutionPane {...paneProps(queuedDetail([{ kind: 'thread', thread_id: 't-side', title: 'Sidebar refactor' }]), {
          threads: [curThread, sidebarThread, authThread],
        })}/>
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByLabelText('Edit queued message'))
    expect(within(screen.getByLabelText('Referenced threads')).getByText('Sidebar refactor')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Remove Sidebar refactor' }))
    expect(screen.queryByLabelText('Referenced threads')).toBeNull()
    const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement
    fireEvent.change(textarea, { target: { value: 'Edited queued step' } })
    fireEvent.click(screen.getByRole('button', { name: 'Queue follow-up' }))

    await waitFor(() => expect(updateSpy).toHaveBeenCalledTimes(1))
    expect(updateSpy).toHaveBeenCalledWith('t-cur', 'q0', expect.objectContaining({
      instruction: 'Edited queued step',
      harness_id: 'claude-acp',
      context_refs: [],
    }))
  })

  test('replacing chips sends the updated context_refs list in the queue PATCH', async () => {
    const updateSpy = mockUpdate()
    render(
      <PromptDrafts>
        <ExecutionPane {...paneProps(queuedDetail([{ kind: 'thread', thread_id: 't-side', title: 'Sidebar refactor' }]), {
          threads: [curThread, sidebarThread, authThread],
        })}/>
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByLabelText('Edit queued message'))
    fireEvent.click(screen.getByRole('button', { name: 'Remove Sidebar refactor' }))
    const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement
    const value = 'Edited queued step #auth'
    fireEvent.change(textarea, { target: { value, selectionStart: value.length } })
    const menu = screen.getByRole('listbox', { name: 'Reference a thread' })
    expect(within(menu).getAllByRole('option')).toHaveLength(1)
    fireEvent.keyDown(textarea, { key: 'Enter' })
    expect(within(screen.getByLabelText('Referenced threads')).getByText('Auth migration')).toBeTruthy()
    fireEvent.change(textarea, { target: { value: 'Edited queued step' } })
    fireEvent.click(screen.getByRole('button', { name: 'Queue follow-up' }))

    await waitFor(() => expect(updateSpy).toHaveBeenCalledTimes(1))
    expect(updateSpy).toHaveBeenCalledWith('t-cur', 'q0', expect.objectContaining({
      instruction: 'Edited queued step',
      harness_id: 'claude-acp',
      context_refs: [{ kind: 'thread', thread_id: 't-auth', title: 'Auth migration' }],
    }))
  })
})
