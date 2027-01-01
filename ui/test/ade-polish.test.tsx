import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { App } from '@/App'
import { MessageResponse, classifyMessageLink } from '@/components/ai-elements/Message'
import { WorkGroup } from '@/components/ai-elements/WorkLog'
import { FilesPane } from '@/features/files/FilesPane'
import { OverviewPane } from '@/features/review/OverviewPane'
import { Review } from '@/features/review/Review'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { collectThreadFindMatches, clampFindIndex, findOccurrences, MAX_FIND_MATCHES, stepFindIndex } from '@/features/run/threadFind'
import { Engine } from '@/features/shell/controls'
import { api, type EngineSnapshot, type Project, type Run, type RunItem, type Thread, type ThreadDetail } from '@/lib/api'
import type { StreamHandlers } from '@/lib/events'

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

const project: Project = {
  project_id: 'p-notes',
  name: 'notes',
  workspace_root: '/work/docs',
  state: 'active',
  vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main'] },
  created_at: 1,
  updated_at: 1,
}

const baseThread: Thread = {
  thread_id: 't-files',
  project_id: 'p-notes',
  title: 'Polish',
  env_mode: 'local',
  runtime_mode: 'auto_edit',
  workspace_path: '/work/docs',
  state: 'active',
  created_at: 1,
  updated_at: 1,
}

function makeDetail(thread: Thread, runs: Run[] = []): ThreadDetail {
  return {
    thread,
    runs,
    interactions: [],
    revisions: [],
    checks: [],
    decisions: [],
    deliveries: [],
    allowed_actions: ['start_run'],
    blockers: [],
  }
}

function findCount(): string {
  return document.querySelector('.thread-find-count')?.textContent ?? ''
}

function controls(overrides: Record<string, unknown> = {}) {
  return {
    snapshot: undefined,
    online: true,
    reconnecting: false,
    busy: false,
    notice: '',
    liveDelta: null,
    draftProjectID: '',
    select: () => {},
    startDraft: () => {},
    refresh: async () => {},
    report: vi.fn(),
    submit: async () => true,
    dismiss: () => {},
    locked: false,
    stale: false,
    moved: false,
    sync: async () => true,
    ...overrides,
  } as never
}

test('OverviewPane shows the harness icon and name when a run has no explicit model', () => {
  const harnesses = [{
    id: 'codex-acp',
    display_name: 'Codex (ACP)',
    capabilities: { interactive_permissions: true, session_resume: true },
  }]
  const run: Run = {
    run_id: 'r1',
    thread_id: baseThread.thread_id,
    attempt: 1,
    kind: 'agent',
    harness_id: 'codex-acp',
    instruction: 'Refactor',
    state: 'completed',
    resource_state: 'quiescent',
  }
  const { rerender } = render(
    <OverviewPane detail={makeDetail(baseThread, [run])} project={project} harnesses={harnesses}/>,
  )
  expect(screen.getByText('Codex')).toBeTruthy()
  expect(screen.queryByText('—')).toBeNull()
  expect(screen.getByText('Codex').closest('dd')?.querySelector('img')).toBeTruthy()

  rerender(
    <OverviewPane
      detail={makeDetail(baseThread, [{ ...run, model: 'opus' }])}
      project={project}
      harnesses={harnesses}
    />,
  )
  expect(screen.getByText('Claude Opus')).toBeTruthy()
  expect(screen.queryByText('Codex')).toBeNull()
})

test('Message classifies links safely and keeps unsafe schemes inert', () => {
  expect(classifyMessageLink('https://example.com/docs')).toEqual({ kind: 'external', url: 'https://example.com/docs' })
  expect(classifyMessageLink('http://example.com')).toEqual({ kind: 'inert' })
  expect(classifyMessageLink('./docs/guide.md#install')).toEqual({ kind: 'file', path: 'docs/guide.md' })
  expect(classifyMessageLink('src/App.tsx')).toEqual({ kind: 'file', path: 'src/App.tsx' })
  expect(classifyMessageLink('javascript:alert(1)')).toEqual({ kind: 'inert' })
  expect(classifyMessageLink('data:text/html,<b>x</b>')).toEqual({ kind: 'inert' })
  expect(classifyMessageLink('../secret.txt')).toEqual({ kind: 'inert' })
  expect(classifyMessageLink('%2e%2e/secret.txt')).toEqual({ kind: 'inert' })
  expect(classifyMessageLink('/etc/passwd')).toEqual({ kind: 'inert' })
  expect(classifyMessageLink('#section')).toEqual({ kind: 'inert' })
})

