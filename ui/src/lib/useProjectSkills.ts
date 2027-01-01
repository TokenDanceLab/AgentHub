import { useEffect, useState } from 'react'
import { api, type SkillSummary } from '@/lib/api'

const SKILLS_REFRESH_DEBOUNCE_MS = 120

export function useProjectSkills(
  projectId: string | undefined,
  online: boolean,
  refreshKey?: number | string,
): SkillSummary[] {
  const [state, setState] = useState<{ projectId?: string; skills: SkillSummary[] }>({ skills: [] })

  useEffect(() => {
    if (!online) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      api.listSkills(projectId, controller.signal)
        .then(result => {
          if (!controller.signal.aborted) setState({ projectId, skills: result.skills ?? [] })
        })
        .catch(() => {
          // Skill discovery is best-effort; the composer and settings stay usable offline.
        })
    }, SKILLS_REFRESH_DEBOUNCE_MS)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [projectId, online, refreshKey])

  return state.projectId === projectId ? state.skills : []
}
