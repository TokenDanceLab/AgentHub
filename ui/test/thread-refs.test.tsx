import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { useRef } from 'react'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { PromptDrafts, usePromptDraft } from '@/components/ai-elements/PromptDrafts'
import { PromptInput } from '@/components/ai-elements/PromptInput'
import {
  addContextRef, addContextRefs, applyThreadMention, contextRefKey, detectThreadTrigger, filterThreads, removeContextRef,
} from '@/components/ai-elements/composerTriggers'
import { boundExcerpt, excerptFromRunOutput, ExecutionPane } from '@/features/run/ExecutionPane'
import { api } from '@/lib/api'
import { createEngineClient } from '@/runtime/client'
import type { ContextRef, Run, RuntimeMode, Thread, ThreadDetail } from '@/types/protocol'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function threadFixture(partial: Partial<Thread> & { thread_id: string }): Thread {
  return {
    project_id: 'p1',
    title: partial.thread_id,
    env_mode: 'local',
    runtime_mode: 'auto_edit',
    workspace_path: '/tmp/workspace',
    state: 'active',
    created_at: 1,
    updated_at: 1,
    ...partial,
  }
}

const currentThread = threadFixture({ thread_id: 't-cur', title: 'Current thread', updated_at: 10 })
const sidebarThread = threadFixture({ thread_id: 't-side', title: 'Sidebar refactor', updated_at: 30 })
const authThread = threadFixture({ thread_id: 't-auth', title: 'Auth migration', updated_at: 20 })
const archivedThread = threadFixture({ thread_id: 't-old', title: 'Archived sidebar', state: 'archived', updated_at: 99 })

describe('thread mention grammar', () => {
  test('detects #thread after start of line or whitespace and ignores mid-word hashes', () => {
    expect(detectThreadTrigger('#', 1)).toEqual({ start: 0, query: '' })
    expect(detectThreadTrigger('compare #side', 13)).toEqual({ start: 8, query: 'side' })
    expect(detectThreadTrigger('a #b c', 4)).toEqual({ start: 2, query: 'b' })
    expect(detectThreadTrigger('foo#bar', 7)).toBeNull()
    expect(detectThreadTrigger('#a#b', 4)).toBeNull()
    expect(detectThreadTrigger('plain text', 10)).toBeNull()
  })

  test('removes the raw token cleanly without leaving doubled whitespace', () => {
    expect(applyThreadMention('compare #side options', 8, 13)).toEqual({ text: 'compare options', cursor: 8 })
    expect(applyThreadMention('#side', 0, 5)).toEqual({ text: '', cursor: 0 })
    expect(applyThreadMention('#side check', 0, 5)).toEqual({ text: 'check', cursor: 0 })
  })

  test('filters same-project threads by title, excludes current and archived, newest first', () => {
    const threads = [archivedThread, authThread, currentThread, sidebarThread]
    expect(filterThreads(threads, '', 't-cur').map(t => t.thread_id)).toEqual(['t-side', 't-auth'])
    expect(filterThreads(threads, 'SIDE', 't-cur').map(t => t.thread_id)).toEqual(['t-side'])
    expect(filterThreads(threads, 'missing', 't-cur')).toEqual([])
  })

  test('deduplicates context refs by kind, thread and run', () => {
    const ref: ContextRef = { kind: 'thread', thread_id: 't-side', title: 'Sidebar refactor' }
    const once = addContextRef(undefined, ref)
    const twice = addContextRef(once, { ...ref, title: 'Renamed' })
    expect(twice).toBe(once)
    expect(once).toHaveLength(1)
    expect(contextRefKey(ref)).toBe('thread:t-side:')
    expect(removeContextRef(once, contextRefKey(ref))).toEqual([])
    const four = ['a', 'b', 'c', 'd'].reduce<ContextRef[]>((list, id) => addContextRef(list, { kind: 'thread', thread_id: id }), [])
    expect(addContextRef(four, { kind: 'thread', thread_id: 'e' })).toBe(four)
  })

  test('addContextRefs merges many refs deduplicated and capped without mutating the existing list', () => {
    const existing: ContextRef[] = [{ kind: 'thread', thread_id: 't-old', title: 'Old' }]
    const incoming: ContextRef[] = [
      { kind: 'thread', thread_id: 't-a', title: 'A' },
      { kind: 'thread', thread_id: 't-a', title: 'A duplicate' },
      { kind: 'thread', thread_id: 't-b', title: 'B' },
      { kind: 'thread', thread_id: 't-c', title: 'C' },
      { kind: 'thread', thread_id: 't-d', title: 'D' },
      { kind: 'thread', thread_id: 't-old', title: 'Old refreshed', excerpt: 'refreshed' },
    ]
    const merged = addContextRefs(existing, incoming)
    expect(merged).toHaveLength(4)
    expect(merged!.map(ref => ref.thread_id)).toEqual(['t-old', 't-a', 't-b', 't-c'])
    expect(merged![0].excerpt).toBe('refreshed')
    expect(existing).toEqual([{ kind: 'thread', thread_id: 't-old', title: 'Old' }])
    expect(addContextRefs(existing, [])).toBe(existing)
    expect(addContextRefs(undefined, [])).toBeUndefined()
    expect(addContextRefs(undefined, incoming)!.map(ref => ref.thread_id)).toEqual(['t-a', 't-b', 't-c', 't-d'])
  })
})

