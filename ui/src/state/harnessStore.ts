import type { FavoriteModel } from '@/components/ai-elements/ModelPicker'
import { i18nStore, translate } from '@/i18n'
import { api, ApiError, type Harness, type HarnessProbeResult } from '@/lib/api'
import { createStore } from '@/lib/store'

export type HarnessStoreState = {
  probingHarnessId: string
  localProbeStatus: Record<string, HarnessProbeResult>
  favorites: FavoriteModel[]
}

const FAV_KEY = 'agenthub.favoriteModels'

function loadFavorites(): FavoriteModel[] {
  try {
    const raw = localStorage.getItem(FAV_KEY)
    const parsed = raw ? JSON.parse(raw) : []
    return Array.isArray(parsed)
      ? parsed.filter(x => x && typeof x.harnessId === 'string' && typeof x.modelId === 'string')
      : []
  } catch {
    return []
  }
}

export const harnessStore = createStore<HarnessStoreState>({
  probingHarnessId: '',
  localProbeStatus: {},
  favorites: loadFavorites(),
})

export const harnessActions = {
  toggleFavorite(harnessId: string, modelId: string, label?: string) {
    harnessStore.setState(prev => {
      const exists = prev.favorites.some(f => f.harnessId === harnessId && f.modelId === modelId)
      const next = exists
        ? prev.favorites.filter(f => !(f.harnessId === harnessId && f.modelId === modelId))
        : [...prev.favorites, { harnessId, modelId, label }]
      try {
        localStorage.setItem(FAV_KEY, JSON.stringify(next))
      } catch {
        // Ignore storage quota errors in restricted webviews.
      }
      return { ...prev, favorites: next }
    })
  },
  probe(harnessId: string, online: boolean, harnesses: Harness[], report: (err: unknown) => void) {
    const state = harnessStore.getState()
    if (!online || state.probingHarnessId === harnessId) return
    harnessStore.setState({ probingHarnessId: harnessId })
    void api.probeHarness(harnessId)
      .then(result => {
        harnessStore.setState(prev => ({
          ...prev,
          localProbeStatus: { ...prev.localProbeStatus, [harnessId]: result },
        }))
      })
      .catch(error => {
        if (error instanceof ApiError && error.status === 401) report(error)
        const h = harnesses.find(item => item.id === harnessId)
        harnessStore.setState(prev => ({
          ...prev,
          localProbeStatus: {
            ...prev.localProbeStatus,
            [harnessId]: {
              harness_id: harnessId,
              protocol: h?.protocol ?? '',
              available: false,
              reason: error instanceof Error
                ? error.message
                : translate(i18nStore.getState().locale, 'settings.agents.probeFailed'),
            },
          },
        }))
      })
      .finally(() => {
        harnessStore.setState(prev =>
          prev.probingHarnessId === harnessId ? { ...prev, probingHarnessId: '' } : prev,
        )
      })
  },
  resetLocalProbes() {
    harnessStore.setState({ localProbeStatus: {}, probingHarnessId: '' })
  },
}
