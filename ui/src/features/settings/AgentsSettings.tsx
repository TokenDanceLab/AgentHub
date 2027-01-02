import { useEffect, useRef, useState } from 'react'
import { Download, Plus, RefreshCw, Star, Trash2 } from 'lucide-react'
import { HarnessIcon, HarnessProbeInfo, harnessSetupHint, ModelIcon } from '@/components/HarnessIcon'
import { CopyButton } from '@/components/ai-elements/Message'
import type { FavoriteModel } from '@/components/ai-elements/ModelPicker'
import { Badge, Button, Input, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { api, type CustomHarnessProfile, type EnvironmentSettings, type Harness, type HarnessProbeResult } from '@/lib/api'
import { formatEffortName, formatModelName } from '@/lib/modelFormat'
import { formatShortcut } from '@/lib/platform'
import { cn } from '@/lib/utils'
import { useControls } from '@/features/shell/controls'
import { useI18n, type MessageKey } from '@/i18n'

function agentName(h: Harness): string {
  return (h.display_name || h.id).replace(/\s*\(ACP\)$/i, '')
}

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string

type InstallState =
  | { status: 'idle' }
  | { status: 'installing' }
  | { status: 'installed'; version: string }
  | { status: 'unavailable' }
  | { status: 'failed'; message: string }

const idleInstall: InstallState = { status: 'idle' }

function formatAge(probedAt: number, t: Translate): string {
  const sec = Math.max(0, Math.floor((Date.now() - probedAt) / 1000))
  if (sec < 60) return t('rail.time.now')
  const min = Math.floor(sec / 60)
  if (min < 60) return t('rail.time.m', { n: min })
  const hr = Math.floor(min / 60)
  if (hr < 24) return t('rail.time.h', { n: hr })
  const day = Math.floor(hr / 24)
  if (day < 30) return t('rail.time.d', { n: day })
  return t('rail.time.mo', { n: Math.floor(day / 30) })
}

export function AgentsSettings({
  envDefaults,
  demo,
  harnessStatus,
  probingHarnessId,
  favorites,
  onProbeHarness,
  onToggleFavorite,
}: {
  envDefaults: EnvironmentSettings
  demo: boolean
  harnessStatus: Record<string, HarnessProbeResult>
  probingHarnessId: string
  favorites: FavoriteModel[]
  onProbeHarness: (harnessId: string) => void
  onToggleFavorite: (harnessId: string, modelId: string, label?: string) => void
}) {
  const { snapshot, online, locked, submit, refresh } = useControls()
  const { t } = useI18n()
  const harnesses = snapshot?.harnesses ?? []
  const installed = snapshot?.harness_installed

  const [selectedId, setSelectedId] = useState(harnesses[0]?.id ?? '')
  const autoProbedRef = useRef<Set<string>>(new Set())
  const [addingAgent, setAddingAgent] = useState(false)
  const [installState, setInstallState] = useState<InstallState>(idleInstall)
  const [customName, setCustomName] = useState('')
  const [customId, setCustomId] = useState('')
  const [customProto, setCustomProto] = useState<'acp' | 'cli'>('acp')
  const [customExe, setCustomExe] = useState('')
  const [customArgs, setCustomArgs] = useState('')
  const [customAuthKeys, setCustomAuthKeys] = useState('')

  const activeHarness = harnesses.find(h => h.id === selectedId) ?? harnesses[0]

  const explicitEnabled = envDefaults.enabled_harnesses ?? []
  const isAgentEnabled = (id: string) => {
    if (explicitEnabled.length > 0) return explicitEnabled.includes(id)
    if (installed) return !!installed[id]
    return true
  }

  function probeOf(h: Harness): HarnessProbeResult | undefined {
    return harnessStatus[h.id] ?? snapshot?.harness_status?.[h.id]
  }

  function toggleAgentEnabled(id: string) {
    const base = explicitEnabled.length > 0
      ? explicitEnabled
      : harnesses.filter(h => (installed ? !!installed[h.id] : true)).map(h => h.id)
    const next = base.includes(id) ? base.filter(x => x !== id) : [...base, id]
    if (next.length === 0) return
    void submit(async () => {
      await api.updateEnvironmentSettings({ ...envDefaults, enabled_harnesses: next })
    })
  }

  async function saveCustomAgent(e: React.FormEvent) {
    e.preventDefault()
    const displayName = customName.trim()
    const slug = customId.trim() || displayName.toLowerCase().replace(/[^a-z0-9._-]+/g, '-').replace(/^-+|-+$/g, '')
    const executable = customExe.trim()
    if (!slug || !executable) return
    const nextProfile: CustomHarnessProfile = {
      id: slug,
      display_name: displayName || slug,
      protocol: customProto,
      executable,
      args: customArgs.trim() ? customArgs.trim().split(/\s+/) : [],
      auth_env_keys: customAuthKeys.trim() ? customAuthKeys.split(',').map(s => s.trim()).filter(Boolean) : [],
      ...(customProto === 'cli' ? { prompt_mode: 'arg', output_format: 'stream-json' } : {}),
      custom: true,
    }
    const updatedCustom = [...(envDefaults.custom_harnesses ?? []).filter(c => c.id !== slug), nextProfile]
    const updatedEnabled = envDefaults.enabled_harnesses?.length
      ? [...new Set([...envDefaults.enabled_harnesses, slug])]
      : envDefaults.enabled_harnesses
    const ok = await submit(async () => {
      await api.updateEnvironmentSettings({
        ...envDefaults,
        enabled_harnesses: updatedEnabled,
        custom_harnesses: updatedCustom,
      })
    })
    if (ok) {
      setCustomName('')
      setCustomId('')
      setCustomExe('')
      setCustomArgs('')
      setCustomAuthKeys('')
      setAddingAgent(false)
      setSelectedId(slug)
    }
  }

  function removeCustomAgent(id: string) {
    const updatedCustom = (envDefaults.custom_harnesses ?? []).filter(c => c.id !== id)
    const updatedEnabled = envDefaults.enabled_harnesses?.filter(x => x !== id)
    if (activeHarness?.id === id) {
      setSelectedId(harnesses.find(h => h.id !== id)?.id ?? '')
    }
    void submit(async () => {
      await api.updateEnvironmentSettings({
        ...envDefaults,
        enabled_harnesses: updatedEnabled,
        custom_harnesses: updatedCustom,
      })
    })
  }

  async function installOfficialPackage() {
    setInstallState({ status: 'installing' })
    try {
      const result = await api.installHarness('tokendance-code')
      if (!result.installed) {
        setInstallState({ status: 'unavailable' })
        return
      }
      setInstallState({ status: 'installed', version: result.version ?? '' })
      await refresh()
      onProbeHarness('tokendance-code')
    } catch (error) {
      setInstallState({ status: 'failed', message: error instanceof Error ? error.message : String(error) })
    }
  }

  const activeProbe = activeHarness ? probeOf(activeHarness) : undefined
  const activeOnPath = activeHarness ? installed?.[activeHarness.id] : undefined
  const activeEnabled = activeHarness ? isAgentEnabled(activeHarness.id) : false
  const activeChecking = activeHarness ? probingHarnessId === activeHarness.id : false
  const activeProbedAt = activeProbe?.probed_at && activeProbe.probed_at > 0 ? activeProbe.probed_at : 0
  const activeLocalConfigOnly = !!activeProbe?.available && activeProbedAt === 0 && activeProbe?.reason === 'local_config'

  // Selective on-demand discovery: auto-probe ONLY the currently viewed installed agent once,
  // matching ModelPicker behavior without bulk-probing unselected siblings.
  useEffect(() => {
    if (!online || !activeHarness) return
    if (activeOnPath === false || activeProbe || probingHarnessId) return
    if (autoProbedRef.current.has(activeHarness.id)) return
    autoProbedRef.current.add(activeHarness.id)
    onProbeHarness(activeHarness.id)
  }, [online, activeHarness?.id, activeOnPath, activeProbe, probingHarnessId, onProbeHarness])
  useEffect(() => { setInstallState(idleInstall) }, [activeHarness?.id])
  const activeHint = activeHarness ? harnessSetupHint(activeHarness) : {}
  const mcpSnippets = [
    {
      id: 'claude',
      label: t('settings.agents.mcpClaude'),
      command: 'claude mcp add agenthub -- agenthub mcp --thread <thread-id>',
    },
    {
      id: 'codex',
      label: t('settings.agents.mcpCodex'),
      command: 'codex mcp add agenthub -- agenthub mcp --thread <thread-id>',
    },
  ]
  const activeInstall = activeHint.install
  const activeAuthHint = activeHint.login
  const activeCustomProfile = activeHarness?.custom
    ? envDefaults.custom_harnesses?.find(c => c.id === activeHarness.id)
    : undefined

  return (
    <div>
      <header className="settings-header">
        <div className="flex items-start justify-between gap-3">
          <div>
            <h1>{t('settings.agents')}</h1>
            <p>{t('settings.agentsDesc')}</p>
          </div>
          {!demo && (
            <Button
              type="button"
              size="sm"
              variant="secondary"
              disabled={locked || !online}
              onClick={() => setAddingAgent(v => !v)}
            >
              <Plus size={13}/> {t('settings.agents.addCustom')}
            </Button>
          )}
        </div>
      </header>

      {addingAgent && (
        <form className="custom-agent-form" onSubmit={e => void saveCustomAgent(e)}>
          <div className="settings-group-head">
            <h2>{t('settings.agents.newCustomTitle')}</h2>
            <p>{t('settings.agents.newCustomDesc')}</p>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="settings-field">
              <label htmlFor="custom-agent-name">{t('rail.displayName')}</label>
              <Input
                id="custom-agent-name"
                value={customName}
                onChange={e => setCustomName(e.target.value)}
                placeholder={t('settings.agents.namePlaceholder')}
                required
              />
            </div>
            <div className="settings-field">
              <label htmlFor="custom-agent-id">{t('settings.agents.idOptional')}</label>
              <Input
                id="custom-agent-id"
                className="font-mono text-xs"
                value={customId}
                onChange={e => setCustomId(e.target.value)}
                placeholder={t('settings.agents.idPlaceholder')}
              />
            </div>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="settings-field">
              <label>{t('settings.agents.protocol')}</label>
              <Select value={customProto} onValueChange={v => setCustomProto(v as 'acp' | 'cli')}>
                <SelectTrigger className="w-full"><SelectValue/></SelectTrigger>
                <SelectContent>
                  <SelectItem value="acp">{t('settings.agents.protoAcp')}</SelectItem>
                  <SelectItem value="cli">{t('settings.agents.protoCli')}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="settings-field sm:col-span-2">
              <label htmlFor="custom-agent-exe">{t('settings.agents.executable')}</label>
              <Input
                id="custom-agent-exe"
                className="font-mono text-xs"
                value={customExe}
                onChange={e => setCustomExe(e.target.value)}
                placeholder={t('settings.agents.exePlaceholder')}
                required
              />
            </div>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="settings-field">
              <label htmlFor="custom-agent-args">{t('settings.agents.args')}</label>
              <Input
                id="custom-agent-args"
                className="font-mono text-xs"
                value={customArgs}
                onChange={e => setCustomArgs(e.target.value)}
                placeholder={customProto === 'acp' ? 'acp' : '-p --mode json {{prompt}}'}
              />
            </div>
            <div className="settings-field">
              <label htmlFor="custom-agent-env">{t('settings.agents.authEnvKeys')}</label>
              <Input
                id="custom-agent-env"
                className="font-mono text-xs"
                value={customAuthKeys}
                onChange={e => setCustomAuthKeys(e.target.value)}
                placeholder="OPENAI_API_KEY, OPENAI_BASE_URL"
              />
            </div>
          </div>
          <div className="settings-actions">
            <Button type="submit" size="sm" disabled={locked || !online || !customName.trim() || !customExe.trim()}>
              {t('settings.agents.saveAgent')}
            </Button>
            <Button type="button" size="sm" variant="ghost" onClick={() => setAddingAgent(false)}>
              {t('review.cancel')}
            </Button>
          </div>
        </form>
      )}

      <div className="settings-group">
        <div className="agents-split-card">
          <div className="agents-master" role="tablist" aria-label={t('settings.agents')}>
            {harnesses.map(h => {
              const probe = probeOf(h)
              const onPath = installed?.[h.id]
              const enabled = isAgentEnabled(h.id)
              const checking = probingHarnessId === h.id
              const ready = !!probe?.available && !probe.auth_required
              const needsAuth = !!probe?.available && !!probe.auth_required
              const dotState = !enabled
                ? 'disabled'
                : checking
                  ? 'checking'
                  : ready
                    ? 'ready'
                    : needsAuth
                      ? 'signin'
                      : probe && !probe.available
                        ? 'unavailable'
                        : onPath === false
                          ? 'missing'
                          : 'installed'
              const statusText = !enabled
                ? t('settings.agents.disabled')
                : checking
                  ? t('model.checking')
                  : ready
                    ? probe?.models?.length
                      ? t('settings.agents.modelsCount', { count: probe.models.length })
                      : t('status.ready')
                    : needsAuth
                      ? t('settings.agents.signIn')
                      : probe && !probe.available
                        ? t('model.unavailable')
                        : onPath === false
                          ? t('settings.agents.notOnPath')
                          : t('settings.agents.installed')
              const active = h.id === activeHarness?.id
              return (
                <button
                  key={h.id}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  data-active={active}
                  className="agents-master-item"
                  onClick={() => setSelectedId(h.id)}
                >
                  <HarnessIcon id={h.id} size={18}/>
                  <span className="min-w-0 flex-1 text-left">
                    <span className="flex items-center gap-1.5 min-w-0">
                      <span className="truncate font-medium text-xs text-foreground">{agentName(h)}</span>
                      {probe?.version && (
                        <span className="shrink-0 text-[10px] text-subtle-foreground">{probe.version}</span>
                      )}
                    </span>
                    <span className="mt-0.5 inline-flex items-center gap-1.5 text-[11px] text-muted-foreground truncate">
                      <span className="agents-status-dot" data-state={dotState}/>
                      <span className="truncate">{statusText}</span>
                    </span>
                  </span>
                </button>
              )
            })}
          </div>

          {activeHarness && (
            <div className="agents-detail">
              <div className="agents-detail-head">
                <div className="flex items-center gap-2.5 min-w-0">
                  <HarnessIcon id={activeHarness.id} size={22}/>
                  <div className="min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <strong className="text-sm font-medium text-foreground truncate">{agentName(activeHarness)}</strong>
                      {activeHarness.protocol && <Badge variant="outline">{activeHarness.protocol.toUpperCase()}</Badge>}
                      {activeHarness.custom && <Badge variant="secondary">{t('settings.agents.customBadge')}</Badge>}
                      {!activeEnabled && <Badge variant="outline">{t('settings.agents.disabled')}</Badge>}
                      {activeEnabled && activeProbe?.available && !activeProbe.auth_required && (
                        <Badge variant="success">{t('status.ready')}</Badge>
                      )}
                      {activeEnabled && activeProbe?.available && activeProbe.auth_required && (
                        <Badge variant="warning">{t('settings.agents.signIn')}</Badge>
                      )}
                      {activeEnabled && activeProbe && !activeProbe.available && (
                        <Badge variant="destructive">{t('model.unavailable')}</Badge>
                      )}
                      {activeEnabled && !activeProbe && activeOnPath === true && (
                        <Badge variant="secondary">{t('settings.agents.installed')}</Badge>
                      )}
                      {activeEnabled && !activeProbe && activeOnPath === false && (
                        <Badge variant="outline">{t('settings.agents.notOnPath')}</Badge>
                      )}
                    </div>
                    {(activeProbe?.version || activeProbedAt > 0 || activeLocalConfigOnly) && (
                      <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-subtle-foreground">
                        {activeProbe?.version && <span>{activeProbe.version}</span>}
                        {activeProbedAt > 0 && (
                          <Badge variant="secondary" className="text-[10px]">
                            {t('settings.agents.cachedAt', { age: formatAge(activeProbedAt, t) })}
                          </Badge>
                        )}
                        {activeLocalConfigOnly && <span>{t('settings.agents.localConfigOnly')}</span>}
                      </div>
                    )}
                  </div>
                </div>

                <div className="flex items-center gap-2 shrink-0">
                  <Button
                    type="button"
                    size="xs"
                    variant="secondary"
                    disabled={!online || !!probingHarnessId}
                    onClick={() => onProbeHarness(activeHarness.id)}
                  >
                    <RefreshCw size={12} className={activeChecking ? 'motion-safe:animate-spin' : ''}/>
                    {activeChecking ? t('model.checking') : activeProbe ? t('settings.agents.recheck') : t('settings.agents.check')}
                  </Button>
                  {activeHarness.custom && (
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      aria-label={t('settings.agents.deleteCustom', { name: agentName(activeHarness) })}
                      disabled={locked || !online}
                      onClick={() => removeCustomAgent(activeHarness.id)}
                    >
                      <Trash2 size={12}/>
                    </Button>
                  )}
                  <button
                    type="button"
                    role="switch"
                    aria-checked={activeEnabled}
                    aria-label={t('settings.agents.showInPicker', { name: agentName(activeHarness) })}
                    title={t('settings.agents.enabledInPickerDesc')}
                    disabled={locked || !online}
                    className="settings-switch"
                    onClick={() => toggleAgentEnabled(activeHarness.id)}
                  >
                    <span className="settings-switch-thumb"/>
                  </button>
                </div>
              </div>

              <div key={activeHarness.id} className="agents-detail-body">
                <div className="settings-card-row">
                  <div className="min-w-0 flex-1">
                    <p role="status" className="text-xs text-muted-foreground">
                      {!online
                        ? t('nav.offline')
                        : activeChecking
                          ? t('settings.agents.discoveringLevels')
                          : activeProbe
                            ? <HarnessProbeInfo result={activeLocalConfigOnly ? { ...activeProbe, reason: '' } : activeProbe}/>
                            : activeOnPath === false
                              ? t('settings.agents.exeNotFound')
                              : t('settings.agents.installedHint')}
                    </p>
                  </div>
                </div>

                {activeHarness.id === 'tokendance-code' && activeOnPath === false && !demo && (
                  <div className="settings-card-row">
                    <div className="min-w-0 flex-1">
                      <p className="text-xs font-medium text-foreground">{t('settings.agents.officialPackage')}</p>
                      <p className="mt-1 text-xs text-muted-foreground">{t('settings.agents.officialPackageDesc')}</p>
                      <div className="mt-2">
                        <Button
                          type="button"
                          size="xs"
                          variant="secondary"
                          disabled={!online || locked || installState.status === 'installing'}
                          onClick={() => void installOfficialPackage()}
                        >
                          <Download size={12}/>
                          {installState.status === 'installing' ? t('settings.agents.installingPackage') : t('settings.agents.downloadPackage')}
                        </Button>
                      </div>
                      {installState.status === 'installed' && (
                        <p role="status" className="mt-2 text-xs text-muted-foreground">
                          {t('settings.agents.packageInstalled', { version: installState.version })}
                        </p>
                      )}
                      {installState.status === 'unavailable' && (
                        <p role="status" className="mt-2 text-xs text-muted-foreground">{t('settings.agents.packageUnavailable')}</p>
                      )}
                      {installState.status === 'failed' && (
                        <p role="status" className="mt-2 text-xs text-muted-foreground">
                          {t('settings.agents.packageFailed', { message: installState.message })}
                        </p>
                      )}
                    </div>
                  </div>
                )}

                {(activeInstall || activeAuthHint) && (
                  <div className="settings-card-row">
                    <div className="min-w-0 flex-1 flex flex-col gap-2.5">
                      {activeInstall && (
                        <div>
                          <p className="text-xs font-medium text-foreground">
                            {activeHarness.id === 'tokendance-code' && activeOnPath === false
                              ? t('settings.agents.installFromSource')
                              : t('settings.agents.setupCommand')}
                          </p>
                          <div className="agent-setup-strip mt-1.5">
                            <code className="min-w-0 flex-1 truncate" title={activeInstall}>{activeInstall}</code>
                            <CopyButton
                              value={activeInstall}
                              label={t('settings.agents.copySetupCommand', { name: agentName(activeHarness) })}
                            />
                          </div>
                        </div>
                      )}
                      {activeAuthHint && (
                        <div>
                          <p className="text-xs font-medium text-foreground">{t('settings.agents.authHint')}</p>
                          <div className="agent-setup-strip mt-1.5">
                            <code className="min-w-0 flex-1 truncate" title={activeAuthHint}>{activeAuthHint}</code>
                            <CopyButton
                              value={activeAuthHint}
                              label={t('settings.agents.copyAuthHint', { name: agentName(activeHarness) })}
                            />
                          </div>
                        </div>
                      )}
                    </div>
                  </div>
                )}

                {activeHint.config_path && (
                  <div className="settings-card-row">
                    <div className="min-w-0 flex-1">
                      <p className="text-xs font-medium text-foreground">{t('settings.agents.configPath')}</p>
                      <p className="mt-1 font-mono text-xs text-muted-foreground break-all">{activeHint.config_path}</p>
                    </div>
                  </div>
                )}

                {activeCustomProfile && (
                  <div className="settings-card-row">
                    <div className="min-w-0 flex-1">
                      <p className="text-xs font-medium text-foreground">{t('settings.agents.launchConfig')}</p>
                      <p className="mt-1 font-mono text-xs text-muted-foreground break-all">
                        {[activeCustomProfile.executable, ...(activeCustomProfile.args ?? [])].join(' ')}
                      </p>
                      {!!activeCustomProfile.auth_env_keys?.length && (
                        <p className="mt-1 font-mono text-[11px] text-subtle-foreground break-all">
                          {activeCustomProfile.auth_env_keys.join(', ')}
                        </p>
                      )}
                    </div>
                  </div>
                )}

                {activeChecking && !activeProbe?.models?.length && (
                  <div className="settings-card-row">
                    <div className="min-w-0 flex-1">
                      <p className="text-xs font-medium text-foreground">{t('settings.agents.discoveredModels')}</p>
                      <div className="ah-skeleton-stack" aria-hidden="true">
                        <div className="ah-skeleton"/>
                        <div className="ah-skeleton ah-skeleton-sm"/>
                        <div className="ah-skeleton"/>
                      </div>
                    </div>
                  </div>
                )}

                {!!activeProbe?.models?.length && (
                  <div className="settings-card-row">
                    <div className="min-w-0 flex-1">
                      <p className="text-xs font-medium text-foreground">{t('settings.agents.discoveredModels')}</p>
                      <p className="mt-0.5 text-xs text-muted-foreground">{t('settings.agents.discoveredModelsDesc')}</p>
                      {!!activeProbe.thought_levels?.length && (
                        <div className="mt-2 flex flex-wrap items-center gap-1.5">
                          <span className="text-[11px] text-subtle-foreground">{t('model.thinkingLevel')}:</span>
                          {activeProbe.thought_levels.map(level => (
                            <Badge key={level.id} variant="outline">{formatEffortName(level.id, level.name)}</Badge>
                          ))}
                        </div>
                      )}
                      <div className="agents-models-grid mt-2">
                        {activeProbe.models.map(m => {
                          const displayName = formatModelName(m.id, m.name)
                          const starred = favorites.some(f => f.harnessId === activeHarness.id && f.modelId === m.id)
                          return (
                            <div key={m.id} className="agents-model-item" data-active={starred}>
                              <ModelIcon
                                vendor={m.vendor}
                                modelId={m.id}
                                modelName={displayName}
                                harnessId={activeHarness.id}
                                size={15}
                              />
                              <span className="truncate text-xs text-foreground" title={m.description || m.id}>
                                {displayName}
                              </span>
                              <Button
                                type="button"
                                size="icon-xs"
                                variant="ghost"
                                className={cn('ml-auto shrink-0', starred && 'text-warning')}
                                aria-label={starred
                                  ? t('model.unstar', { name: displayName })
                                  : t('model.star', { name: displayName })}
                                onClick={() => onToggleFavorite(activeHarness.id, m.id, displayName)}
                              >
                                <Star size={12} className={starred ? 'fill-current' : ''}/>
                              </Button>
                            </div>
                          )
                        })}
                      </div>
                    </div>
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      </div>

      <div className="settings-group">
        <div className="settings-group-head">
          <h2>{t('settings.agents.pinnedFavorites')}</h2>
          <p>{t('settings.agents.pinnedFavoritesDesc')}</p>
        </div>
        <div className="settings-card">
          {!favorites.length ? (
            <p className="p-3 text-xs text-muted-foreground">{t('settings.agents.noFavorites')}</p>
          ) : (
            <div className="favorites-list">
              {favorites.map((fav, idx) => (
                <div key={`${fav.harnessId}:${fav.modelId}`} className="favorite-item">
                  <ModelIcon modelId={fav.modelId} modelName={fav.label} harnessId={fav.harnessId} size={15}/>
                  <span className="font-medium text-xs truncate">{formatModelName(fav.modelId, fav.label)}</span>
                  <span className="text-xs text-subtle-foreground truncate">{fav.harnessId}</span>
                  {idx < 9 && <kbd className="shortcut-kbd ml-auto">{formatShortcut('Mod', String(idx + 1))}</kbd>}
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    aria-label={t('model.removeFavorite', { name: formatModelName(fav.modelId, fav.label) })}
                    onClick={() => onToggleFavorite(fav.harnessId, fav.modelId, fav.label)}
                  >
                    <Trash2 size={12}/>
                  </Button>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      <div className="settings-group">
        <div className="settings-group-head">
          <h2>{t('settings.agents.mcpTitle')}</h2>
          <p>{t('settings.agents.mcpDesc')}</p>
        </div>
        <div className="settings-card">
          {mcpSnippets.map(snippet => (
            <div key={snippet.id} className="settings-card-row settings-card-row-stack">
              <span className="settings-row-title">{snippet.label}</span>
              <div className="agent-setup-strip">
                <code className="min-w-0 flex-1 truncate" title={snippet.command}>{snippet.command}</code>
                <CopyButton
                  value={snippet.command}
                  label={t('settings.agents.copyMcpCommand', { name: snippet.label })}
                />
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