test('MessageResponse renders clickable workspace file pills and external links', async () => {
  const onPreviewFile = vi.fn()
  const onOpenExternal = vi.fn()
  render(
    <MessageResponse
      streaming={false}
      text={[
        '[guide](docs/guide.md)',
        '[site](https://example.com/docs)',
        '[plain](http://example.com/plain)',
        '[xss](javascript:alert(1))',
        '[up](../secret.txt)',
      ].join(' ')}
      onPreviewFile={onPreviewFile}
      onOpenExternal={onOpenExternal}
    />,
  )

  const guide = await screen.findByRole('button', { name: 'guide' })
  fireEvent.click(guide)
  expect(onPreviewFile).toHaveBeenCalledExactlyOnceWith('docs/guide.md')

  const site = screen.getByRole('link', { name: 'site' })
  expect(site.getAttribute('href')).toBe('https://example.com/docs')
  expect(site.getAttribute('target')).toBe('_blank')
  expect(site.getAttribute('rel')).toBe('noopener noreferrer')
  fireEvent.click(site)
  expect(onOpenExternal).toHaveBeenCalledExactlyOnceWith('https://example.com/docs')

  const plain = screen.queryByRole('link', { name: 'plain' })
  expect(plain).toBeNull()
  fireEvent.click(screen.getByText('plain'))
  expect(onOpenExternal).toHaveBeenCalledTimes(1)

  expect(screen.queryByRole('link', { name: 'xss' })).toBeNull()
  expect(screen.queryByRole('link', { name: 'up' })).toBeNull()
  fireEvent.click(screen.getByText('xss'))
  fireEvent.click(screen.getByText('up'))
  expect(onPreviewFile).toHaveBeenCalledTimes(1)
  expect(onOpenExternal).toHaveBeenCalledTimes(1)
})

test('WorkLog file action previews the file without toggling the row', () => {
  const onPreviewFile = vi.fn()
  const items: RunItem[] = [
    {
      item_id: 't1',
      kind: 'tool',
      tool_kind: 'read',
      title: 'Read file',
      paths: ['src/main.go'],
      status: 'completed',
      output_preview: 'package main',
    },
  ]
  const { container } = render(
    <WorkGroup items={items} active={true} onPreviewFile={onPreviewFile}/>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Preview src/main.go in Files' }))
  expect(onPreviewFile).toHaveBeenCalledExactlyOnceWith('src/main.go')
  expect(container.querySelector('.worklog-detail')).toBeNull()
  const rowButton = screen.getByText('src/main.go').closest('button')
  expect(rowButton?.getAttribute('aria-expanded')).toBe('false')
})

test('Diff file header preview button hands the path to the inspector', async () => {
  vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: baseThread.thread_id,
    summary: { files_changed: 1, added: 0, modified: 1, deleted: 0, additions: 1, deletions: 0 },
    files: [{
      path: 'src/app.ts',
      change: 'modified',
      binary: false,
      additions: 1,
      deletions: 0,
      patch: '@@ -1 +1 @@\n+const a = 1\n',
    }],
  })
  const onPreviewFile = vi.fn()
  render(
    <Engine.Provider value={controls()}>
      <Review
        detail={makeDetail(baseThread)}
        project={project}
        harnesses={[]}
        seq={1}
        tab="diff"
        onTab={() => {}}
        onPreviewFile={onPreviewFile}
      />
    </Engine.Provider>,
  )
  await screen.findByText('app.ts')
  fireEvent.click(screen.getByRole('button', { name: 'Preview file' }))
  expect(onPreviewFile).toHaveBeenCalledExactlyOnceWith('src/app.ts')
})

