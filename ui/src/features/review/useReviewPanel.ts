import { useMemo, useState } from 'react'
import type { Detail } from '@/lib/api'

// A missing summary means an older engine. Keep its review reachable.
function changeStats(raw?: string) {
  if (!raw) return
  try {
    const { files_changed: files, additions, deletions } = JSON.parse(raw)
    if ([files, additions, deletions].every(n => Number.isSafeInteger(n) && n >= 0)) {
      return { files: Number(files), additions: Number(additions), deletions: Number(deletions) }
    }
  } catch { return }
}

type View = 'conversation' | 'diff' | 'checks'

// The engine owns change counts. Keep only explicit navigation choices here.
// An arriving revision may reveal the inspector, but never switch a phone
// away from the conversation without a user action.
export function useReviewPanel(detail?: Detail) {
  const work = detail?.work.work_id
  const revision = detail?.revisions?.at(-1)
  const raw = revision?.diff_summary_json
  const changes = useMemo(() => changeStats(raw), [raw])
  const [choice, setChoice] = useState<{ work: string; revision?: string; view: View }>()
  const current = choice?.work === work ? choice : undefined
  const selected = current?.view === 'conversation' && current.revision !== revision?.revision_id
    ? undefined : current?.view
  const visible = selected ? selected !== 'conversation' : !!revision && changes?.files !== 0

  function show(view?: View) {
    setChoice(work && view ? { work, revision: revision?.revision_id, view } : undefined)
  }

  return {
    visible, changes, show,
    pane: selected && selected !== 'conversation' ? 'review' : 'run',
    tab: selected === 'checks' ? 'checks' : 'diff',
    toggle: () => show(visible ? 'conversation' : 'diff'),
  }
}
