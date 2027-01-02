import type { ContextRef, SkillSummary, Thread } from '@/types/protocol'

export type MentionTrigger = {
  start: number
  query: string
}

export type SlashAction = {
  id: string
  label: string
  description: string
  run: () => void
  source?: 'workbench' | 'agent'
  hint?: string
  insert?: string
}

export function detectMentionTrigger(text: string, cursor: number): MentionTrigger | null {
  const safeCursor = Math.max(0, Math.min(cursor, text.length))
  const before = text.slice(0, safeCursor)
  const match = /(?:^|\s)@([^\s@]*)$/.exec(before)
  if (!match) return null
  const query = match[1] ?? ''
  const start = safeCursor - query.length - 1
  return { start, query }
}

export function applyMentionInsert(
  text: string,
  start: number,
  cursor: number,
  filePath: string,
): { text: string; cursor: number } {
  const before = text.slice(0, start)
  const after = text.slice(cursor)
  const insertion = `@${filePath} `
  const nextText = before + insertion + after
  return { text: nextText, cursor: before.length + insertion.length }
}

export function detectSkillTrigger(text: string, cursor: number): MentionTrigger | null {
  const safeCursor = Math.max(0, Math.min(cursor, text.length))
  const before = text.slice(0, safeCursor)
  const match = /(?:^|\s)\$([a-z][a-z0-9-]*)?$/.exec(before)
  if (!match) return null
  const query = match[1] ?? ''
  const start = safeCursor - query.length - 1
  return { start, query }
}

export function applySkillInsert(
  text: string,
  start: number,
  cursor: number,
  name: string,
): { text: string; cursor: number } {
  const before = text.slice(0, start)
  const after = text.slice(cursor)
  const insertion = `$${name} `
  const nextText = before + insertion + after
  return { text: nextText, cursor: before.length + insertion.length }
}

export function filterSkills(skills: SkillSummary[], query: string): SkillSummary[] {
  const eligible = skills.filter(
    skill => !skill.disabled && skill.user_invocable !== false && !(skill.approval_required === true && skill.approved !== true),
  )
  const q = query.trim().toLowerCase()
  if (!q) return eligible
  const prefix: SkillSummary[] = []
  const rest: SkillSummary[] = []
  for (const skill of eligible) {
    const name = skill.name.toLowerCase()
    if (name.startsWith(q)) prefix.push(skill)
    else if (name.includes(q) || (skill.description?.toLowerCase().includes(q) ?? false)) rest.push(skill)
  }
  return [...prefix, ...rest]
}

export function detectThreadTrigger(text: string, cursor: number): MentionTrigger | null {
  const safeCursor = Math.max(0, Math.min(cursor, text.length))
  const before = text.slice(0, safeCursor)
  const match = /(?:^|\s)#([^\s#]*)$/.exec(before)
  if (!match) return null
  const query = match[1] ?? ''
  const start = safeCursor - query.length - 1
  return { start, query }
}

export function applyThreadMention(text: string, start: number, cursor: number): { text: string; cursor: number } {
  const before = text.slice(0, start)
  let after = text.slice(cursor)
  if (before && /\s$/.test(before) && /^\s/.test(after)) {
    after = after.slice(1)
  } else if (!before && /^\s+/.test(after)) {
    after = after.replace(/^\s+/, '')
  }
  return { text: before + after, cursor: before.length }
}

export function filterThreads(threads: Thread[], query: string, currentThreadId?: string): Thread[] {
  const q = query.trim().toLowerCase()
  return threads
    .filter(thread => thread.state !== 'archived' && thread.thread_id !== currentThreadId)
    .sort((a, b) => (b.updated_at ?? 0) - (a.updated_at ?? 0) || a.thread_id.localeCompare(b.thread_id))
    .filter(thread => !q || thread.title.toLowerCase().includes(q) || thread.thread_id.toLowerCase().includes(q))
}

export function contextRefKey(ref: ContextRef): string {
  return `${ref.kind}:${ref.thread_id}:${ref.run_id ?? ''}`
}

export const MAX_CONTEXT_REFS = 4

export function addContextRef(refs: ContextRef[] | undefined, ref: ContextRef): ContextRef[] {
  const list = refs ?? []
  const key = contextRefKey(ref)
  const existingIdx = list.findIndex(existing => contextRefKey(existing) === key)
  if (existingIdx >= 0) {
    if (!ref.excerpt || list[existingIdx]?.excerpt === ref.excerpt) return list
    const next = list.slice()
    next[existingIdx] = { ...list[existingIdx], excerpt: ref.excerpt }
    return next
  }
  if (list.length >= MAX_CONTEXT_REFS) return list
  return [...list, ref]
}

export function addContextRefs(
  refs: ContextRef[] | undefined,
  incoming: readonly ContextRef[],
): ContextRef[] | undefined {
  let next = refs
  for (const ref of incoming) next = addContextRef(next, ref)
  return next
}

export function removeContextRef(refs: ContextRef[] | undefined, key: string): ContextRef[] {
  return (refs ?? []).filter(ref => contextRefKey(ref) !== key)
}

export function detectSlashTrigger(text: string, cursor: number): string | null {
  const safeCursor = Math.max(0, Math.min(cursor, text.length))
  if (safeCursor === 0 || text[0] !== '/') return null
  if (text.includes('\n')) return null
  const before = text.slice(1, safeCursor)
  if (/\s/.test(before)) return null
  return before
}

export function filterSlashCommands(commands: SlashAction[], query: string): SlashAction[] {
  const q = query.trim().toLowerCase()
  if (!q) return commands
  return commands.filter(
    cmd =>
      cmd.id.toLowerCase().includes(q) ||
      cmd.label.toLowerCase().includes(q) ||
      cmd.description.toLowerCase().includes(q) ||
      (cmd.hint?.toLowerCase().includes(q) ?? false),
  )
}

export type HistoryNavState = {
  index: number // -1 = live draft, 0 = most recent prompt, ...
  stash: string
}

export function stepPromptHistory(
  prompts: string[],
  state: HistoryNavState,
  currentText: string,
  dir: 'prev' | 'next',
): { nextState: HistoryNavState; nextText: string } | null {
  if (!prompts.length) return null
  if (dir === 'prev') {
    const nextIdx = state.index + 1
    if (nextIdx >= prompts.length) return null
    const stash = state.index === -1 ? currentText : state.stash
    return {
      nextState: { index: nextIdx, stash },
      nextText: prompts[prompts.length - 1 - nextIdx],
    }
  }
  if (state.index < 0) return null
  const nextIdx = state.index - 1
  if (nextIdx < 0) {
    return {
      nextState: { index: -1, stash: '' },
      nextText: state.stash,
    }
  }
  return {
    nextState: { index: nextIdx, stash: state.stash },
    nextText: prompts[prompts.length - 1 - nextIdx],
  }
}
