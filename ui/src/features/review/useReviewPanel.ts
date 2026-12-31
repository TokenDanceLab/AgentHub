import { useEffect, useState } from 'react'
import { api, type Project, type ThreadDetail } from '@/lib/api'
import type { LiveDiffSummary } from '@/types/workbench'

type View = 'conversation' | 'diff' | 'checks'

export function useReviewPanel(detail?: ThreadDetail, project?: Project, snapshotSeq?: number) {
  const threadId = detail?.thread.thread_id
  const supportsDiff = !!project && (project.vcs.kind === 'git' || project.vcs.kind === 'multi_repo')
  const [choice, setChoice] = useState<{ thread: string; view: View }>()
  const [changes, setChanges] = useState<LiveDiffSummary | undefined>()

  useEffect(() => {
    if (!threadId || !supportsDiff) {
      setChanges(undefined)
      return
    }
    const controller = new AbortController()
    const repoRel = project?.vcs.kind === 'multi_repo' ? project.vcs.repositories?.[0]?.rel_path ?? '' : ''
    api
      .liveDiff(threadId, repoRel, '', controller.signal)
      .then(result => {
        if (controller.signal.aborted) return
        setChanges({
          files: result.summary.files_changed,
          additions: result.summary.additions,
          deletions: result.summary.deletions,
        })
      })
      .catch(() => {
        if (!controller.signal.aborted) setChanges(undefined)
      })
    return () => controller.abort()
  }, [threadId, supportsDiff, snapshotSeq, project?.vcs.kind, project?.vcs.repositories?.[0]?.rel_path])

  const current = choice?.thread === threadId ? choice : undefined
  const selected = current?.view
  const visible = supportsDiff && (selected ? selected !== 'conversation' : (changes?.files ?? 0) > 0)

  function show(view?: View) {
    setChoice(threadId && view ? { thread: threadId, view } : undefined)
  }

  return {
    visible,
    supportsDiff,
    changes,
    show,
    pane: selected && selected !== 'conversation' ? 'review' : 'run',
    tab: selected === 'checks' ? 'checks' : 'diff',
    toggle: () => show(visible ? 'conversation' : 'diff'),
  }
}
