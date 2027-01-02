import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { Palette, type Command } from '@/features/shell/Dialogs'
import {
  clampPaletteIndex, highlightQuerySegments, rankPaletteItems, stepPaletteIndex, tokenizeQuery,
} from '@/features/shell/paletteSearch'
import type { HistorySearchMatch } from '@/types/protocol'

afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

test('palette search tokenizes, ranks by label before metadata, and highlights matches', () => {
  expect(tokenizeQuery('  open   folder ')).toEqual(['open', 'folder'])
  const items = [
    { id: 'general', label: 'Open folder', description: 'Register a workspace', keywords: ['project'] },
    { id: 'folder-in-desc', label: 'Settings', description: 'Open folder behavior' },
    { id: 'unrelated', label: 'Toggle theme' },
  ]
  expect(rankPaletteItems(items, 'open folder').map(item => item.id)).toEqual(['general', 'folder-in-desc'])
  expect(rankPaletteItems(items, 'project').map(item => item.id)).toEqual(['general'])
  expect(rankPaletteItems(items, 'theme').map(item => item.id)).toEqual(['unrelated'])
  expect(rankPaletteItems(items, '').map(item => item.id)).toEqual(['general', 'folder-in-desc', 'unrelated'])

  expect(highlightQuerySegments('Open folder', 'open')).toEqual([
    { text: 'Open', match: true },
    { text: ' folder', match: false },
  ])
  expect(highlightQuerySegments('Toggle theme', '')).toEqual([{ text: 'Toggle theme', match: false }])
  expect(stepPaletteIndex(0, 3, -1)).toBe(2)
  expect(stepPaletteIndex(2, 3, 1)).toBe(0)
  expect(clampPaletteIndex(9, 3)).toBe(2)
  expect(clampPaletteIndex(-1, 0)).toBe(0)
})

test('Palette filters by description and keywords, highlights terms, and exposes combobox semantics', () => {
  const openFolder = vi.fn()
  const findInThread = vi.fn()
  const switchThread = vi.fn()
  const commands: Command[] = [
    {
      id: 'open-folder',
      label: 'Open folder',
      description: 'Register a local folder as a project',
      keywords: ['workspace'],
      group: 'actions',
      run: openFolder,
    },
    {
      id: 'find',
      label: 'Find in conversation',
      description: 'Search loaded turns in this thread',
      keywords: ['find'],
      group: 'actions',
      run: findInThread,
    },
    { id: 'thread-audit', label: 'Switch to Audit', keywords: ['Audit'], group: 'threads', run: switchThread },
  ]
  const { container } = render(<Palette commands={commands}/>)
  const input = screen.getByRole('combobox', { name: 'Search commands' })
  expect(input.getAttribute('aria-expanded')).toBe('true')
  expect(screen.getByRole('listbox', { name: 'Command palette' })).toBeTruthy()
  expect(screen.getAllByRole('option')).toHaveLength(3)
  expect(screen.getByText('Commands')).toBeTruthy()
  expect(screen.getByText('Threads')).toBeTruthy()
  expect(screen.getByText('3 results')).toBeTruthy()
  expect(input.getAttribute('aria-activedescendant')).toBe(screen.getAllByRole('option')[0].id)

  fireEvent.change(input, { target: { value: 'project' } })
  expect(screen.getAllByRole('option')).toHaveLength(1)
  expect(screen.getByText('1 result')).toBeTruthy()
  expect(container.querySelector('mark')?.textContent).toBe('project')
  expect(screen.getAllByRole('option')[0].textContent).toContain('Register a local folder as a project')

  fireEvent.change(input, { target: { value: 'workspace' } })
  expect(screen.getAllByRole('option')).toHaveLength(1)
  expect(screen.getAllByRole('option')[0].textContent).toContain('Open folder')

  fireEvent.change(input, { target: { value: 'zzz-absent' } })
  expect(screen.queryAllByRole('option')).toHaveLength(0)
  expect(screen.getByText('No matching commands.')).toBeTruthy()
  expect(screen.getByText('Try another keyword or clear the search.')).toBeTruthy()
  expect(input.hasAttribute('aria-activedescendant')).toBe(false)

  fireEvent.change(input, { target: { value: 'loaded' } })
  expect(screen.getAllByRole('option')).toHaveLength(1)
  expect(screen.getAllByRole('option')[0].textContent).toContain('Find in conversation')
})