test('Diff previews files under the active child repository and hides deleted files', async () => {
  const multiProject: Project = {
    ...project,
    project_id: 'p-multi',
    name: 'multi',
    workspace_root: '/work/multi',
    vcs: {
      kind: 'multi_repo',
      default_branch: 'main',
      has_commits: true,
      branches: ['main'],
      repositories: [
        { rel_path: 'services/api', name: 'api', has_commits: true },
        { rel_path: 'web', name: 'web', has_commits: true },
      ],
    },
  }
  const multiThread: Thread = {
    ...baseThread,
    thread_id: 't-multi',
    project_id: 'p-multi',
    workspace_path: '/work/multi',
  }
  const liveDiff = vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: multiThread.thread_id,
    summary: { files_changed: 2, added: 0, modified: 1, deleted: 1, additions: 1, deletions: 1 },
    files: [
      {
        path: 'old.ts',
        change: 'deleted',
        binary: false,
        additions: 0,
        deletions: 1,
        patch: '@@ -1 +0,0 @@\n-const old = 1\n',
      },
      {
        path: 'src/app.ts',
        change: 'modified',
        binary: false,
        additions: 1,
        deletions: 0,
        patch: '@@ -1 +1 @@\n+const a = 1\n',
      },
    ],
  })
  const onPreviewFile = vi.fn()
  render(
    <Engine.Provider value={controls()}>
      <Review
        detail={makeDetail(multiThread)}
        project={multiProject}
        harnesses={[]}
        seq={1}
        tab="diff"
        onTab={() => {}}
        onPreviewFile={onPreviewFile}
      />
    </Engine.Provider>,
  )
  await screen.findByRole('heading', { name: /old\.ts/ })
  expect(screen.queryByRole('button', { name: 'Preview file' })).toBeNull()

  const appFile = screen.getAllByText('app.ts')[0]
  fireEvent.click(appFile)
  fireEvent.click(screen.getByRole('button', { name: 'Preview file' }))
  expect(onPreviewFile).toHaveBeenCalledExactlyOnceWith('services/api/src/app.ts')
  expect(liveDiff).toHaveBeenCalledWith('t-multi', 'services/api', '', expect.any(AbortSignal))
})

test('FilesPane offers a same-origin download link in the browser host', async () => {
  vi.spyOn(api, 'listFiles').mockResolvedValue({ files: ['budget.xlsx'] })
  vi.spyOn(api, 'filePreview').mockResolvedValue({
    path: 'budget.xlsx',
    kind: 'table',
    mime_type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    size: 4096,
    sheets: [{ name: 'Q1', rows: [['Item', 'Cost'], ['GPU', '1200']] }],
  })
  render(
    <Engine.Provider value={controls()}>
      <FilesPane thread={baseThread} project={project} seq={1}/>
    </Engine.Provider>,
  )
  await waitFor(() => expect(screen.getByText('budget.xlsx')).toBeTruthy())
  fireEvent.click(screen.getByRole('button', { name: /budget\.xlsx/i }))
  await screen.findByText('GPU')

  const link = screen.getByRole('link', { name: 'Download file' })
  expect(link.getAttribute('href')).toBe('/api/v1/threads/t-files/files/raw?path=budget.xlsx&download=1')
  expect(link.getAttribute('download')).toBe('budget.xlsx')
  expect(screen.queryByRole('button', { name: 'Open in default app' })).toBeNull()
})

