import { useState } from 'react'
import { Plus, RefreshCw, Trash2 } from 'lucide-react'
import { HarnessIcon, HarnessProbeInfo, harnessSetupHint, ModelIcon } from '@/components/HarnessIcon'
import { CopyButton } from '@/components/ai-elements/Message'
import type { FavoriteModel } from '@/components/ai-elements/ModelPicker'
import { Badge, Button, Input, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { api, type CustomHarnessProfile, type EnvironmentSettings, type HarnessProbeResult } from '@/lib/api'
import { formatModelName } from '@/lib/modelFormat'
import { useControls } from '@/features/shell/controls'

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
  const { snapshot, online, locked, submit } = useControls()
  const harnesses = snapshot?.harnesses ?? []
  const installed = snapshot?.harness_installed

  const [addingAgent, setAddingAgent] = useState(false)
  const [customName, setCustomName] = useState('')
  const [customId, setCustomId] = useState('')
  const [customProto, setCustomProto] = useState<'acp' | 'cli'>('acp')
  const [customExe, setCustomExe] = useState('')
  const [customArgs, setCustomArgs] = useState('')
  const [customAuthKeys, setCustomAuthKeys] = useState('')

  const explicitEnabled = envDefaults.enabled_harnesses ?? []
  const isAgentEnabled = (id: string) => {
    if (explicitEnabled.length > 0) return explicitEnabled.includes(id)
    if (installed) return !!installed[id]
    return true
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
    }
  }

  function removeCustomAgent(id: string) {
    const updatedCustom = (envDefaults.custom_harnesses ?? []).filter(c => c.id !== id)
    const updatedEnabled = envDefaults.enabled_harnesses?.filter(x => x !== id)
    void submit(async () => {
      await api.updateEnvironmentSettings({
        ...envDefaults,
        enabled_harnesses: updatedEnabled,
        custom_harnesses: updatedCustom,
      })
    })
  }

  return (
    <div>
      <header className="settings-header">
        <div className="flex items-start justify-between gap-3">
          <div>
            <h1>Agents &amp; Models</h1>
            <p>
              Selectively connect local coding agents. AgentHub checks PATH passively and only probes an agent when you select or check it.
            </p>
          </div>
          {!demo && (
            <Button
              type="button"
              size="sm"
              variant="secondary"
              disabled={locked || !online}
              onClick={() => setAddingAgent(v => !v)}
            >
              <Plus size={13}/> Add custom agent
            </Button>
          )}
        </div>
      </header>

      {addingAgent && (
        <form className="custom-agent-form" onSubmit={e => void saveCustomAgent(e)}>
          <div className="settings-group-head">
            <h2>New custom agent</h2>
            <p>Register any local ACP or CLI agent immediately without restarting AgentHub.</p>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="settings-field">
              <label htmlFor="custom-agent-name">Display name</label>
              <Input
                id="custom-agent-name"
                value={customName}
                onChange={e => setCustomName(e.target.value)}
                placeholder="e.g. DeepSeek CLI"
                required
              />
            </div>
            <div className="settings-field">
              <label htmlFor="custom-agent-id">ID (optional)</label>
              <Input
                id="custom-agent-id"
                className="font-mono text-xs"
                value={customId}
                onChange={e => setCustomId(e.target.value)}
                placeholder="auto-generated slug"
              />
            </div>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="settings-field">
              <label>Protocol</label>
              <Select value={customProto} onValueChange={v => setCustomProto(v as 'acp' | 'cli')}>
                <SelectTrigger className="w-full"><SelectValue/></SelectTrigger>
                <SelectContent>
                  <SelectItem value="acp">ACP (interactive)</SelectItem>
                  <SelectItem value="cli">CLI (stream-json)</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="settings-field sm:col-span-2">
              <label htmlFor="custom-agent-exe">Executable</label>
              <Input
                id="custom-agent-exe"
                className="font-mono text-xs"
                value={customExe}
                onChange={e => setCustomExe(e.target.value)}
                placeholder="e.g. my-agent or C:\Tools\agent.exe"
                required
              />
            </div>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="settings-field">
              <label htmlFor="custom-agent-args">Arguments (space-separated)</label>
              <Input
                id="custom-agent-args"
                className="font-mono text-xs"
                value={customArgs}
                onChange={e => setCustomArgs(e.target.value)}
                placeholder={customProto === 'acp' ? 'acp' : '-p --mode json {{prompt}}'}
              />
            </div>
            <div className="settings-field">
              <label htmlFor="custom-agent-env">Auth env keys (comma-separated)</label>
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
              Save agent
            </Button>
            <Button type="button" size="sm" variant="ghost" onClick={() => setAddingAgent(false)}>
              Cancel
            </Button>
          </div>
        </form>
      )}

      <div className="settings-group">
        {harnesses.map(h => {
          const probe = harnessStatus[h.id] ?? snapshot?.harness_status?.[h.id]
          const onPath = installed?.[h.id]
          const enabled = isAgentEnabled(h.id)
          const checking = probingHarnessId === h.id
          const hint = harnessSetupHint(h)
          const command = probe?.auth_required ? hint.login : onPath === false ? hint.install : undefined
          return (
            <div key={h.id} className="agent-card">
              <div className="agent-card-top">
                <div className="flex items-center gap-2.5 min-w-0">
                  <HarnessIcon id={h.id} size={20}/>
                  <div className="min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <strong className="text-sm font-medium">{h.display_name || h.id}</strong>
                      {h.protocol && <Badge variant="outline">{h.protocol.toUpperCase()}</Badge>}
                      {h.custom && <Badge variant="secondary">Custom</Badge>}
                      {probe?.available && !probe.auth_required && <Badge variant="success">Ready</Badge>}
                      {probe?.available && probe.auth_required && <Badge variant="warning">Sign in</Badge>}
                      {probe && !probe.available && <Badge variant="destructive">Unavailable</Badge>}
                      {!probe && onPath === true && <Badge variant="secondary">Installed</Badge>}
                      {!probe && onPath === false && <Badge variant="outline">Not on PATH</Badge>}
                    </div>
                    <p role="status" className="mt-1 text-xs text-muted-foreground">
                      {!online
                        ? 'Offline'
                        : checking
                          ? 'Discovering models and thinking levels…'
                          : probe
                            ? <HarnessProbeInfo result={probe}/>
                            : onPath === false
                              ? 'Executable not found on PATH.'
                              : 'Installed locally. Click Check or pick it in the composer to discover models.'}
                    </p>
                    {hint.config_path && (
                      <p className="mt-1 text-xs text-subtle-foreground font-mono">{hint.config_path}</p>
                    )}
                  </div>
                </div>

                <div className="flex items-center gap-2 shrink-0">
                  <Button
                    type="button"
                    size="xs"
                    variant="secondary"
                    disabled={!online || !!probingHarnessId}
                    onClick={() => onProbeHarness(h.id)}
                  >
                    <RefreshCw size={12} className={checking ? 'motion-safe:animate-spin' : ''}/>
                    {checking ? 'Checking…' : probe ? 'Recheck' : 'Check'}
                  </Button>
                  {h.custom && (
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      aria-label={`Delete custom agent ${h.display_name || h.id}`}
                      disabled={locked || !online}
                      onClick={() => removeCustomAgent(h.id)}
                    >
                      <Trash2 size={12}/>
                    </Button>
                  )}
                  <button
                    type="button"
                    role="switch"
                    aria-checked={enabled}
                    aria-label={`Show ${h.display_name || h.id} in model picker`}
                    disabled={locked || !online}
                    className="settings-switch"
                    onClick={() => toggleAgentEnabled(h.id)}
                  >
                    <span className="settings-switch-thumb"/>
                  </button>
                </div>
              </div>

              {command && (
                <div className="agent-setup-strip">
                  <code className="truncate">{command}</code>
                  <CopyButton value={command} label={`Copy setup command for ${h.display_name || h.id}`}/>
                </div>
              )}
            </div>
          )
        })}
      </div>

      <div className="settings-group">
        <div className="settings-group-head">
          <h2>Pinned favorites</h2>
          <p>Star models in the composer picker to pin them here and switch with Ctrl+1–9.</p>
        </div>
        {!favorites.length ? (
          <p className="text-xs text-muted-foreground">No favorite models pinned yet.</p>
        ) : (
          <div className="favorites-list">
            {favorites.map((fav, idx) => (
              <div key={`${fav.harnessId}:${fav.modelId}`} className="favorite-item">
                <ModelIcon modelId={fav.modelId} modelName={fav.label} harnessId={fav.harnessId} size={15}/>
                <span className="font-medium text-xs truncate">{formatModelName(fav.modelId, fav.label)}</span>
                <span className="text-xs text-subtle-foreground truncate">{fav.harnessId}</span>
                {idx < 9 && <kbd className="shortcut-kbd ml-auto">Ctrl+{idx + 1}</kbd>}
                <Button
                  type="button"
                  size="icon-xs"
                  variant="ghost"
                  aria-label={`Remove ${formatModelName(fav.modelId, fav.label)} from favorites`}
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
  )
}
