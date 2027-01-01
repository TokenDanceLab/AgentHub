// Pure in-thread find helpers plus DOM range collection and CSS Custom Highlight
// registration, kept out of the pane component so matching and stepping stay testable.

import { escapeRegExp } from '@/lib/utils'

export const THREAD_FIND_HIGHLIGHT = 'ah-thread-find'
export const THREAD_FIND_ACTIVE_HIGHLIGHT = 'ah-thread-find-active'
export const THREAD_FIND_QUERY_LIMIT = 200
export const MAX_FIND_MATCHES = 1000

export type FindOccurrence = { start: number; length: number }
export type ThreadFindMatch = { turnId: string; range: Range }
export type ThreadFindCollection = { matches: ThreadFindMatch[]; truncated: boolean }

type HighlightRegistry = {
  set(name: string, highlight: unknown): void
  delete(name: string): void
}

type HighlightCtor = new (...ranges: Range[]) => { priority?: number }

export function clampFindIndex(index: number, total: number): number {
  if (total <= 0 || !Number.isFinite(index) || index < 0) return 0
  return Math.min(Math.trunc(index), total - 1)
}

export function stepFindIndex(index: number, total: number, delta: number): number {
  if (total <= 0) return 0
  const clamped = clampFindIndex(index, total)
  return (((clamped + delta) % total) + total) % total
}

export function findOccurrences(
  haystack: string,
  query: string,
  limit: number = Number.POSITIVE_INFINITY,
): FindOccurrence[] {
  const needle = query.trim()
  if (!needle || !haystack) return []
  const max = Number.isFinite(limit) ? Math.max(0, Math.trunc(limit)) : Number.POSITIVE_INFINITY
  if (max <= 0) return []
  let pattern: RegExp
  try {
    pattern = new RegExp(escapeRegExp(needle), 'giu')
  } catch {
    pattern = new RegExp(escapeRegExp(needle), 'gi')
  }
  const occurrences: FindOccurrence[] = []
  let match: RegExpExecArray | null
  while ((match = pattern.exec(haystack)) !== null) {
    if (match[0].length === 0) {
      pattern.lastIndex += 1
      continue
    }
    occurrences.push({ start: match.index, length: match[0].length })
    if (occurrences.length >= max) break
  }
  return occurrences
}

export function sameFindMatches(previous: ThreadFindMatch[], next: ThreadFindMatch[]): boolean {
  if (previous.length !== next.length) return false
  for (let i = 0; i < previous.length; i++) {
    const a = previous[i]
    const b = next[i]
    if (
      a.turnId !== b.turnId ||
      a.range.startContainer !== b.range.startContainer ||
      a.range.startOffset !== b.range.startOffset ||
      a.range.endContainer !== b.range.endContainer ||
      a.range.endOffset !== b.range.endOffset
    ) {
      return false
    }
  }
  return true
}

export function collectThreadFindMatches(root: ParentNode, rawQuery: string): ThreadFindCollection {
  const query = rawQuery.slice(0, THREAD_FIND_QUERY_LIMIT).trim()
  if (!query) return { matches: [], truncated: false }
  const ownerDocument = root instanceof Document ? root : root.ownerDocument ?? document
  const matches: ThreadFindMatch[] = []
  let truncated = false
  const articles = root.querySelectorAll<HTMLElement>('[data-turn-id]')
  outer: for (const article of articles) {
    const turnId = article.dataset.turnId
    if (!turnId) continue
    const scopes = article.querySelectorAll<HTMLElement>('[data-find-text]')
    for (const scope of scopes) {
      if (scope.parentElement?.closest('[data-find-text]')) continue
      const walker = ownerDocument.createTreeWalker(scope, NodeFilter.SHOW_TEXT)
      const nodes: Array<{ node: Text; start: number; end: number }> = []
      let text = ''
      let current = walker.nextNode()
      while (current) {
        const textNode = current as Text
        const parent = textNode.parentElement
        if (
          parent &&
          parent.closest('[data-find-text]') === scope &&
          !parent.closest('script, style, svg, [aria-hidden="true"]')
        ) {
          const value = textNode.data
          if (value) {
            nodes.push({ node: textNode, start: text.length, end: text.length + value.length })
            text += value
          }
        }
        current = walker.nextNode()
      }
      if (!text) continue
      const remaining = MAX_FIND_MATCHES - matches.length
      if (remaining <= 0) {
        if (findOccurrences(text, query, 1).length > 0) truncated = true
        if (truncated) break outer
        continue
      }
      const occurrences = findOccurrences(text, query, remaining + 1)
      const take = Math.min(occurrences.length, remaining)
      for (let i = 0; i < take; i++) {
        const occurrence = occurrences[i]
        let startIndex = nodes.findIndex(span => span.end > occurrence.start)
        if (startIndex < 0) startIndex = nodes.length - 1
        let endIndex = startIndex
        const endOffset = occurrence.start + occurrence.length
        while (endIndex < nodes.length - 1 && nodes[endIndex].end < endOffset) endIndex++
        const start = nodes[startIndex]
        const end = nodes[endIndex]
        if (!start || !end) continue
        const range = ownerDocument.createRange()
        range.setStart(start.node, occurrence.start - start.start)
        range.setEnd(end.node, endOffset - end.start)
        matches.push({ turnId, range })
      }
      if (occurrences.length > remaining) {
        truncated = true
        break outer
      }
    }
  }
  return { matches, truncated }
}

function highlightRegistry(): HighlightRegistry | null {
  if (typeof CSS === 'undefined') return null
  const registry = (CSS as unknown as { highlights?: HighlightRegistry }).highlights
  return registry ?? null
}

function highlightConstructor(): HighlightCtor | null {
  const ctor = (globalThis as unknown as { Highlight?: HighlightCtor }).Highlight
  return typeof ctor === 'function' ? ctor : null
}

export function supportsFindHighlights(): boolean {
  return highlightRegistry() !== null && highlightConstructor() !== null
}

export function applyFindHighlights(matches: ThreadFindMatch[], activeIndex: number) {
  const registry = highlightRegistry()
  const Highlight = highlightConstructor()
  if (!registry || !Highlight) return
  if (!matches.length) {
    clearFindHighlights()
    return
  }
  const active = clampFindIndex(activeIndex, matches.length)
  const rest = matches.filter((_, index) => index !== active).map(item => item.range)
  registry.set(THREAD_FIND_HIGHLIGHT, new Highlight(...rest))
  const current = new Highlight(matches[active].range)
  current.priority = 1
  registry.set(THREAD_FIND_ACTIVE_HIGHLIGHT, current)
}

export function clearFindHighlights() {
  const registry = highlightRegistry()
  if (!registry) return
  registry.delete(THREAD_FIND_HIGHLIGHT)
  registry.delete(THREAD_FIND_ACTIVE_HIGHLIGHT)
}

export function prefersReducedMotion(): boolean {
  return typeof window !== 'undefined' && !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
}

export function scrollToFindMatch(match: ThreadFindMatch | undefined) {
  if (!match) return
  const container = match.range.startContainer
  const element = container instanceof Element ? container : container.parentElement
  if (!element) return
  const target = element.closest('p, li, pre, blockquote, h1, h2, h3, h4, h5, h6, tr, button') ?? element
  target.scrollIntoView?.({
    behavior: prefersReducedMotion() ? 'auto' : 'smooth',
    block: 'center',
  })
}