test('FilesPane opens the selected workspace file through the desktop host', async () => {
  const calls: Array<[string, unknown[]]> = []
  vi.stubGlobal('mygo', {
    call: vi.fn(async (method: string, ...args: unknown[]) => {
      calls.push([method, args])
      return undefined
    }),
  })
  vi.spyOn(api, 'listFiles').mockResolvedValue({ files: ['notes/plan.md'] })
  vi.spyOn(api, 'filePreview').mockResolvedValue({
    path: 'notes/plan.md',
    kind: 'markdown',
    language: 'markdown',
    mime_type: 'text/markdown',
    size: 32,
    text: '# Plan',
  })
  const report = vi.fn()
  render(
    <Engine.Provider value={controls({ report })}>
      <FilesPane thread={baseThread} project={project} seq={1}/>
    </Engine.Provider>,
  )
  await waitFor(() => expect(screen.getByText('plan.md')).toBeTruthy())
  fireEvent.click(screen.getByRole('button', { name: /plan\.md/i }))
  const openButton = await screen.findByRole('button', { name: 'Open in default app' })
  fireEvent.click(openButton)
  await waitFor(() => expect(calls).toContainEqual(['HostService.OpenFile', ['/work/docs/notes/plan.md']]))
  expect(report).not.toHaveBeenCalled()
  expect(screen.queryByRole('link', { name: 'Download file' })).toBeNull()
})

test('ExecutionPane in-thread find opens, counts matches, navigates, and restores focus', async () => {
  const run1: Run = {
    run_id: 'r-find-1',
    thread_id: 't-find',
    attempt: 1,
    kind: 'agent',
    harness_id: 'demo',
    instruction: 'First alpha request',
    state: 'completed',
    resource_state: 'quiescent',
  }
  const run2: Run = {
    ...run1,
    run_id: 'r-find-2',
    attempt: 2,
    instruction: 'Second alpha request',
  }
  const detail = makeDetail(
    { ...baseThread, thread_id: 't-find', title: 'Find' },
    [run1, run2],
  )
  vi.spyOn(api, 'output').mockImplementation(async (runId: string) => {
    if (runId === 'r-find-1') {
      return {
        run_id: 'r-find-1',
        content: '',
        truncated: false,
        items: [{ item_id: 'm1', kind: 'message' as const, text: 'Assistant mentions nebula in reply' }],
      }
    }
    return { run_id: 'r-find-2', content: 'Second reply about stars', truncated: false }
  })
  const paneProps = {
    detail,
    harnesses: [{ id: 'demo', display_name: 'Demo', capabilities: { interactive_permissions: false, session_resume: false } }],
    defaultHarnessId: 'demo',
    online: true,
    desktop: false,
    liveDelta: null,
    onChanged: () => {},
    onError: () => {},
  }
  const { rerender } = render(<ExecutionPane {...paneProps}/>)
  await screen.findByText('Assistant mentions nebula in reply')

  fireEvent.keyDown(window, { key: 'f', ctrlKey: true })
  const search = screen.getByLabelText('Search loaded turns') as HTMLInputElement
  expect(document.activeElement).toBe(search)

  fireEvent.change(search, { target: { value: 'alpha' } })
  expect(findCount()).toBe('1 / 2')
  expect(document.getElementById('turn-r-find-1')?.getAttribute('data-find-match')).toBe('active')
  expect(document.getElementById('turn-r-find-2')?.getAttribute('data-find-match')).toBe('match')

  fireEvent.keyDown(search, { key: 'Enter' })
  expect(findCount()).toBe('2 / 2')
  expect(document.getElementById('turn-r-find-2')?.getAttribute('data-find-match')).toBe('active')
  expect(document.getElementById('turn-r-find-1')?.getAttribute('data-find-match')).toBe('match')

  fireEvent.keyDown(search, { key: 'Enter', shiftKey: true })
  expect(findCount()).toBe('1 / 2')

  fireEvent.click(screen.getByRole('button', { name: 'Next match' }))
  expect(findCount()).toBe('2 / 2')
  fireEvent.click(screen.getByRole('button', { name: 'Previous match' }))
  expect(findCount()).toBe('1 / 2')

  fireEvent.change(search, { target: { value: 'nebula' } })
  expect(findCount()).toBe('1 / 1')
  expect(document.getElementById('turn-r-find-1')?.getAttribute('data-find-match')).toBe('active')

  fireEvent.keyDown(search, { key: 'Escape' })
  expect(screen.queryByLabelText('Search loaded turns')).toBeNull()
  expect(document.getElementById('turn-r-find-1')?.getAttribute('data-find-match')).toBeNull()
  expect(document.activeElement).toBe(screen.getByLabelText('Message'))

  rerender(<ExecutionPane {...paneProps} findRequest={1}/>)
  expect(await screen.findByLabelText('Search loaded turns')).toBeTruthy()
})