describe('thread context wire contract', () => {
  test('startRun and enqueueTurn forward context_refs only when present', async () => {
    const client = createEngineClient(() => ({ baseURL: 'http://127.0.0.1:4321', bearerToken: 'local-test' }))
    const fetchMock = vi.fn().mockImplementation(async () => Response.json({ run_id: 'r1' }))
    vi.stubGlobal('fetch', fetchMock)
    const refs: ContextRef[] = [
      { kind: 'thread', thread_id: 't-side', title: 'Sidebar refactor' },
      { kind: 'turn', thread_id: 't-auth', run_id: 'r9', title: 'Auth migration', excerpt: 'Plan step one' },
    ]

    await client.startRun('t/1', 'claude-acp', 'do it', false, 'auto_edit', { context_refs: refs })
    let [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/runs')
    expect(init.method).toBe('POST')
    expect(JSON.parse(init.body).context_refs).toEqual(refs)

    await client.enqueueTurn('t/1', 'claude-acp', 'later', true, 'auto_edit', { context_refs: refs })
    ;[url, init] = fetchMock.mock.calls[1]
    expect(url).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/queue')
    expect(JSON.parse(init.body).context_refs).toEqual(refs)

    await client.startRun('t/1', 'claude-acp', 'plain', false)
    init = fetchMock.mock.calls[2][1]
    expect(JSON.parse(init.body)).not.toHaveProperty('context_refs')
  })

  test('getThreadTranscript reads paginated transcript with default and explicit bounds', async () => {
    const client = createEngineClient(() => ({ baseURL: 'http://127.0.0.1:4321', bearerToken: 'local-test' }))
    const transcript = {
      thread_id: 't/1',
      total_runs: 2,
      has_more: false,
      oldest_attempt: 1,
      turns: [
        { run: { run_id: 'r1' }, items: [], truncated: false },
        { run: { run_id: 'r2' }, items: [], truncated: false },
      ],
    }
    const fetchMock = vi.fn().mockImplementation(async () => Response.json(transcript))
    vi.stubGlobal('fetch', fetchMock)

    await expect(client.getThreadTranscript('t/1')).resolves.toEqual(transcript)
    expect(fetchMock.mock.calls[0][0]).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/transcript?limit=20&before_attempt=0')
    expect(fetchMock.mock.calls[0][1].method).toBeUndefined()

    await client.getThreadTranscript('t/1', { beforeAttempt: 5, limit: 10 })
    expect(fetchMock.mock.calls[1][0]).toBe('http://127.0.0.1:4321/api/v1/threads/t%2F1/transcript?limit=10&before_attempt=5')
  })
})

function ThreadComposer({
  threads,
  start,
}: {
  threads: Thread[]
  start: (
    harness: string,
    instruction: string,
    resume: boolean,
    mode: RuntimeMode,
    options?: { model?: string; reasoningEffort?: string; contextRefs?: ContextRef[] },
  ) => Promise<boolean>
}) {
  const prompt = usePromptDraft('t-cur')
  const inputRef = useRef<HTMLTextAreaElement>(null)
  return (
    <PromptInput
      prompt={prompt}
      inputRef={inputRef}
      harnesses={[{ id: 'claude-acp', display_name: 'Claude Code', capabilities: { interactive_permissions: true, session_resume: true } }]}
      defaultHarnessId="claude-acp"
      runtimeMode="auto_edit"
      history={[]}
      threads={threads}
      currentThreadId="t-cur"
      canStart={true}
      canCancel={false}
      start={(harness, instruction, resume, mode, options) => start(harness, instruction, resume, mode, options)}
      cancel={() => {}}
    />
  )
}

describe('PromptInput #thread menu', () => {
  test('lists project threads by recency, supports keyboard selection, attaches a removable chip and sends context_refs', async () => {
    const start = vi.fn(async () => true)
    render(
      <PromptDrafts>
        <ThreadComposer threads={[archivedThread, authThread, currentThread, sidebarThread]} start={start}/>
      </PromptDrafts>,
    )
    const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement

    fireEvent.change(textarea, { target: { value: '#', selectionStart: 1 } })
    const menu = screen.getByRole('listbox', { name: 'Reference a thread' })
    const options = within(menu).getAllByRole('option')
    expect(options.map(option => option.textContent)).toEqual([
      expect.stringContaining('Sidebar refactor'),
      expect.stringContaining('Auth migration'),
    ])
    expect(within(menu).queryByText(/Current thread/)).toBeNull()
    expect(within(menu).queryByText(/Archived sidebar/)).toBeNull()

    expect(options[0].getAttribute('aria-selected')).toBe('true')
    fireEvent.keyDown(textarea, { key: 'ArrowDown' })
    expect(options[1].getAttribute('aria-selected')).toBe('true')
    fireEvent.keyDown(textarea, { key: 'Escape' })
    expect(screen.queryByRole('listbox', { name: 'Reference a thread' })).toBeNull()

    fireEvent.change(textarea, { target: { value: 'compare #side', selectionStart: 13 } })
    expect(screen.getByRole('listbox', { name: 'Reference a thread' })).toBeTruthy()
    fireEvent.keyDown(textarea, { key: 'Enter' })
    expect(screen.queryByRole('listbox', { name: 'Reference a thread' })).toBeNull()
    expect(textarea.value).toBe('compare ')
    const chips = screen.getByLabelText('Referenced threads')
    expect(within(chips).getByText('Sidebar refactor')).toBeTruthy()
    expect(within(chips).getByRole('button', { name: 'Remove Sidebar refactor' })).toBeTruthy()

    // Picking the same thread again does not duplicate the chip.
    fireEvent.change(textarea, { target: { value: 'compare #side', selectionStart: 13 } })
    fireEvent.keyDown(textarea, { key: 'Enter' })
    expect(within(screen.getByLabelText('Referenced threads')).getAllByText('Sidebar refactor')).toHaveLength(1)

    fireEvent.change(textarea, { target: { value: 'compare notes', selectionStart: 13 } })
    fireEvent.keyDown(textarea, { key: 'Enter' })
    await waitFor(() => expect(start).toHaveBeenCalledTimes(1))
    const call = start.mock.calls[0] as unknown[]
    expect(call[1]).toBe('compare notes')
    expect((call[4] as { contextRefs?: ContextRef[] }).contextRefs).toEqual([
      { kind: 'thread', thread_id: 't-side', title: 'Sidebar refactor' },
    ])
    await waitFor(() => expect(screen.queryByLabelText('Referenced threads')).toBeNull())
    expect(textarea.value).toBe('')
  })

  test('chips can be detached before sending', () => {
    const start = vi.fn(async () => true)
    render(
      <PromptDrafts>
        <ThreadComposer threads={[sidebarThread]} start={start}/>
      </PromptDrafts>,
    )
    const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement
    fireEvent.change(textarea, { target: { value: '#', selectionStart: 1 } })
    fireEvent.keyDown(textarea, { key: 'Enter' })
    expect(screen.getByLabelText('Referenced threads')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Remove Sidebar refactor' }))
    expect(screen.queryByLabelText('Referenced threads')).toBeNull()
  })
})

function DraftProbe({ threadId }: { threadId: string }) {
  const { draft } = usePromptDraft(threadId)
  return (
    <pre data-testid="draft-probe">
      {JSON.stringify({ text: draft.text, contextRefs: draft.contextRefs ?? [] })}
    </pre>
  )
}

const completedRun: Run = {
  run_id: 'r1',
  thread_id: 't-cur',
  attempt: 1,
  kind: 'agent',
  harness_id: 'claude-acp',
  instruction: 'summarize the sidebar work',
  state: 'completed',
  resource_state: 'quiescent',
  created_at: 1000,
  finished_at: 2000,
}

const currentDetail: ThreadDetail = {
  thread: currentThread,
  runs: [completedRun],
  queue: [],
  interactions: [],
  revisions: [],
  checks: [],
  decisions: [],
  deliveries: [],
  allowed_actions: ['start_run'],
  blockers: [],
}

const harnesses = [
  { id: 'claude-acp', display_name: 'Claude Code (ACP)', capabilities: { interactive_permissions: true, session_resume: true } },
]

describe('Send to thread action', () => {
  test('captures a bounded assistant reply excerpt and prefills the target thread draft', async () => {
    const longReply = 'Plan: ' + 'step '.repeat(200)
    vi.spyOn(api, 'output').mockResolvedValue({
      run_id: 'r1',
      content: '',
      items: [{ item_id: 'i1', kind: 'message', text: longReply }],
      truncated: false,
    })
    const onSendToThread = vi.fn()
    render(
      <PromptDrafts>
        <ExecutionPane
          detail={currentDetail}
          threads={[currentThread, sidebarThread, authThread, archivedThread]}
          onSendToThread={onSendToThread}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={() => {}}
          onError={() => {}}
        />
        <DraftProbe threadId="t-auth"/>
      </PromptDrafts>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Send to thread…' }))
    const search = screen.getByLabelText('Find a thread…')
    const list = screen.getByRole('listbox', { name: 'Send to thread…' })
    expect(within(list).getAllByRole('option').map(option => option.textContent)).toEqual([
      expect.stringContaining('Sidebar refactor'),
      expect.stringContaining('Auth migration'),
    ])
    expect(within(list).queryByText(/Current thread/)).toBeNull()
    expect(within(list).queryByText(/Archived sidebar/)).toBeNull()

    fireEvent.change(search, { target: { value: 'auth' } })
    expect(within(list).getAllByRole('option')).toHaveLength(1)
    fireEvent.click(within(list).getByRole('option', { name: /Auth migration/ }))

    await waitFor(() => expect(onSendToThread).toHaveBeenCalledWith('t-auth'))
    const probe = JSON.parse(screen.getByTestId('draft-probe').textContent ?? '{}')
    expect(probe.text).toBe('')
    expect(probe.contextRefs).toHaveLength(1)
    expect(probe.contextRefs[0]).toEqual({
      kind: 'turn',
      thread_id: 't-cur',
      run_id: 'r1',
      title: 'Current thread',
      excerpt: boundExcerpt(longReply),
    })
    expect(probe.contextRefs[0].excerpt.length).toBeLessThanOrEqual(601)
    expect(probe.contextRefs[0].excerpt.endsWith('…')).toBe(true)
  })

  test('prefers a text selection inside the turn over the reply excerpt', async () => {
    const outputSpy = vi.spyOn(api, 'output').mockResolvedValue({
      run_id: 'r1',
      content: 'full assistant reply',
      items: [{ item_id: 'i1', kind: 'message', text: 'full assistant reply' }],
      truncated: false,
    })
    const onSendToThread = vi.fn()
    render(
      <PromptDrafts>
        <ExecutionPane
          detail={currentDetail}
          threads={[currentThread, sidebarThread]}
          onSendToThread={onSendToThread}
          harnesses={harnesses}
          defaultHarnessId="claude-acp"
          online={true}
          desktop={true}
          liveDelta={null}
          onChanged={() => {}}
          onError={() => {}}
        />
        <DraftProbe threadId="t-side"/>
      </PromptDrafts>,
    )
    await waitFor(() => expect(outputSpy).toHaveBeenCalled())

    const turnEl = document.getElementById('turn-r1')
    expect(turnEl).toBeTruthy()
    const walker = document.createTreeWalker(turnEl!, NodeFilter.SHOW_TEXT)
    let target: Text | null = null
    while (walker.nextNode()) {
      const node = walker.currentNode as Text
      if ((node.textContent ?? '').includes('summarize the sidebar work')) {
        target = node
        break
      }
    }
    expect(target).toBeTruthy()
    const start = target!.textContent!.indexOf('summarize')
    const range = document.createRange()
    range.setStart(target!, start)
    range.setEnd(target!, start + 'summarize the sidebar'.length)
    const selection = window.getSelection()!
    selection.removeAllRanges()
    selection.addRange(range)

    const trigger = screen.getByRole('button', { name: 'Send to thread…' })
    fireEvent.mouseDown(trigger)
    fireEvent.click(trigger)
    const option = await screen.findByRole('option', { name: /Sidebar refactor/ })
    fireEvent.click(option)

    await waitFor(() => expect(onSendToThread).toHaveBeenCalledWith('t-side'))
    const probe = JSON.parse(screen.getByTestId('draft-probe').textContent ?? '{}')
    expect(probe.contextRefs[0]).toEqual({
      kind: 'turn',
      thread_id: 't-cur',
      run_id: 'r1',
      title: 'Current thread',
      excerpt: 'summarize the sidebar',
    })
    expect(outputSpy).toHaveBeenCalledTimes(1)
  })

  test('excerpt helpers keep message text and fall back to filtered legacy output', () => {
    expect(excerptFromRunOutput({
      run_id: 'r1',
      content: 'ignored',
      items: [
        { item_id: 'a', kind: 'message', text: 'first' },
        { item_id: 'b', kind: 'tool', title: 'read' },
        { item_id: 'c', kind: 'message', text: 'second' },
      ],
      truncated: false,
    })).toBe('first\n\nsecond')
    expect(excerptFromRunOutput({
      run_id: 'r2',
      content: '[thinking] hmm\n[tool_call] read a\nfinal answer',
      truncated: false,
    })).toBe('final answer')
    expect(boundExcerpt('  short  ')).toBe('short')
  })
})