test('Palette navigation clamps after filtering so Enter always activates the visible row', () => {
  const first = vi.fn()
  const second = vi.fn()
  const third = vi.fn()
  const commands: Command[] = [
    { id: 'first', label: 'Alpha command', run: first },
    { id: 'second', label: 'Beta command', description: 'Special keyword', run: second },
    { id: 'third', label: 'Gamma command', run: third },
  ]
  render(<Palette commands={commands}/>)
  const input = screen.getByRole('combobox', { name: 'Search commands' })
  const options = () => screen.getAllByRole('option')

  fireEvent.keyDown(input, { key: 'End' })
  expect(options()[2].getAttribute('aria-selected')).toBe('true')
  fireEvent.keyDown(input, { key: 'Home' })
  expect(options()[0].getAttribute('aria-selected')).toBe('true')
  fireEvent.keyDown(input, { key: 'ArrowUp' })
  expect(options()[2].getAttribute('aria-selected')).toBe('true')
  fireEvent.keyDown(input, { key: 'ArrowDown' })
  expect(options()[0].getAttribute('aria-selected')).toBe('true')

  // Move to the last row, then narrow the list to one hidden row: Enter must run the visible match.
  fireEvent.keyDown(input, { key: 'ArrowUp' })
  expect(options()[2].getAttribute('aria-selected')).toBe('true')
  fireEvent.change(input, { target: { value: 'special' } })
  expect(options()).toHaveLength(1)
  expect(options()[0].textContent).toContain('Beta command')
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(second).toHaveBeenCalledTimes(1)
  expect(first).not.toHaveBeenCalled()
  expect(third).not.toHaveBeenCalled()
})

test('Palette keyboard navigation and activation follow grouped visual order', () => {
  const first = vi.fn()
  const second = vi.fn()
  const threadFirst = vi.fn()
  const threadSecond = vi.fn()
  const commands: Command[] = [
    { id: 'a1', label: 'Alpha action', group: 'actions', run: first },
    { id: 't1', label: 'Thread one', group: 'threads', run: threadFirst },
    { id: 'a2', label: 'Beta action', group: 'actions', run: second },
    { id: 't2', label: 'Thread two', group: 'threads', run: threadSecond },
  ]
  const scroll = vi.fn()
  const descriptor = Object.getOwnPropertyDescriptor(Element.prototype, 'scrollIntoView')
  Object.defineProperty(Element.prototype, 'scrollIntoView', { configurable: true, value: scroll })
  try {
    render(<Palette commands={commands}/>)
    const input = screen.getByRole('combobox', { name: 'Search commands' })
    const options = () => screen.getAllByRole('option')
    expect(options()[0].textContent).toContain('Alpha action')
    expect(options()[1].textContent).toContain('Beta action')
    expect(options()[2].textContent).toContain('Thread one')
    expect(options()[3].textContent).toContain('Thread two')
    expect(input.getAttribute('aria-activedescendant')).toBe(options()[0].id)

    fireEvent.keyDown(input, { key: 'ArrowDown' })
    expect(options()[1].getAttribute('aria-selected')).toBe('true')
    expect(input.getAttribute('aria-activedescendant')).toBe(options()[1].id)
    expect(scroll).toHaveBeenLastCalledWith({ block: 'nearest' })

    fireEvent.keyDown(input, { key: 'Enter' })
    expect(second).toHaveBeenCalledTimes(1)
    expect(threadFirst).not.toHaveBeenCalled()
    expect(first).not.toHaveBeenCalled()
    expect(threadSecond).not.toHaveBeenCalled()

    fireEvent.keyDown(input, { key: 'ArrowUp' })
    fireEvent.keyDown(input, { key: 'ArrowUp' })
    expect(options()[3].getAttribute('aria-selected')).toBe('true')
    expect(input.getAttribute('aria-activedescendant')).toBe(options()[3].id)
    expect(scroll).toHaveBeenLastCalledWith({ block: 'nearest' })
  } finally {
    if (descriptor) Object.defineProperty(Element.prototype, 'scrollIntoView', descriptor)
    else Reflect.deleteProperty(Element.prototype, 'scrollIntoView')
  }
})