test('thread find steps across every occurrence within a turn and reports no matches', async () => {
  expect(findOccurrences('Alpha alpha ALPHA', 'alpha')).toEqual([
    { start: 0, length: 5 },
    { start: 6, length: 5 },
    { start: 12, length: 5 },
  ])
  expect(findOccurrences('nothing here', 'alpha')).toEqual([])
  expect(stepFindIndex(0, 3, -1)).toBe(2)
  expect(stepFindIndex(2, 3, 1)).toBe(0)
  expect(clampFindIndex(9, 3)).toBe(2)
  expect(clampFindIndex(-1, 0)).toBe(0)

  const run: Run = {
    run_id: 'r-occ',
    thread_id: 't-occ',
    attempt: 1,
    kind: 'agent',
    harness_id: 'demo',
    instruction: 'alpha alpha alpha',
    state: 'completed',
    resource_state: 'quiescent',
  }
  const detail = makeDetail({ ...baseThread, thread_id: 't-occ', title: 'Occurrences' }, [run])
  vi.spyOn(api, 'output').mockResolvedValue({
    run_id: 'r-occ',
    content: '',
    truncated: false,
    items: [{ item_id: 'm1', kind: 'message', text: 'reply alpha' }],
  })
  render(
    <ExecutionPane
      detail={detail}
      harnesses={[{ id: 'demo', display_name: 'Demo', capabilities: { interactive_permissions: false, session_resume: false } }]}
      defaultHarnessId="demo"
      online={true}
      desktop={false}
      liveDelta={null}
      onChanged={() => {}}
      onError={() => {}}
    />,
  )
  await screen.findByText('reply alpha')
  fireEvent.keyDown(window, { key: 'f', ctrlKey: true })
  const search = screen.getByLabelText('Search loaded turns')
  fireEvent.change(search, { target: { value: 'alpha' } })
  expect(findCount()).toBe('1 / 4')
  fireEvent.keyDown(search, { key: 'Enter' })
  fireEvent.keyDown(search, { key: 'Enter' })
  fireEvent.keyDown(search, { key: 'Enter' })
  expect(findCount()).toBe('4 / 4')
  expect(document.getElementById('turn-r-occ')?.getAttribute('data-find-match')).toBe('active')
  fireEvent.keyDown(search, { key: 'Enter' })
  expect(findCount()).toBe('1 / 4')

  fireEvent.change(search, { target: { value: 'absent-term' } })
  expect(findCount()).toBe('0 / 0')
  expect(document.querySelector('.thread-find-count')?.getAttribute('data-empty')).toBe('true')
  expect(screen.getByRole('button', { name: 'Next match' }).hasAttribute('disabled')).toBe(true)
})

