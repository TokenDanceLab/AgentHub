import { createContext, useContext, useEffect, useState, type PropsWithChildren } from 'react'
import type { EngineSnapshot } from '@/lib/api'
import type { HostBootstrap, WorkbenchState } from '@/lib/host'

type Draft = {
  text: string
  selection: string
  resume?: ReadonlyMap<string, boolean>
  sending?: 'submitted' | 'edited'
}

function useDrafts(snapshot?: EngineSnapshot, saved?: WorkbenchState) {
  return useState(() => {
    const drafts = new Map<string, Draft>()
    for (const draft of saved?.drafts ?? []) {
      if (!snapshot?.works?.some(w => w.work_id === draft.work_id)) continue
      const known = (id: string) => snapshot.harnesses?.some(h => h.id === id)
      drafts.set(draft.work_id, {
        text: draft.text,
        selection: known(draft.harness_id) ? draft.harness_id : '',
        resume: new Map((draft.fresh_sessions ?? []).filter(known).map(id => [id, false])),
      })
    }
    return drafts
  })
}

function checkpoint(workID: string, drafts: ReadonlyMap<string, Draft>): WorkbenchState {
  const saved: WorkbenchState = { work_id: workID, drafts: [] }
  // Give the selected Work first claim on the host's bounded copy.
  for (const work_id of new Set([workID, ...drafts.keys()])) {
    const draft = drafts.get(work_id)
    if (!draft) continue
    const text = draft.sending === 'submitted' ? '' : draft.text
    const fresh_sessions = [...(draft.resume ?? [])].filter(([, resume]) => !resume).map(([id]) => id)
    if ((!text && !draft.selection && !fresh_sessions.length) || text.length > 64 * 1024) continue
    saved.drafts.push({ work_id, text, harness_id: draft.selection, fresh_sessions })
    if (saved.drafts.length === 16) break
  }
  return saved
}

const Drafts = createContext<ReturnType<typeof useDrafts> | null>(null)

type Props = PropsWithChildren<{ snapshot?: EngineSnapshot; recovery?: HostBootstrap['recovery'] }>

export function PromptDrafts(props: Props) {
  // Mount once the engine has identified the Works that still exist.
  return props.recovery && !props.snapshot ? props.children : <LoadedDrafts {...props}/>
}

function LoadedDrafts({ children, snapshot, recovery }: Props) {
  const drafts = useDrafts(snapshot, recovery?.state)
  const [byWork] = drafts
  const workID = snapshot?.selected?.work.work_id ?? ''
  useEffect(() => {
    recovery?.save(checkpoint(workID, byWork))
  }, [recovery, workID, byWork])
  return <Drafts.Provider value={drafts}>{children}</Drafts.Provider>
}

export function usePromptDraft(workId: string) {
  const standalone = useDrafts()
  const [drafts, setDrafts] = useContext(Drafts) ?? standalone
  const draft: Draft = drafts.get(workId) ?? { text: '', selection: '' }

  function edit(change: Partial<Draft>) {
    setDrafts(current => {
      const next = { ...(current.get(workId) ?? draft), ...change }
      // Returning to a Work allows editing while the old request is pending.
      if (next.sending && change.text !== undefined) next.sending = 'edited'
      return new Map(current).set(workId, next)
    })
  }

  async function send(harness: string, start: () => Promise<boolean>) {
    if (draft.sending) return
    const pending: Draft = { ...draft, sending: 'submitted' }
    setDrafts(current => new Map(current).set(workId, pending))
    let accepted = false
    try {
      accepted = await start()
    } finally {
      // A new edit creates a distinct object, even for retyped identical text.
      setDrafts(current => {
        const latest = current.get(workId)
        if (!latest?.sending) return current
        const next = { ...latest, sending: undefined }
        if (accepted && latest === pending) {
          next.text = ''
          const choices = new Map(next.resume)
          choices.delete(harness)
          next.resume = choices
        }
        return new Map(current).set(workId, next)
      })
    }
  }

  return { draft, edit, send }
}
