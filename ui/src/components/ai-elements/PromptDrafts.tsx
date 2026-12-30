import { createContext, useContext, useState, type PropsWithChildren } from 'react'

type Draft = { text: string; selection: string }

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
  const draft = drafts.get(workId) ?? { text: '', selection: '' }

  function edit(change: Partial<Draft>) {
    setDrafts(current => new Map(current).set(workId, { ...(current.get(workId) ?? draft), ...change }))
  }

  function clearSent() {
    // Each edit creates a new draft, even when the user retypes the same text.
    setDrafts(current => current.get(workId) === draft
      ? new Map(current).set(workId, { ...draft, text: '' })
      : current)
  }

  return { draft, edit, clearSent }
}
