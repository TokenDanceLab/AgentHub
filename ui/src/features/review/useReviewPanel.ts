import { useEffect, useState } from 'react'
import { api, type Project, type ThreadDetail } from '@/lib/api'
import type { LiveDiffSummary } from '@/types/workbench'

export type InspectorView = 'conversation' | 'overview' | 'diff' | 'files' | 'checks'

export function useReviewPanel(detail?: ThreadDetail, project?: Project, snapshotSeq?: number) {
  const threadId = detail?.thread.thread_id
  const supportsDiff = !!project && (project.vcs.kind === 'git' || project.vcs.kind === 'multi_repo')
  const supportsInspector = !!detail
  const [choice, setChoice] = useState<{ thread: string; view: InspectorView }>()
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
  const defaultTab = supportsDiff ? 'diff' : 'files'
  const visible = supportsInspector && (selected ? selected !== 'conversation' : supportsDiff && (changes?.files ?? 0) > 0)
  const resolvedTab =
    selected === 'overview'
      ? 'overview'
      : selected === 'files'
        ? 'files'
        : selected === 'checks'
          ? 'checks'
          : selected === 'diff' && supportsDiff
            ? 'diff'
            : defaultTab

  function show(view?: InspectorView) {
    setChoice(threadId && view ? { thread: threadId, view } : undefined)
  }

  return {
    visible,
    supportsDiff,
    supportsInspector,
    changes,
    show,
    pane: selected && selected !== 'conversation' ? 'review' : 'run',
    tab: resolvedTab,
    toggle: () => show(visible ? 'conversation' : defaultTab),
  }
}
