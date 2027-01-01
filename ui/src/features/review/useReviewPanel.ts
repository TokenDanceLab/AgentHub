import { useEffect, useState } from 'react'
import { api, type Project, type ThreadDetail } from '@/lib/api'
import type { LiveDiffSummary } from '@/types/workbench'

export type InspectorView = 'conversation' | 'overview' | 'diff' | 'files' | 'checks'
type InspectorTab = Exclude<InspectorView, 'conversation'>
type InspectorPreference = { open: boolean; view: InspectorTab }

const STORAGE_KEY = 'agenthub.inspector'
const DEFAULT_PREFERENCE: InspectorPreference = { open: false, view: 'diff' }

function loadPreference(): InspectorPreference {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw) as Partial<InspectorPreference> | null
      if (
        parsed &&
        typeof parsed.open === 'boolean' &&
        (parsed.view === 'overview' || parsed.view === 'diff' || parsed.view === 'files' || parsed.view === 'checks')
      ) {
        return { open: parsed.open, view: parsed.view === 'checks' ? 'diff' : parsed.view }
      }
    }
  } catch {
    // Ignore unavailable or malformed storage; the inspector defaults to closed.
  }
  return DEFAULT_PREFERENCE
}

function savePreference(preference: InspectorPreference) {
  try {
    // The Checks popover is transient; remember the host Changes tab instead.
    const view = preference.view === 'checks' ? 'diff' : preference.view
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ open: preference.open, view }))
  } catch {
    // Ignore storage errors in sandboxed contexts.
  }
}

export function useReviewPanel(detail?: ThreadDetail, project?: Project, snapshotSeq?: number) {
  const threadId = detail?.thread.thread_id
  const supportsDiff = !!project && (project.vcs.kind === 'git' || project.vcs.kind === 'multi_repo')
  const supportsInspector = !!detail
  const [preference, setPreference] = useState<InspectorPreference>(loadPreference)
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

  const visible = supportsInspector && preference.open
  const tab =
    preference.view === 'checks'
      ? supportsDiff ? 'checks' : 'files'
      : preference.view === 'overview' || preference.view === 'files'
        ? preference.view
        : supportsDiff ? 'diff' : 'files'

  function update(next: InspectorPreference) {
    setPreference(next)
    savePreference(next)
  }

  function show(view?: InspectorView) {
    if (!view) return
    if (view === 'conversation') {
      update({ ...preference, open: false })
      return
    }
    update({ open: true, view })
  }

  return {
    visible,
    supportsDiff,
    supportsInspector,
    changes,
    show,
    pane: visible ? 'review' : 'run',
    tab,
    toggle: () => update({ ...preference, open: !preference.open }),
  }
}
