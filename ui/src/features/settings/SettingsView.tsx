import { useEffect, useState } from 'react'
import {
  ArrowLeft, Check, Cpu, FolderGit2, FolderOpen, GitBranch, Info, Keyboard,
  Laptop, Moon, Plus, RefreshCw, Shield, Sliders, Sparkles, Sun, Terminal, Trash2,
} from 'lucide-react'
import { HarnessIcon, HarnessProbeInfo, harnessSetupHint, ModelIcon } from '@/components/HarnessIcon'
import { CopyButton } from '@/components/ai-elements/Message'
import type { FavoriteModel } from '@/components/ai-elements/ModelPicker'
import { Badge, Button, Input, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import {
  api, type CustomHarnessProfile, type EnvMode, type EnvironmentSettings, type HarnessProbeResult,
  type Project, type RuntimeMode,
} from '@/lib/api'
import { pickDirectory, type HostBootstrap } from '@/lib/host'
import { formatModelName } from '@/lib/modelFormat'
import { projectName } from '@/features/projects/ProjectsRail'
import { useControls } from '@/features/shell/controls'
import logo from '@/assets/agenthub-icon.svg'
import './settings.css'

export type SettingsSection = 'general' | 'agents' | 'shortcuts' | 'about' | 'project'

type Props = {
  section: SettingsSection
  onSectionChange: (next: SettingsSection) => void
  project?: Project
  host: HostBootstrap
  dark: boolean
  onSetDark: (dark: boolean) => void
  harnessStatus: Record<string, HarnessProbeResult>
  probingHarnessId: string
  favorites: FavoriteModel[]
  onProbeHarness: (harnessId: string) => void
  onToggleFavorite: (harnessId: string, modelId: string, label?: string) => void
  onOpenDirectory: (path: string) => void
  onOpenTerminal: (path: string) => void
  onLaunchDemo?: () => void
  onExitDemo?: () => void
  onClose: () => void
}

const shortcuts = [
  { group: 'Navigation', keys: ['Ctrl', 'K'], label: 'Open command palette' },
  { group: 'Navigation', keys: ['Ctrl', ','], label: 'Open settings' },
  { group: 'Navigation', keys: ['Ctrl', 'B'], label: 'Toggle sidebar' },
  { group: 'Navigation', keys: ['Ctrl', 'N'], label: 'New thread in active project' },
  { group: 'Navigation', keys: ['Ctrl', 'Shift', 'D'], label: 'Toggle changes inspector' },
  { group: 'Models', keys: ['Ctrl', '1–9'], label: 'Switch to pinned favorite model' },
  { group: 'Composer', keys: ['Enter'], label: 'Send message' },
  { group: 'Composer', keys: ['Shift', 'Enter'], label: 'Insert new line' },
  { group: 'Composer', keys: ['Esc'], label: 'Close settings or stop active run' },
]

export function SettingsView({
  section,
  onSectionChange,
  project,
  host,
  dark,
  onSetDark,
  harnessStatus,
  probingHarnessId,
  favorites,
  onProbeHarness,
  onToggleFavorite,
  onOpenDirectory,
  onOpenTerminal,
  onLaunchDemo,
  onExitDemo,
  onClose,
}: Props) {
  const { snapshot, online, locked, submit } = useControls()
  const desktop = host.mode === 'desktop'
  const harnesses = snapshot?.harnesses ?? []
  const installed = snapshot?.harness_installed
  const demo = harnesses.some(h => h.id === 'demo')

  const envDefaults: EnvironmentSettings = snapshot?.environment?.settings ?? {
    default_env_mode: 'local',
    worktree_root: '',
    branch_prefix: 'agenthub/',
    default_runtime_mode: 'auto_edit',
  }

  // General form state
  const [envMode, setEnvMode] = useState<EnvMode>(envDefaults.default_env_mode)
  const [runtimeMode, setRuntimeMode] = useState<RuntimeMode>(envDefaults.default_runtime_mode)
  const [worktreeRoot, setWorktreeRoot] = useState(envDefaults.worktree_root)
  const [branchPrefix, setBranchPrefix] = useState(envDefaults.branch_prefix || 'agenthub/')
  const [savedFlag, setSavedFlag] = useState(false)

  // Custom harness form state
  const [addingAgent, setAddingAgent] = useState(false)
  const [customName, setCustomName] = useState('')
  const [customId, setCustomId] = useState('')
  const [customProto, setCustomProto] = useState<'acp' | 'cli'>('acp')
  const [customExe, setCustomExe] = useState('')
  const [customArgs, setCustomArgs] = useState('')
  const [customAuthKeys, setCustomAuthKeys] = useState('')

  // Project form state
  const [projName, setProjName] = useState(project?.name ?? '')
  const [projEnvMode, setProjEnvMode] = useState<string>(project?.settings?.default_env_mode || 'inherit')
  const [projRuntimeMode, setProjRuntimeMode] = useState<string>(project?.settings?.default_runtime_mode || 'inherit')
  const [projWorktreeRoot, setProjWorktreeRoot] = useState(project?.settings?.worktree_root ?? '')
  const [projBranchPrefix, setProjBranchPrefix] = useState(project?.settings?.branch_prefix ?? '')
  const [projDefaultBranch, setProjDefaultBranch] = useState(project?.settings?.default_branch ?? '')
  const [projSaved, setProjSaved] = useState(false)

  useEffect(() => {
    setEnvMode(envDefaults.default_env_mode)
    setRuntimeMode(envDefaults.default_runtime_mode)
    setWorktreeRoot(envDefaults.worktree_root)
    setBranchPrefix(envDefaults.branch_prefix || 'agenthub/')
  }, [envDefaults.default_env_mode, envDefaults.default_runtime_mode, envDefaults.worktree_root, envDefaults.branch_prefix])

  useEffect(() => {
    if (!project) return
    setProjName(project.name)
    setProjEnvMode(project.settings?.default_env_mode || 'inherit')
    setProjRuntimeMode(project.settings?.default_runtime_mode || 'inherit')
    setProjWorktreeRoot(project.settings?.worktree_root ?? '')
    setProjBranchPrefix(project.settings?.branch_prefix ?? '')
    setProjDefaultBranch(project.settings?.default_branch ?? '')
    setProjSaved(false)
  }, [project?.project_id])

  const generalDirty =
    envMode !== envDefaults.default_env_mode ||
    runtimeMode !== envDefaults.default_runtime_mode ||
    worktreeRoot.trim() !== envDefaults.worktree_root ||
    (branchPrefix.trim() || 'agenthub/') !== (envDefaults.branch_prefix || 'agenthub/')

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
    const slug = (customId.trim() || displayName.toLowerCase().replace(/[^a-z0-9._-]+/g, '-').replace(/^-+|-+$/g, ''))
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
    const existingCustom = envDefaults.custom_harnesses ?? []
    const updatedCustom = [...existingCustom.filter(c => c.id !== slug), nextProfile]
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

  async function saveGeneral(e: React.FormEvent) {
    e.preventDefault()
    await submit(async () => {
      await api.updateEnvironmentSettings({
        default_env_mode: envMode,
        default_runtime_mode: runtimeMode,
        worktree_root: worktreeRoot.trim(),
        branch_prefix: branchPrefix.trim() || 'agenthub/',
        enabled_harnesses: envDefaults.enabled_harnesses,
        custom_harnesses: envDefaults.custom_harnesses,
      })
      setSavedFlag(true)
      window.setTimeout(() => setSavedFlag(false), 1800)
    })
  }

  async function saveProject(e: React.FormEvent) {
    e.preventDefault()
    if (!project) return
    await submit(async () => {
      await api.updateProject(project.project_id, {
        name: projName.trim() || undefined,
        settings: {
          default_env_mode: projEnvMode === 'inherit' ? '' : (projEnvMode as EnvMode),
          default_runtime_mode: projRuntimeMode === 'inherit' ? '' : (projRuntimeMode as RuntimeMode),
          worktree_root: projWorktreeRoot.trim(),
          branch_prefix: projBranchPrefix.trim(),
          default_branch: projDefaultBranch.trim(),
        },
      })
      setProjSaved(true)
      window.setTimeout(() => setProjSaved(false), 1800)
    })
  }

  async function browseDir(setter: (val: string) => void) {
    const picked = await pickDirectory('Choose worktree directory')
    if (picked) setter(picked)
  }

  const navItems: { id: SettingsSection; label: string; icon: typeof Sliders; badge?: string }[] = [
    ...(project ? [{ id: 'project' as const, label: projectName(project), icon: FolderGit2 }] : []),
    { id: 'general', label: 'General', icon: Sliders },
    { id: 'agents', label: 'Agents & Models', icon: Cpu, badge: String(harnesses.length) },
    { id: 'shortcuts', label: 'Shortcuts', icon: Keyboard },
    { id: 'about', label: 'About', icon: Info },
  ]

  return (
    <section aria-label="Settings" className="settings-shell">
      <nav aria-label="Settings sections" className="settings-nav">
        <button type="button" className="settings-back" onClick={onClose}>
          <ArrowLeft size={14}/>
          <span>Back to workbench</span>
        </button>

        <div className="settings-nav-list">
          {navItems.map(item => {
            const Icon = item.icon
            return (
              <button
                key={item.id}
                type="button"
                className="settings-nav-item"
                aria-current={section === item.id ? 'page' : undefined}
                onClick={() => onSectionChange(item.id)}
              >
                <Icon size={15}/>
                <span className="truncate flex-1">{item.label}</span>
                {item.badge && <span className="settings-nav-badge">{item.badge}</span>}
              </button>
            )
          })}
        </div>
      </nav>

      <div className="settings-content">
        <div className="settings-container">
          {section === 'general' && (
            <form onSubmit={e => void saveGeneral(e)}>
              <header className="settings-header">
                <h1>General</h1>
                <p>Configure default workspace behavior, appearance, and Git worktree storage.</p>
              </header>

              <div className="settings-group">
                <div className="settings-row">
                  <div className="settings-row-info">
                    <strong>Appearance</strong>
                    <p>Choose dark or light interface palette.</p>
                  </div>
                  <div className="settings-segmented" role="group" aria-label="Theme">
                    <button type="button" aria-pressed={dark} onClick={() => onSetDark(true)}>
                      <Moon size={13}/> Dark
                    </button>
                    <button type="button" aria-pressed={!dark} onClick={() => onSetDark(false)}>
                      <Sun size={13}/> Light
                    </button>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="settings-row-info">
                    <strong>Default workspace mode</strong>
                    <p>New threads in Git repositories default to in-place edits or isolated worktrees.</p>
                  </div>
                  <div className="settings-segmented" role="group" aria-label="Default workspace mode">
                    <button type="button" aria-pressed={envMode === 'local'} onClick={() => setEnvMode('local')}>
                      <Laptop size={13}/> Local
                    </button>
                    <button type="button" aria-pressed={envMode === 'worktree'} onClick={() => setEnvMode('worktree')}>
                      <GitBranch size={13}/> Worktree
                    </button>
                  </div>
                </div>
              </div>

              <div className="settings-group">
                <div className="settings-group-head">
                  <h2>Default autonomy</h2>
                  <p>Controls when agents pause to ask for permission during a turn.</p>
                </div>
                <div className="autonomy-grid" role="radiogroup" aria-label="Default autonomy">
                  {(
                    [
                      { id: 'supervised', title: 'Supervised', desc: 'Ask before edits and test commands.' },
                      { id: 'auto_edit', title: 'Auto-edit', desc: 'Allow workspace edits; ask on high-risk actions.' },
                      { id: 'full_access', title: 'Full access', desc: 'Autonomous execution inside workspace boundaries.' },
                    ] as const
                  ).map(opt => (
                    <button
                      key={opt.id}
                      type="button"
                      role="radio"
                      aria-checked={runtimeMode === opt.id}
                      className="autonomy-card"
                      onClick={() => setRuntimeMode(opt.id)}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="inline-flex items-center gap-1.5 font-medium text-sm">
                          <Shield size={13}/> {opt.title}
                        </span>
                        {runtimeMode === opt.id && <Check size={14} className="text-primary"/>}
                      </div>
                      <p>{opt.desc}</p>
                    </button>
                  ))}
                </div>
              </div>

              <div className="settings-group">
                <div className="settings-group-head">
                  <h2>Git worktrees</h2>
                  <p>Where isolated thread worktrees are created and how their branches are named.</p>
                </div>

                <div className="settings-field">
                  <label htmlFor="settings-wt-root">Worktree directory</label>
                  <div className="flex items-center gap-2">
                    <Input
                      id="settings-wt-root"
                      className="flex-1 font-mono text-xs"
                      value={worktreeRoot}
                      onChange={e => setWorktreeRoot(e.target.value)}
                      placeholder="Default (AgentHub data directory) or .worktrees"
                    />
                    {desktop && (
                      <Button type="button" size="sm" variant="secondary" onClick={() => void browseDir(setWorktreeRoot)}>
                        <FolderOpen size={14}/> Browse
                      </Button>
                    )}
                  </div>
                  <div className="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-subtle-foreground">
                    <span>Presets:</span>
                    <button type="button" className="preset-chip" onClick={() => setWorktreeRoot('')}>App data dir</button>
                    <button type="button" className="preset-chip" onClick={() => setWorktreeRoot('.worktrees')}>.worktrees (in-repo)</button>
                  </div>
                </div>

                <div className="settings-field">
                  <label htmlFor="settings-branch-prefix">Branch prefix</label>
                  <Input
                    id="settings-branch-prefix"
                    className="max-w-xs font-mono text-xs"
                    value={branchPrefix}
                    onChange={e => setBranchPrefix(e.target.value)}
                    placeholder="agenthub/"
                  />
                </div>
              </div>

              <div className="settings-actions">
                <Button type="submit" disabled={locked || !online || !generalDirty}>
                  Save changes
                </Button>
                {savedFlag && (
                  <span role="status" className="inline-flex items-center gap-1 text-xs text-success">
                    <Check size={13}/> Saved
                  </span>
                )}
              </div>
            </form>
          )}

          {section === 'agents' && (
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
          )}

          {section === 'shortcuts' && (
            <div>
              <header className="settings-header">
                <h1>Keyboard shortcuts</h1>
                <p>Navigate projects, switch favorite models, and review diffs without leaving the keyboard.</p>
              </header>

              {['Navigation', 'Models', 'Composer'].map(group => (
                <div key={group} className="settings-group">
                  <div className="settings-group-head">
                    <h2>{group}</h2>
                  </div>
                  <div className="shortcut-table">
                    {shortcuts.filter(s => s.group === group).map(item => (
                      <div key={item.label} className="shortcut-row">
                        <span>{item.label}</span>
                        <span className="shortcut-keys">
                          {item.keys.map(k => <kbd key={k} className="shortcut-kbd">{k}</kbd>)}
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          )}

          {section === 'about' && (
            <div>
              <header className="settings-header">
                <h1>About AgentHub</h1>
                <p>Local-first, multi-harness agentic development environment.</p>
              </header>

              <div className="about-hero">
                <img src={logo} alt="" width="40" height="40"/>
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <strong className="text-base font-semibold">AgentHub</strong>
                    <Badge variant="secondary">{host.appVersion || '0.1.0-rc.1'}</Badge>
                    {demo && <Badge variant="default">Demo</Badge>}
                  </div>
                  <p className="mt-0.5 text-xs text-muted-foreground">
                    TokenDanceLab · {desktop ? 'Native desktop host' : 'Browser workbench'}
                  </p>
                </div>
              </div>

              <div className="settings-group">
                <div className="settings-group-head">
                  <h2>Runtime diagnostics</h2>
                </div>
                <div className="diag-list">
                  <div className="diag-row">
                    <span className="diag-label">Engine</span>
                    <code className="diag-value">{host.baseURL || window.location.origin}</code>
                    <span className="text-xs text-muted-foreground">{online ? 'Connected' : 'Reconnecting'} · seq #{snapshot?.seq ?? 0}</span>
                  </div>
                  {desktop && host.dataDir && (
                    <div className="diag-row">
                      <span className="diag-label">Data directory</span>
                      <code className="diag-value truncate">{host.dataDir}</code>
                      <Button type="button" size="xs" variant="ghost" onClick={() => onOpenDirectory(host.dataDir!)}>
                        <FolderOpen size={13}/> Open
                      </Button>
                    </div>
                  )}
                </div>
              </div>

              {desktop && (
                <div className="settings-group">
                  <div className="settings-row">
                    <div className="settings-row-info">
                      <strong>Offline demo sandbox</strong>
                      <p>Explore threads, diffs, checks, and branch delivery in a disposable temp repository.</p>
                    </div>
                    {host.canExitDemo && onExitDemo ? (
                      <Button type="button" size="sm" variant="secondary" disabled={locked} onClick={onExitDemo}>
                        Exit demo
                      </Button>
                    ) : !demo && onLaunchDemo ? (
                      <Button type="button" size="sm" variant="secondary" disabled={locked} onClick={onLaunchDemo}>
                        <Sparkles size={13}/> Try offline demo
                      </Button>
                    ) : null}
                  </div>
                </div>
              )}
            </div>
          )}

          {section === 'project' && project && (
            <form onSubmit={e => void saveProject(e)}>
              <header className="settings-header">
                <div className="flex items-center gap-2">
                  <h1>{projectName(project)}</h1>
                  <Badge variant="outline">
                    {project.vcs.kind === 'git'
                      ? `Git${project.vcs.default_branch ? ' · ' + project.vcs.default_branch : ''}`
                      : project.vcs.kind === 'multi_repo'
                        ? `${project.vcs.repositories?.length ?? 0} repos`
                        : 'Plain folder'}
                  </Badge>
                </div>
                <p className="font-mono text-xs">{project.workspace_root}</p>
              </header>

              {desktop && (
                <div className="flex items-center gap-2 mb-6">
                  <Button type="button" size="sm" variant="secondary" onClick={() => onOpenDirectory(project.workspace_root)}>
                    <FolderOpen size={14}/> Open folder
                  </Button>
                  <Button type="button" size="sm" variant="secondary" onClick={() => onOpenTerminal(project.workspace_root)}>
                    <Terminal size={14}/> Open terminal
                  </Button>
                  {project.vcs.kind === 'none' && !demo && (
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      disabled={locked}
                      onClick={() => void submit(() => api.initProjectGit(project.project_id))}
                    >
                      <GitBranch size={14}/> Initialize Git
                    </Button>
                  )}
                </div>
              )}

              <div className="settings-group">
                <div className="settings-field">
                  <label htmlFor="proj-name">Display name</label>
                  <Input id="proj-name" value={projName} onChange={e => setProjName(e.target.value)} placeholder={project.name}/>
                </div>

                <div className="settings-field">
                  <label>Default workspace mode</label>
                  <Select value={projEnvMode} onValueChange={setProjEnvMode}>
                    <SelectTrigger className="w-full"><SelectValue/></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="inherit">Inherit global default ({envDefaults.default_env_mode})</SelectItem>
                      <SelectItem value="local">Local · edit in place</SelectItem>
                      <SelectItem value="worktree">Worktree · isolate each thread</SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div className="settings-field">
                  <label>Default autonomy</label>
                  <Select value={projRuntimeMode} onValueChange={setProjRuntimeMode}>
                    <SelectTrigger className="w-full"><SelectValue/></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="inherit">Inherit global default ({envDefaults.default_runtime_mode})</SelectItem>
                      <SelectItem value="supervised">Supervised · ask before writes</SelectItem>
                      <SelectItem value="auto_edit">Auto-edit · ask on high risk</SelectItem>
                      <SelectItem value="full_access">Full access · autonomous</SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div className="settings-field">
                  <label htmlFor="proj-wt-root">Worktree directory override</label>
                  <div className="flex items-center gap-2">
                    <Input
                      id="proj-wt-root"
                      className="flex-1 font-mono text-xs"
                      value={projWorktreeRoot}
                      onChange={e => setProjWorktreeRoot(e.target.value)}
                      placeholder="Inherit global worktree directory"
                    />
                    {desktop && (
                      <Button type="button" size="sm" variant="secondary" onClick={() => void browseDir(setProjWorktreeRoot)}>
                        <FolderOpen size={14}/> Browse
                      </Button>
                    )}
                  </div>
                </div>

                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                  <div className="settings-field">
                    <label htmlFor="proj-prefix">Branch prefix override</label>
                    <Input
                      id="proj-prefix"
                      className="font-mono text-xs"
                      value={projBranchPrefix}
                      onChange={e => setProjBranchPrefix(e.target.value)}
                      placeholder={envDefaults.branch_prefix || 'agenthub/'}
                    />
                  </div>
                  {project.vcs.kind === 'git' && (
                    <div className="settings-field">
                      <label htmlFor="proj-branch">Default base branch</label>
                      <Input
                        id="proj-branch"
                        className="font-mono text-xs"
                        value={projDefaultBranch}
                        onChange={e => setProjDefaultBranch(e.target.value)}
                        placeholder={project.vcs.default_branch || 'Auto-detect'}
                      />
                    </div>
                  )}
                </div>
              </div>

              <div className="settings-actions">
                <Button type="submit" disabled={locked || !online}>Save project settings</Button>
                {projSaved && (
                  <span role="status" className="inline-flex items-center gap-1 text-xs text-success">
                    <Check size={13}/> Saved
                  </span>
                )}
              </div>
            </form>
          )}
        </div>
      </div>
    </section>
  )
}
