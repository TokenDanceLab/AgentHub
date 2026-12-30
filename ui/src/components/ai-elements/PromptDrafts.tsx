import { createContext, useContext, useState, type PropsWithChildren } from 'react'

type Draft = {
  text: string
  selection: string
  resume?: ReadonlyMap<string, boolean>
  sending?: boolean
}

function useDrafts() {
  return useState(() => new Map<string, Draft>())
}

const Drafts = createContext<ReturnType<typeof useDrafts> | null>(null)

export function PromptDrafts({ children }: PropsWithChildren) {
  const drafts = useDrafts()
  return <Drafts.Provider value={drafts}>{children}</Drafts.Provider>
}

export function usePromptDraft(workId: string) {
  const standalone = useDrafts()
  const [drafts, setDrafts] = useContext(Drafts) ?? standalone
  const draft: Draft = drafts.get(workId) ?? { text: '', selection: '' }

  function edit(change: Partial<Draft>) {
    setDrafts(current => new Map(current).set(workId, { ...(current.get(workId) ?? draft), ...change }))
  }

  async function send(harness: string, start: () => Promise<boolean>) {
    if (draft.sending) return
    const pending = { ...draft, sending: true }
    setDrafts(current => new Map(current).set(workId, pending))
    let accepted = false
    try {
      accepted = await start()
    } finally {
      // A new edit creates a distinct object, even for retyped identical text.
      setDrafts(current => {
        const latest = current.get(workId)
        if (!latest?.sending) return current
        const next = { ...latest, sending: false }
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
