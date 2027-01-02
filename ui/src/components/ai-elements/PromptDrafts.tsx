import { createContext, useCallback, useContext, useEffect, useState, type PropsWithChildren } from 'react'
import type { EngineSnapshot } from '@/lib/api'
import type { HostBootstrap, WorkbenchState } from '@/lib/host'
import type { ContextRef } from '@/types/protocol'
import { addContextRefs } from './composerTriggers'

type Draft = {
  text: string
  selection: string
  model?: string
  reasoningEffort?: string
  resume?: ReadonlyMap<string, boolean>
  contextRefs?: ContextRef[]
  sending?: 'submitted' | 'edited'
}

function useDrafts(snapshot?: EngineSnapshot, saved?: WorkbenchState) {
  return useState(() => {
    const drafts = new Map<string, Draft>()
    for (const draft of saved?.drafts ?? []) {
      const exists = snapshot?.threads?.some(t => t.thread_id === draft.thread_id) ||
        draft.thread_id.startsWith('draft:')
      if (!exists) continue
      const known = (id: string) => snapshot?.harnesses?.some(h => h.id === id)
      drafts.set(draft.thread_id, {
        text: draft.text,
        selection: known(draft.harness_id) ? draft.harness_id : '',
        resume: new Map((draft.fresh_sessions ?? []).filter(known).map(id => [id, false])),
      })
    }
    return drafts
  })
}

function checkpoint(threadID: string, drafts: ReadonlyMap<string, Draft>): WorkbenchState {
  const saved: WorkbenchState = { thread_id: threadID, drafts: [] }
  for (const thread_id of new Set([threadID, ...drafts.keys()])) {
    const draft = drafts.get(thread_id)
    if (!draft) continue
    const text = draft.sending === 'submitted' ? '' : draft.text
    const fresh_sessions = [...(draft.resume ?? [])].filter(([, resume]) => !resume).map(([id]) => id)
    if ((!text && !draft.selection && !fresh_sessions.length) || text.length > 64 * 1024) continue
    saved.drafts.push({ thread_id, text, harness_id: draft.selection, fresh_sessions })
    if (saved.drafts.length === 16) break
  }
  return saved
}

const Drafts = createContext<ReturnType<typeof useDrafts> | null>(null)

type Props = PropsWithChildren<{ snapshot?: EngineSnapshot; recovery?: HostBootstrap['recovery'] }>

export function PromptDrafts(props: Props) {
  return props.recovery && !props.snapshot ? props.children : <LoadedDrafts {...props}/>
}

function LoadedDrafts({ children, snapshot, recovery }: Props) {
  const drafts = useDrafts(snapshot, recovery?.state)
  const [byThread] = drafts
  const threadID = snapshot?.selected?.thread.thread_id ?? ''
  useEffect(() => {
    recovery?.save(checkpoint(threadID, byThread))
  }, [recovery, threadID, byThread])
  return <Drafts.Provider value={drafts}>{children}</Drafts.Provider>
}

export function usePromptDraft(threadId: string) {
  const standalone = useDrafts()
  const [drafts, setDrafts] = useContext(Drafts) ?? standalone
  const draft: Draft = drafts.get(threadId) ?? { text: '', selection: '' }

  function edit(change: Partial<Draft>) {
    setDrafts(current => {
      const next = { ...(current.get(threadId) ?? draft), ...change }
      if (next.sending && change.text !== undefined) next.sending = 'edited'
      return new Map(current).set(threadId, next)
    })
  }

  async function send(harness: string, start: () => Promise<boolean>) {
    if (draft.sending) return
    const pending: Draft = { ...draft, sending: 'submitted' }
    setDrafts(current => new Map(current).set(threadId, pending))
    let accepted = false
    try {
      accepted = await start()
    } finally {
      setDrafts(current => {
        const latest = current.get(threadId)
        if (!latest?.sending) return current
        const next = { ...latest, sending: undefined }
        if (accepted && latest === pending) {
          next.text = ''
          next.contextRefs = []
          const choices = new Map(next.resume)
          choices.delete(harness)
          next.resume = choices
        }
        return new Map(current).set(threadId, next)
      })
    }
  }

  return { draft, edit, send }
}

export function usePromptDraftHandoff() {
  const standalone = useDrafts()
  const [drafts, setDrafts] = useContext(Drafts) ?? standalone
  void drafts
  return useCallback((threadId: string, refs: ContextRef | ContextRef[]) => {
    const incoming = Array.isArray(refs) ? refs : [refs]
    setDrafts(current => {
      const existing: Draft = current.get(threadId) ?? { text: '', selection: '' }
      const contextRefs = addContextRefs(existing.contextRefs, incoming)
      if (contextRefs === existing.contextRefs) return current
      return new Map(current).set(threadId, { ...existing, contextRefs })
    })
  }, [setDrafts])
}
