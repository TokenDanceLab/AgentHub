import type { Revision } from '@/lib/api'

// A missing summary means an older engine. Keep its review reachable.
export function changeStats(revision?: Revision) {
  if (!revision?.diff_summary_json) return
  try {
    const { files_changed: files, additions, deletions } = JSON.parse(revision.diff_summary_json)
    if ([files, additions, deletions].every(n => Number.isSafeInteger(n) && n >= 0)) {
      return { files: Number(files), additions: Number(additions), deletions: Number(deletions) }
    }
  } catch { return }
}