test('thread find paints ranges with the CSS Custom Highlight API when available', async () => {
  const registry = new Map<string, { ranges: Range[]; priority?: number }>()
  class FakeHighlight {
    priority = 0
    ranges: Range[]
    constructor(...ranges: Range[]) { this.ranges = ranges }
  }
  vi.stubGlobal('CSS', {
    highlights: {
      set: (name: string, highlight: unknown) => {
        registry.set(name, highlight as { ranges: Range[]; priority?: number })
      },
      delete: (name: string) => { registry.delete(name) },
    },
  })
  vi.stubGlobal('Highlight', FakeHighlight)
  const run: Run = {
    run_id: 'r-hl',
    thread_id: 't-hl',
    attempt: 1,
    kind: 'agent',
    harness_id: 'demo',
    instruction: 'alpha alpha',
    state: 'completed',
    resource_state: 'quiescent',
  }
  vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r-hl', content: '', truncated: false })
  render(
    <ExecutionPane
      detail={makeDetail({ ...baseThread, thread_id: 't-hl', title: 'Highlight' }, [run])}
      harnesses={[{ id: 'demo', display_name: 'Demo', capabilities: { interactive_permissions: false, session_resume: false } }]}
      defaultHarnessId="demo"
      online={true}
      desktop={false}
      liveDelta={null}
      onChanged={() => {}}
      onError={() => {}}
    />,
  )
  fireEvent.keyDown(window, { key: 'f', ctrlKey: true })
  const search = screen.getByLabelText('Search loaded turns')
  fireEvent.change(search, { target: { value: 'alpha' } })
  expect(findCount()).toBe('1 / 2')
  expect(registry.get('ah-thread-find')?.ranges).toHaveLength(1)
  expect(registry.get('ah-thread-find-active')?.ranges).toHaveLength(1)
  expect(registry.get('ah-thread-find-active')?.priority).toBe(1)

  fireEvent.keyDown(search, { key: 'Enter' })
  expect(findCount()).toBe('2 / 2')
  expect(registry.get('ah-thread-find')?.ranges).toHaveLength(1)
  expect(registry.get('ah-thread-find-active')?.ranges).toHaveLength(1)

  fireEvent.keyDown(search, { key: 'Escape' })
  expect(registry.size).toBe(0)
})

test('workbench mirrors waiting threads in title, desktop badge, and command palette', async () => {
  const hostCall = vi.fn(async (method: string) => {
    if (method === 'HostService.Bootstrap') return { base_url: 'http://127.0.0.1:8899', bearer_token: 'fixture' }
    if (method === 'HostService.RestoreWorkbench') return { page: 1, state: { thread_id: '', drafts: [] } }
    return undefined
  })
  vi.stubGlobal('mygo', { call: hostCall })
  const alpha: Thread = { ...baseThread, thread_id: 't-alpha', title: 'Alpha', workspace_path: '/work/docs' }
  const beta: Thread = { ...alpha, thread_id: 't-beta', title: 'Beta' }
  const snapshot = (selectedId: string): EngineSnapshot => ({
    seq: 1,
    projects: [project],
    threads: [alpha, beta],
    thread_summaries: {
      't-alpha': { badge: 'waiting_interaction' },
      't-beta': { badge: 'waiting_interaction' },
    },
    harnesses: [{ id: 'demo', display_name: 'Demo', protocol: 'demo', capabilities: { interactive_permissions: false, session_resume: false } }],
    check_templates: [],
    selected: makeDetail(selectedId === 't-beta' ? beta : alpha),
  })
  const snapSpy = vi.spyOn(api, 'snapshot').mockImplementation(
    async (threadId?: string) => snapshot(threadId === 't-beta' ? 't-beta' : 't-alpha'),
  )
  render(<App/>)
  await screen.findByRole('heading', { name: 'Alpha' })
  expect(document.title).toBe('(2) AgentHub')
  await waitFor(() => expect(hostCall).toHaveBeenCalledWith('HostService.SetAttentionCount', 2))

  fireEvent.keyDown(window, { key: 'k', ctrlKey: true })
  const jumpCommand = await screen.findByRole('option', { name: /Jump to next thread needing input/ })
  const findCommand = screen.getByRole('option', { name: /Find in conversation/ })

  fireEvent.click(findCommand)
  const search = await screen.findByLabelText('Search loaded turns')
  fireEvent.keyDown(search, { key: 'Escape' })
  expect(screen.queryByLabelText('Search loaded turns')).toBeNull()

  fireEvent.keyDown(window, { key: 'k', ctrlKey: true })
  fireEvent.click(await screen.findByRole('option', { name: /Jump to next thread needing input/ }))
  expect(jumpCommand).toBeTruthy()
  await screen.findByRole('heading', { name: 'Beta' })
  await waitFor(() => expect(snapSpy.mock.calls.some(call => call[0] === 't-beta')).toBe(true))
})

