import { useEffect, useMemo, useState } from 'react'
import { Check, ChevronDown, LoaderCircle, Plus, RefreshCw, Search, Star } from 'lucide-react'
import { HarnessIcon, harnessSetupHint, ModelIcon } from '@/components/HarnessIcon'
import { Button, Popover, PopoverContent, PopoverTrigger } from '@/components/ui'
import { useI18n } from '@/i18n'
import type { Harness, HarnessOptionChoice, HarnessProbeResult } from '@/lib/api'
import { formatEffortName, formatModelName } from '@/lib/modelFormat'
import { formatShortcut } from '@/lib/platform'
import { cn } from '@/lib/utils'

export type FavoriteModel = {
  harnessId: string
  modelId: string
  label?: string
}

export type ModelSelection = {
  harnessId: string
  model: string
  reasoningEffort: string
}

type Props = {
  harnesses: Harness[]
  enabledHarnessIds?: string[]
  harnessInstalled?: Record<string, boolean>
  harnessStatus?: Record<string, HarnessProbeResult>
  probingHarnessId?: string
  selectedHarnessId: string
  selectedModel: string
  selectedEffort: string
  favorites: FavoriteModel[]
  disabled?: boolean
  onSelect: (next: ModelSelection) => void
  onToggleFavorite: (harnessId: string, modelId: string, label?: string) => void
  onProbeHarness?: (harnessId: string) => void
  onManageAgents?: () => void
}

function shortHarnessName(h: Harness): string {
  return (h.display_name || h.id).replace(/\s*\(ACP\)$/i, '')
}

function effortBarsCount(effort: string): number {
  switch (effort.toLowerCase()) {
    case 'off':
    case 'none':
      return 0
    case 'minimal':
    case 'low':
      return 1
    case 'medium':
    case 'default':
      return 2
    case 'high':
      return 3
    case 'xhigh':
    case 'extra':
    case 'max':
      return 4
    default:
      return 2
  }
}

function EffortBars({ effort }: { effort: string }) {
  const count = effortBarsCount(effort)
  if (count === 0) return null
  return (
    <span className="effort-bars" aria-hidden="true">
      {[1, 2, 3, 4].map(level => (
        <span key={level} className="effort-bar" data-filled={level <= count} data-level={level}/>
      ))}
    </span>
  )
}

function railStatus(id: string, installed?: Record<string, boolean>, status?: Record<string, HarnessProbeResult>) {
  const probe = status?.[id]
  if (probe) {
    if (!probe.available) return 'error'
    if (probe.auth_required) return 'auth'
    return 'ready'
  }
  if (installed && installed[id] === false) return 'missing'
  return 'idle'
}