test('Palette debounces history search, displays Messages with highlighted snippet, and selects on Enter or click', async () => {
  vi.useFakeTimers()
  const onSelect = vi.fn()
  const match1: HistorySearchMatch = {
    thread_id: 't-rollback',
    project_id: 'p1',
    thread_title: 'Deploy incident',
    run_id: 'r1',
    attempt: 2,
    matched_in: 'message',
    snippet: 'Triggered rollback after canary failed',
    updated_at: 200,
  }
  const match2: HistorySearchMatch = {
    thread_id: 't-untitled',
    project_id: 'p2',
    thread_title: '',
    run_id: 'r2',
    attempt: 1,
    matched_in: 'instruction',
    snippet: 'Check rollback script flags',
    updated_at: 150,
  }
  const searchHistory = vi.fn(async (_q: string, _signal: AbortSignal) => [match1, match2])
  const commands: Command[] = [
    { id: 'open-folder', label: 'Open folder', group: 'actions', run: vi.fn() },
  ]

  const { container } = render(
    <Palette
      commands={commands}
      searchHistory={searchHistory}
      onSelectHistoryMatch={onSelect}
      projectNames={{ p1: 'AlphaRepo' }}
    />,
  )
  const input = screen.getByRole('combobox', { name: 'Search commands' })

  fireEvent.change(input, { target: { value: 'rollback' } })
  expect(searchHistory).not.toHaveBeenCalled()

  await act(async () => {
    await vi.advanceTimersByTimeAsync(180)
  })

  expect(searchHistory).toHaveBeenCalledTimes(1)
  expect(searchHistory).toHaveBeenCalledWith('rollback', expect.any(AbortSignal))
  expect(screen.getByText('Messages')).toBeTruthy()
  const options = screen.getAllByRole('option')
  expect(options).toHaveLength(2)
  expect(options[0].textContent).toContain('Deploy incident')
  expect(options[0].textContent).toContain('AlphaRepo')
  expect(options[0].textContent).toContain('Triggered rollback after canary failed')
  expect(options[1].textContent).toContain('Untitled thread')
  expect(Array.from(container.querySelectorAll('mark')).map(el => el.textContent)).toEqual(['rollback', 'rollback'])

  fireEvent.keyDown(input, { key: 'Enter' })
  expect(onSelect).toHaveBeenNthCalledWith(1, match1)

  fireEvent.click(options[1])
  expect(onSelect).toHaveBeenNthCalledWith(2, match2)
})

test('Palette deduplicates title matches already in local Threads while keeping content matches', async () => {
  vi.useFakeTimers()
  const switchThread = vi.fn()
  const onSelect = vi.fn()
  const commands: Command[] = [
    { id: 'thread.t1', label: 'Switch to Billing sync', keywords: ['Billing sync'], group: 'threads', run: switchThread },
  ]
  const matches: HistorySearchMatch[] = [
    {
      thread_id: 't1',
      project_id: 'p1',
      thread_title: 'Billing sync',
      matched_in: 'title',
      snippet: 'Billing sync',
      updated_at: 300,
    },
    {
      thread_id: 't1',
      project_id: 'p1',
      thread_title: 'Billing sync',
      run_id: 'r1',
      attempt: 1,
      matched_in: 'message',
      snippet: 'Fixed billing webhook retry',
      updated_at: 301,
    },
    {
      thread_id: 't2',
      project_id: 'p1',
      thread_title: 'Billing archive',
      matched_in: 'title',
      snippet: 'Billing archive',
      updated_at: 100,
    },
  ]
  const searchHistory = vi.fn(async () => matches)

  render(<Palette commands={commands} searchHistory={searchHistory} onSelectHistoryMatch={onSelect}/>)
  const input = screen.getByRole('combobox', { name: 'Search commands' })
  fireEvent.change(input, { target: { value: 'billing' } })

  await act(async () => {
    await vi.advanceTimersByTimeAsync(180)
  })

  expect(screen.getByText('Threads')).toBeTruthy()
  expect(screen.getByText('Messages')).toBeTruthy()
  const options = screen.getAllByRole('option')
  expect(options).toHaveLength(3)
  expect(options[0].textContent).toContain('Switch to Billing sync')
  expect(options[1].textContent).toContain('Fixed billing webhook retry')
  expect(options[2].textContent).toContain('Billing archive')
})