test('FilesPane filter clears with Escape, supports keyboard file navigation, and restores from its empty state', async () => {
  const allFiles = ['alpha.md', 'beta.md', 'gamma.md']
  vi.spyOn(api, 'listFiles').mockImplementation(async (_scope, _id, q = '') => ({
    files: allFiles.filter(file => file.includes(String(q))),
  }))
  vi.spyOn(api, 'filePreview').mockImplementation(async (_scope, _id, path) => ({
    path,
    kind: 'markdown',
    language: 'markdown',
    mime_type: 'text/markdown',
    size: 12,
    text: `# ${path}`,
  }))
  render(
    <Engine.Provider value={controls()}>
      <FilesPane thread={baseThread} project={project} seq={1}/>
    </Engine.Provider>,
  )

  const alpha = await screen.findByRole('button', { name: /alpha\.md/i })
  alpha.focus()
  fireEvent.keyDown(alpha, { key: 'ArrowDown' })
  const beta = screen.getByRole('button', { name: /beta\.md/i })
  expect(document.activeElement).toBe(beta)
  expect(beta.getAttribute('aria-current')).toBe('true')

  fireEvent.keyDown(beta, { key: 'End' })
  const gamma = screen.getByRole('button', { name: /gamma\.md/i })
  expect(document.activeElement).toBe(gamma)
  expect(gamma.getAttribute('aria-current')).toBe('true')

  const filter = screen.getByRole('textbox', { name: 'Filter workspace files' })
  fireEvent.change(filter, { target: { value: 'beta' } })
  await waitFor(() => expect(screen.queryByRole('button', { name: /alpha\.md/i })).toBeNull())
  expect(screen.getByRole('button', { name: /beta\.md/i })).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'Clear filter' }))
  expect((filter as HTMLInputElement).value).toBe('')
  expect(document.activeElement).toBe(filter)
  await waitFor(() => expect(screen.getByRole('button', { name: /alpha\.md/i })).toBeTruthy())

  fireEvent.change(filter, { target: { value: 'zzz' } })
  await waitFor(() => expect(screen.getByText('No files match “zzz”.')).toBeTruthy())
  const clears = screen.getAllByRole('button', { name: 'Clear filter' })
  expect(clears).toHaveLength(2)
  fireEvent.click(clears[1])
  await waitFor(() => expect(screen.getByRole('button', { name: /alpha\.md/i })).toBeTruthy())

  fireEvent.change(filter, { target: { value: 'gamma' } })
  await waitFor(() => expect(screen.queryByRole('button', { name: /alpha\.md/i })).toBeNull())
  fireEvent.keyDown(filter, { key: 'Escape' })
  expect((filter as HTMLInputElement).value).toBe('')
  expect(document.activeElement).toBe(filter)
  await waitFor(() => expect(screen.getByRole('button', { name: /alpha\.md/i })).toBeTruthy())
})

test('thread find caps collected matches and reports truncation', () => {
  const root = document.createElement('div')
  const article = document.createElement('article')
  article.dataset.turnId = 't-cap'
  const scope = document.createElement('div')
  scope.dataset.findText = ''
  article.appendChild(scope)
  root.appendChild(article)

  scope.textContent = 'a'.repeat(MAX_FIND_MATCHES)
  const exact = collectThreadFindMatches(root, 'a')
  expect(exact.matches).toHaveLength(MAX_FIND_MATCHES)
  expect(exact.truncated).toBe(false)

  scope.textContent = 'a'.repeat(MAX_FIND_MATCHES + 1)
  const capped = collectThreadFindMatches(root, 'a')
  expect(capped.matches).toHaveLength(MAX_FIND_MATCHES)
  expect(capped.truncated).toBe(true)
  expect(findOccurrences('a'.repeat(10), 'a', 3)).toHaveLength(3)
})

