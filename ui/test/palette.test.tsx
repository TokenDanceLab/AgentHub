import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { Palette, type Command } from '@/features/shell/Dialogs'
import {
  clampPaletteIndex, highlightQuerySegments, rankPaletteItems, stepPaletteIndex, tokenizeQuery,
} from '@/features/shell/paletteSearch'

afterEach(cleanup)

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