export function ModelPicker({
  harnesses,
  enabledHarnessIds,
  harnessInstalled,
  harnessStatus,
  probingHarnessId,
  selectedHarnessId,
  selectedModel,
  selectedEffort,
  favorites,
  disabled,
  onSelect,
  onToggleFavorite,
  onProbeHarness,
  onManageAgents,
}: Props) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [tab, setTab] = useState<string>(selectedHarnessId || harnesses[0]?.id || '__favorites__')
  const [query, setQuery] = useState('')
  const [customModel, setCustomModel] = useState('')

  const visibleHarnesses = useMemo(() => {
    if (enabledHarnessIds && enabledHarnessIds.length > 0) {
      const enabledSet = new Set(enabledHarnessIds)
      const list = harnesses.filter(h => enabledSet.has(h.id) || h.id === selectedHarnessId)
      return list.length > 0 ? list : harnesses
    }
    if (harnessInstalled) {
      const installedList = harnesses.filter(h => harnessInstalled[h.id] || h.id === selectedHarnessId)
      if (installedList.length > 0) return installedList
    }
    return harnesses
  }, [harnesses, enabledHarnessIds, harnessInstalled, selectedHarnessId])

  const selectedHarness =
    harnesses.find(h => h.id === selectedHarnessId) ?? visibleHarnesses[0] ?? harnesses[0]

  useEffect(() => {
    if (open) {
      setQuery('')
      setCustomModel('')
      const nextTab = selectedHarness?.id ?? visibleHarnesses[0]?.id ?? '__favorites__'
      setTab(nextTab)
      // Selective on-demand probe: only probe the currently active harness if installed and not yet probed.
      if (
        nextTab &&
        nextTab !== '__favorites__' &&
        onProbeHarness &&
        !harnessStatus?.[nextTab] &&
        probingHarnessId !== nextTab &&
        harnessInstalled?.[nextTab] !== false
      ) {
        onProbeHarness(nextTab)
      }
    }
  }, [open])

  function selectRailTab(nextTab: string) {
    setTab(nextTab)
    setQuery('')
    setCustomModel('')
    if (
      nextTab !== '__favorites__' &&
      onProbeHarness &&
      !harnessStatus?.[nextTab] &&
      probingHarnessId !== nextTab &&
      harnessInstalled?.[nextTab] !== false
    ) {
      onProbeHarness(nextTab)
    }
  }

  const viewedHarness = tab === '__favorites__' ? undefined : harnesses.find(h => h.id === tab)
  const viewedProbe = viewedHarness ? harnessStatus?.[viewedHarness.id] : undefined
  const viewedInstalled = viewedHarness ? harnessInstalled?.[viewedHarness.id] : undefined
  const viewedProbing = !!viewedHarness && probingHarnessId === viewedHarness.id

  const selectedProbe = selectedHarness ? harnessStatus?.[selectedHarness.id] : undefined
  const effectiveSelectedModel = selectedModel || selectedProbe?.current_model || ''
  const effectiveSelectedEffort = selectedEffort || selectedProbe?.current_thought_level || ''
  const selectedMatchedModel = selectedProbe?.models?.find(m => m.id === effectiveSelectedModel)
  const selectedModelLabel = useMemo(() => {
    if (!selectedHarness) return t('model.chooseAgent')
    if (selectedMatchedModel) return formatModelName(selectedMatchedModel.id, selectedMatchedModel.name)
    if (effectiveSelectedModel) return formatModelName(effectiveSelectedModel)
    return shortHarnessName(selectedHarness)
  }, [selectedHarness, selectedMatchedModel, effectiveSelectedModel, t])

  const selectedEffortLabel = useMemo(() => {
    if (!effectiveSelectedEffort || effectiveSelectedEffort === 'default') return ''
    const matched = selectedProbe?.thought_levels?.find(t => t.id === effectiveSelectedEffort)
    return formatEffortName(effectiveSelectedEffort, matched?.name)
  }, [effectiveSelectedEffort, selectedProbe])

  const needle = query.trim().toLowerCase()
  const filteredModels = useMemo(() => {
    const models = viewedProbe?.models ?? []
    if (!needle) return models
    return models.filter(
      m =>
        m.name.toLowerCase().includes(needle) ||
        m.id.toLowerCase().includes(needle) ||
        (m.group?.toLowerCase().includes(needle) ?? false),
    )
  }, [viewedProbe, needle])

  const filteredFavorites = useMemo(() => {
    return favorites.filter(fav => {
      const h = harnesses.find(item => item.id === fav.harnessId)
      if (!h) return false
      if (!needle) return true
      return (
        fav.modelId.toLowerCase().includes(needle) ||
        (fav.label?.toLowerCase().includes(needle) ?? false) ||
        h.display_name.toLowerCase().includes(needle)
      )
    })
  }, [favorites, harnesses, needle])

  const thoughtLevels: HarnessOptionChoice[] = viewedProbe?.thought_levels ?? []
  const hasThinkingColumn = tab !== '__favorites__' && thoughtLevels.length > 0
  const viewedActiveEffort =
    viewedHarness?.id === selectedHarness?.id
      ? effectiveSelectedEffort || viewedProbe?.current_thought_level || ''
      : viewedProbe?.current_thought_level || ''

  const viewedActiveModelName = useMemo(() => {
    if (!viewedHarness) return ''
    const activeId =
      viewedHarness.id === selectedHarness?.id
        ? effectiveSelectedModel || viewedProbe?.current_model || ''
        : viewedProbe?.current_model || ''
    return viewedProbe?.models?.find(m => m.id === activeId)?.name || activeId || shortHarnessName(viewedHarness)
  }, [viewedHarness, selectedHarness, effectiveSelectedModel, viewedProbe])

  const isFav = (harnessId: string, modelId: string) =>
    favorites.some(f => f.harnessId === harnessId && f.modelId === modelId)

  function chooseModel(harnessId: string, modelId: string, close = true) {
    const probe = harnessStatus?.[harnessId]
    const keepEffort =
      harnessId === selectedHarness?.id
        ? selectedEffort
        : probe?.current_thought_level || ''
    onSelect({ harnessId, model: modelId, reasoningEffort: keepEffort })
    if (close) setOpen(false)
  }

  function chooseEffort(effortId: string) {
    if (!viewedHarness) return
    const nextModel =
      viewedHarness.id === selectedHarness?.id
        ? selectedModel
        : viewedProbe?.current_model || ''
    onSelect({ harnessId: viewedHarness.id, model: nextModel, reasoningEffort: effortId })
    setOpen(false)
  }

  const setupHint = viewedHarness ? harnessSetupHint(viewedHarness) : {}

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="model-picker-trigger"
          disabled={disabled || !harnesses.length}
          aria-label={t('model.agentAndModel')}
        >
          {selectedHarness && (
            <ModelIcon
              vendor={selectedMatchedModel?.vendor}
              modelId={effectiveSelectedModel}
              modelName={selectedMatchedModel?.name}
              harnessId={selectedHarness.id}
              size={15}
            />
          )}
          <span className="model-picker-trigger-label">{selectedModelLabel}</span>
          {selectedEffortLabel && (
            <span
              className="model-picker-effort-chip"
              title={t('model.thinkingTooltip', { level: selectedEffortLabel })}
              aria-label={t('model.thinkingTooltip', { level: selectedEffortLabel })}
            >
              <EffortBars effort={effectiveSelectedEffort}/>
            </span>
          )}
          <ChevronDown size={12} className="shrink-0 text-subtle-foreground"/>
        </button>
      </PopoverTrigger>

      <PopoverContent
        side="top"
        align="start"
        className={cn('model-picker-popover', hasThinkingColumn && 'has-thinking')}
      >
        <div className="model-picker-body">
          <div className="model-picker-rail" role="tablist" aria-label={t('nav.agents')}>
            <button
              type="button"
              role="tab"
              aria-selected={tab === '__favorites__'}
              aria-label={t('model.favorites')}
              title={t('model.favoriteModels')}
              className="model-rail-item"
              data-active={tab === '__favorites__'}
              onClick={() => selectRailTab('__favorites__')}
            >
              <Star size={16} className={tab === '__favorites__' ? 'fill-current' : ''}/>
            </button>

            <div className="model-rail-divider"/>

            <div className="model-rail-list">
              {visibleHarnesses.map(h => {
                const status = railStatus(h.id, harnessInstalled, harnessStatus)
                return (
                  <button
                    key={h.id}
                    type="button"
                    role="tab"
                    aria-selected={tab === h.id}
                    aria-label={h.display_name || h.id}
                    title={h.display_name || h.id}
                    className="model-rail-item"
                    data-active={tab === h.id}
                    data-status={status}
                    onClick={() => selectRailTab(h.id)}
                  >
                    <HarnessIcon id={h.id} size={18}/>
                    <span className="model-rail-dot" data-status={status}/>
                  </button>
                )
              })}
            </div>

            {onManageAgents && (
              <>
                <div className="model-rail-divider"/>
                <button
                  type="button"
                  aria-label={t('model.manageAgents')}
                  title={t('model.addOrManageAgents')}
                  className="model-rail-item"
                  onClick={() => {
                    setOpen(false)
                    onManageAgents()
                  }}
                >
                  <Plus size={16}/>
                </button>
              </>
            )}
          </div>

          <div className="model-picker-models">
            <div className="model-picker-search">
              <Search size={13} className="shrink-0 text-subtle-foreground"/>
              <input
                type="text"
                aria-label={t('model.searchModels')}
                placeholder={tab === '__favorites__' ? t('model.searchFavoritesPlaceholder') : t('model.searchModelsPlaceholder')}
                value={query}
                onChange={e => setQuery(e.target.value)}
              />
            </div>

            {tab === '__favorites__' ? (
              <div className="model-picker-list">
                {!filteredFavorites.length ? (
                  <p className="model-picker-empty">
                    {favorites.length
                      ? t('model.noMatchingFavorites')
                      : t('model.starHint')}
                  </p>
                ) : (
                  filteredFavorites.map((fav, idx) => {
                    const h = harnesses.find(item => item.id === fav.harnessId)
                    if (!h) return null
                    const active =
                      selectedHarness?.id === fav.harnessId &&
                      effectiveSelectedModel === fav.modelId
                    const globalIdx = favorites.findIndex(f => f.harnessId === fav.harnessId && f.modelId === fav.modelId)
                    const shortcutIdx = globalIdx >= 0 ? globalIdx : idx
                    return (
                      <div key={`${fav.harnessId}:${fav.modelId}`} className="model-row-wrap" data-active={active}>
                        <button
                          type="button"
                          className="model-row"
                          onClick={() => chooseModel(fav.harnessId, fav.modelId)}
                        >
                          <ModelIcon modelId={fav.modelId} modelName={fav.label} harnessId={fav.harnessId} size={15}/>
                          <span className="truncate">{formatModelName(fav.modelId, fav.label)}</span>
                          {active && <Check size={13} className="shrink-0 text-primary"/>}
                          {shortcutIdx < 9 && <kbd className="model-kbd ml-auto">{formatShortcut('Mod', String(shortcutIdx + 1))}</kbd>}
                        </button>
                        <Button
                          type="button"
                          size="icon-xs"
                          variant="ghost"
                          aria-label={t('model.removeFavorite', { name: fav.label || fav.modelId })}
                          className="model-star-btn text-warning"
                          onClick={() => onToggleFavorite(fav.harnessId, fav.modelId, fav.label)}
                        >
                          <Star size={12} className="fill-current"/>
                        </Button>
                      </div>
                    )
                  })
                )}
              </div>
            ) : viewedHarness ? (
              <>
                <div className="model-picker-agent-bar">
                  <span className="truncate font-medium text-xs">{shortHarnessName(viewedHarness)}</span>
                  <span className="text-subtle-foreground text-xs">
                    {viewedProbing
                      ? t('model.checking')
                      : viewedProbe?.auth_required
                        ? t('model.signInRequired')
                        : viewedProbe?.available
                          ? viewedProbe.version || t('status.ready')
                          : viewedProbe
                            ? t('model.unavailable')
                            : viewedInstalled === false
                              ? t('model.notInstalled')
                              : t('model.notLoaded')}
                  </span>
                  {onProbeHarness && (
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      className="ml-auto"
                      aria-label={t('model.refreshAgentModels', { agent: shortHarnessName(viewedHarness) })}
                      title={t('model.refreshModels')}
                      disabled={viewedProbing}
                      onClick={() => onProbeHarness(viewedHarness.id)}
                    >
                      <RefreshCw size={12} className={viewedProbing ? 'motion-safe:animate-spin' : ''}/>
                    </Button>
                  )}
                </div>

                <div className="model-picker-list">
                  {viewedProbing && !filteredModels.length ? (
                    <div className="model-picker-empty inline-flex items-center gap-2">
                      <LoaderCircle size={13} className="motion-safe:animate-spin"/>
                      <span>{t('model.discovering')}</span>
                    </div>
                  ) : filteredModels.length > 0 ? (
                    filteredModels.map(m => {
                      const active =
                        selectedHarness?.id === viewedHarness.id &&
                        (selectedModel ? selectedModel === m.id : viewedProbe?.current_model === m.id)
                      const starred = isFav(viewedHarness.id, m.id)
                      const displayName = formatModelName(m.id, m.name)
                      return (
                        <div key={m.id} className="model-row-wrap" data-active={active}>
                          <button
                            type="button"
                            className="model-row"
                            title={m.description || m.id}
                            onClick={() => chooseModel(viewedHarness.id, m.id)}
                          >
                            <ModelIcon vendor={m.vendor} modelId={m.id} modelName={displayName} harnessId={viewedHarness.id} size={15}/>
                            <span className="truncate">{displayName}</span>
                            {m.group && <span className="model-group-tag">{m.group}</span>}
                            {active && <Check size={13} className="ml-auto shrink-0 text-primary"/>}
                          </button>
                          <Button
                            type="button"
                            size="icon-xs"
                            variant="ghost"
                            aria-label={starred ? t('model.unstar', { name: displayName }) : t('model.star', { name: displayName })}
                            className={cn('model-star-btn', starred && 'is-starred text-warning')}
                            onClick={() => onToggleFavorite(viewedHarness.id, m.id, displayName)}
                          >
                            <Star size={12} className={starred ? 'fill-current' : ''}/>
                          </Button>
                        </div>
                      )
                    })
                  ) : needle ? (
                    <p className="model-picker-empty">{t('model.noMatchQuery', { query: query.trim() })}</p>
                  ) : (
                    <div className="model-picker-status-box">
                      {viewedProbe?.auth_required ? (
                        <>
                          <p className="text-xs font-medium text-warning">{t('model.signInRequired')}</p>
                          <p className="text-xs text-muted-foreground">
                            {viewedProbe.reason || t('model.authHint')}
                          </p>
                          {setupHint.login && <code className="model-setup-code">{setupHint.login}</code>}
                        </>
                      ) : viewedInstalled === false || (viewedProbe && !viewedProbe.available) ? (
                        <>
                          <p className="text-xs font-medium text-muted-foreground">
                            {viewedInstalled === false ? t('model.notFoundOnPath') : t('model.unavailable')}
                          </p>
                          {viewedProbe?.reason && <p className="text-xs text-subtle-foreground">{viewedProbe.reason}</p>}
                          {setupHint.install && <code className="model-setup-code">{setupHint.install}</code>}
                        </>
                      ) : (
                        <>
                          <button
                            type="button"
                            className="model-row rounded-md"
                            data-active={selectedHarness?.id === viewedHarness.id && !selectedModel}
                            onClick={() => chooseModel(viewedHarness.id, '')}
                          >
                            <HarnessIcon id={viewedHarness.id} size={15}/>
                            <span className="truncate">{t('model.defaultAgent', { agent: shortHarnessName(viewedHarness) })}</span>
                            {selectedHarness?.id === viewedHarness.id && !selectedModel && (
                              <Check size={13} className="ml-auto shrink-0 text-primary"/>
                            )}
                          </button>
                          {viewedProbe?.reason && (
                            <p className="px-1.5 text-xs text-subtle-foreground">{viewedProbe.reason}</p>
                          )}
                        </>
                      )}
                    </div>
                  )}
                </div>

                {viewedInstalled !== false && !viewedProbe?.auth_required && (
                  <div className="model-custom-row">
                    <input
                      type="text"
                      aria-label={t('model.customModelId')}
                      placeholder={t('model.customModelPlaceholder')}
                      value={customModel}
                      onChange={e => setCustomModel(e.target.value)}
                      onKeyDown={e => {
                        if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
                        if (e.key === 'Enter' && customModel.trim()) {
                          e.preventDefault()
                          chooseModel(viewedHarness.id, customModel.trim())
                        }
                      }}
                    />
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      disabled={!customModel.trim()}
                      onClick={() => chooseModel(viewedHarness.id, customModel.trim())}
                    >
                      {t('model.use')}
                    </Button>
                  </div>
                )}
              </>
            ) : null}
          </div>

          {hasThinkingColumn && (
            <div className="model-picker-thinking" aria-label={t('model.thinkingLevel')}>
              <div className="model-picker-thinking-head">
                <span>{t('model.thinkingLevel')}</span>
                <span className="truncate text-subtle-foreground">{viewedActiveModelName}</span>
              </div>
              <div className="model-picker-list">
                {thoughtLevels.map(level => {
                  const active = viewedActiveEffort === level.id
                  return (
                    <button
                      key={level.id}
                      type="button"
                      className="thinking-row"
                      data-active={active}
                      onClick={() => chooseEffort(level.id)}
                    >
                      <span className="truncate">{formatEffortName(level.id, level.name)}</span>
                      {active && <Check size={13} className="ml-auto shrink-0 text-primary"/>}
                    </button>
                  )
                })}
              </div>
            </div>
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}