test('desktop launch opened folder selects the matched project latest active thread ahead of restored thread', async () => {
  const windowsProject: Project = {
    project_id: 'p-win',
    name: 'Win',
    workspace_root: 'C:\\Users\\Dev\\Project',
    state: 'active',
    vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main'] },
    created_at: 1,
    updated_at: 1,
  }
  const otherProject: Project = { ...project, project_id: 'p-other', name: 'Other', workspace_root: '/work/other' }
  const restoredThread: Thread = {
    ...baseThread,
    thread_id: 't-restored',
    project_id: 'p-other',
    title: 'Restored',
    workspace_path: '/work/other',
    updated_at: 9,
  }
  const openedThread: Thread = {
    ...baseThread,
    thread_id: 't-open',
    project_id: 'p-win',
    title: 'Opened',
    workspace_path: 'C:\\Users\\Dev\\Project',
    updated_at: 5,
  }
  const latestThread: Thread = { ...openedThread, thread_id: 't-latest', title: 'Latest opened', updated_at: 7 }
  const snap = (selected?: Thread): EngineSnapshot => ({
    seq: 1,
    projects: [otherProject, windowsProject],
    threads: [restoredThread, openedThread, latestThread],
    harnesses: [],
    check_templates: [],
    selected: selected ? makeDetail(selected) : undefined,
  })
  vi.stubGlobal('mygo', {
    call: vi.fn(async (method: string) => {
      if (method === 'HostService.Bootstrap') {
        return { base_url: 'http://127.0.0.1:8899', bearer_token: 'fixture', opened_folder: 'c:/users/dev/project/' }
      }
      if (method === 'HostService.RestoreWorkbench') return { page: 1, state: { thread_id: 't-restored', drafts: [] } }
      return undefined
    }),
  })
  const snapSpy = vi.spyOn(api, 'snapshot').mockImplementation(async (threadId?: string) => {
    if (threadId === 't-latest') return snap(latestThread)
    if (threadId === 't-restored') return snap(restoredThread)
    return snap(undefined)
  })
  vi.spyOn(api, 'liveDiff').mockResolvedValue({
    thread_id: latestThread.thread_id,
    summary: { files_changed: 0, added: 0, modified: 0, deleted: 0, additions: 0, deletions: 0 },
    files: [],
  })
  render(<App/>)
  await screen.findByRole('heading', { name: 'Latest opened' })
  expect(snapSpy.mock.calls.some(call => call[0] === 't-latest')).toBe(true)
})

test('desktop launch opened folder without active threads opens the matched project draft canvas', async () => {
  const windowsProject: Project = {
    project_id: 'p-win',
    name: 'Win',
    workspace_root: 'C:\\Users\\Dev\\Project',
    state: 'active',
    vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main'] },
    created_at: 1,
    updated_at: 1,
  }
  const otherProject: Project = { ...project, project_id: 'p-other', name: 'Other', workspace_root: '/work/other' }
  const restoredThread: Thread = {
    ...baseThread,
    thread_id: 't-restored',
    project_id: 'p-other',
    title: 'Restored',
    workspace_path: '/work/other',
    updated_at: 9,
  }
  const snap = (selected?: Thread): EngineSnapshot => ({
    seq: 1,
    projects: [otherProject, windowsProject],
    threads: [restoredThread],
    harnesses: [],
    check_templates: [],
    selected: selected ? makeDetail(selected) : undefined,
  })
  vi.stubGlobal('mygo', {
    call: vi.fn(async (method: string) => {
      if (method === 'HostService.Bootstrap') {
        return { base_url: 'http://127.0.0.1:8899', bearer_token: 'fixture', opened_folder: 'C:\\Users\\Dev\\Project\\' }
      }
      if (method === 'HostService.RestoreWorkbench') return { page: 1, state: { thread_id: 't-restored', drafts: [] } }
      return undefined
    }),
  })
  const snapSpy = vi.spyOn(api, 'snapshot').mockImplementation(async (threadId?: string) => {
    if (threadId === 't-restored') return snap(restoredThread)
    return snap(undefined)
  })
  render(<App/>)
  await screen.findByRole('heading', { name: 'Start a thread' })
  expect(screen.queryByRole('heading', { name: 'Restored' })).toBeNull()
  expect(snapSpy.mock.calls.some(call => call[0] === 't-restored')).toBe(false)
})