test('Palette aborts stale in-flight history search on query change and clears results below 2 chars', async () => {
  vi.useFakeTimers()
  const pending: Array<{
    query: string
    signal: AbortSignal
    resolve: (matches: HistorySearchMatch[]) => void
  }> = []
  const searchHistory = vi.fn(
    (query: string, signal: AbortSignal) =>
      new Promise<HistorySearchMatch[]>(resolve => {
        pending.push({ query, signal, resolve })
      }),
  )

  render(<Palette commands={[]} searchHistory={searchHistory} onSelectHistoryMatch={vi.fn()}/>)
  const input = screen.getByRole('combobox', { name: 'Search commands' })

  fireEvent.change(input, { target: { value: 'alpha' } })
  await act(async () => {
    await vi.advanceTimersByTimeAsync(180)
  })
  expect(pending).toHaveLength(1)
  expect(pending[0].signal.aborted).toBe(false)

  fireEvent.change(input, { target: { value: 'beta' } })
  expect(pending[0].signal.aborted).toBe(true)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(180)
  })
  expect(pending).toHaveLength(2)
  expect(pending[1].query).toBe('beta')
  expect(pending[1].signal.aborted).toBe(false)

  await act(async () => {
    pending[1].resolve([
      {
        thread_id: 't-beta',
        project_id: 'p1',
        thread_title: 'Beta thread',
        matched_in: 'message',
        snippet: 'Beta snippet hit',
        updated_at: 400,
      },
    ])
    pending[0].resolve([
      {
        thread_id: 't-alpha',
        project_id: 'p1',
        thread_title: 'Alpha stale',
        matched_in: 'message',
        snippet: 'Alpha stale snippet',
        updated_at: 300,
      },
    ])
  })

  expect(screen.getAllByRole('option')).toHaveLength(1)
  expect(screen.getAllByRole('option')[0].textContent).toContain('Beta snippet hit')

  fireEvent.change(input, { target: { value: 'b' } })
  expect(screen.queryByText('Messages')).toBeNull()
  expect(screen.queryAllByRole('option')).toHaveLength(0)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(200)
  })
  expect(searchHistory).toHaveBeenCalledTimes(2)
})

test('Palette degrades gracefully when searchHistory rejects while keeping local commands working', async () => {
  vi.useFakeTimers()
  const openFolder = vi.fn()
  const searchHistory = vi.fn(async () => {
    throw new Error('network down')
  })
  const commands: Command[] = [
    { id: 'open-folder', label: 'Open folder', group: 'actions', run: openFolder },
  ]

  render(<Palette commands={commands} searchHistory={searchHistory} onSelectHistoryMatch={vi.fn()}/>)
  const input = screen.getByRole('combobox', { name: 'Search commands' })
  fireEvent.change(input, { target: { value: 'folder' } })

  await act(async () => {
    await vi.advanceTimersByTimeAsync(180)
  })

  expect(searchHistory).toHaveBeenCalledTimes(1)
  expect(screen.queryByText('Messages')).toBeNull()
  expect(screen.getAllByRole('option')).toHaveLength(1)
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(openFolder).toHaveBeenCalledTimes(1)
})
