// Pure command palette matching, ranking and highlight splitting.
// Kept framework-free so palette behavior can be unit tested without rendering.

import { escapeRegExp } from '@/lib/utils'

export type PaletteSearchable = {
  id?: string
  label: string
  description?: string
  keywords?: string[]
}

export type HighlightSegment = { text: string; match: boolean }

export function tokenizeQuery(query: string): string[] {
  return query
    .toLowerCase()
    .split(/\s+/)
    .map(term => term.trim())
    .filter(Boolean)
}

function scoreField(text: string, tokens: string[], phrase: string): number {
  const lower = text.toLowerCase()
  let score = 0
  if (phrase && lower === phrase) score += 120
  else if (phrase && lower.startsWith(phrase)) score += 55
  else if (phrase && lower.includes(phrase)) score += 25
  let firstIndex = Number.POSITIVE_INFINITY
  for (const token of tokens) {
    const index = lower.indexOf(token)
    if (index < 0) continue
    firstIndex = Math.min(firstIndex, index)
    if (index === 0) score += 16
    else if (/[\s\-_/.:]/.test(lower[index - 1] ?? '')) score += 10
    else score += 5
  }
  if (Number.isFinite(firstIndex)) score += Math.max(0, 8 - firstIndex)
  return score
}

export function scorePaletteItem(
  item: PaletteSearchable,
  tokens: string[],
  query = tokens.join(' '),
): number | null {
  if (!tokens.length) return 0
  const haystack = [
    item.label,
    item.description ?? '',
    ...(item.keywords ?? []),
    item.id ?? '',
  ].join(' ').toLowerCase()
  if (!tokens.every(token => haystack.includes(token))) return null
  const phrase = query.trim().toLowerCase()
  let score = scoreField(item.label, tokens, phrase) * 3
  if (item.description) score += scoreField(item.description, tokens, phrase)
  for (const keyword of item.keywords ?? []) score += scoreField(keyword, tokens, phrase) * 1.5
  if (item.id) score += scoreField(item.id, tokens, phrase)
  return score
}

export function rankPaletteItems<T extends PaletteSearchable>(items: ReadonlyArray<T>, query: string): T[] {
  const tokens = tokenizeQuery(query)
  if (!tokens.length) return [...items]
  const scored: Array<{ item: T; score: number; index: number }> = []
  items.forEach((item, index) => {
    const score = scorePaletteItem(item, tokens, query)
    if (score !== null) scored.push({ item, score, index })
  })
  scored.sort((a, b) => b.score - a.score || a.index - b.index)
  return scored.map(entry => entry.item)
}

export function highlightQuerySegments(text: string, query: string): HighlightSegment[] {
  const tokens = tokenizeQuery(query)
  if (!tokens.length || !text) return [{ text, match: false }]
  const pattern = new RegExp(`(${tokens.map(escapeRegExp).sort((a, b) => b.length - a.length).join('|')})`, 'giu')
  const parts = text.split(pattern).filter(part => part.length > 0)
  const lowerTokens = new Set(tokens)
  return parts.map(part => ({ text: part, match: lowerTokens.has(part.toLowerCase()) }))
}

export function stepPaletteIndex(index: number, total: number, delta: number): number {
  if (total <= 0) return 0
  const clamped = Number.isFinite(index) ? Math.min(Math.max(Math.trunc(index), 0), total - 1) : 0
  return (((clamped + delta) % total) + total) % total
}

export function clampPaletteIndex(index: number, total: number): number {
  if (total <= 0) return 0
  if (!Number.isFinite(index) || index < 0) return 0
  return Math.min(Math.trunc(index), total - 1)
}
