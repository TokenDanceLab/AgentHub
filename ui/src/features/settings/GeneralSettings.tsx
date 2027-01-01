import { useEffect, useState } from 'react'
import { Check, FolderOpen, GitBranch, Globe, Laptop, Moon, Shield, Sun } from 'lucide-react'
import { Button, Input } from '@/components/ui'
import { useI18n } from '@/i18n'
import { api, type EnvMode, type EnvironmentSettings, type RuntimeMode } from '@/lib/api'
import { pickDirectory } from '@/lib/host'
import { useControls } from '@/features/shell/controls'

export function GeneralSettings({
  envDefaults,
  desktop,
  dark,
  onSetDark,
}: {
  envDefaults: EnvironmentSettings
  desktop: boolean
  dark: boolean
  onSetDark: (dark: boolean) => void
}) {
  const { online, locked, submit } = useControls()
  const { preference, locales, setLocale, t } = useI18n()
  const [envMode, setEnvMode] = useState<EnvMode>(envDefaults.default_env_mode)
  const [runtimeMode, setRuntimeMode] = useState<RuntimeMode>(envDefaults.default_runtime_mode)
  const [worktreeRoot, setWorktreeRoot] = useState(envDefaults.worktree_root)
  const [branchPrefix, setBranchPrefix] = useState(envDefaults.branch_prefix || 'agenthub/')
  const [savedFlag, setSavedFlag] = useState(false)

  useEffect(() => {
    setEnvMode(envDefaults.default_env_mode)
    setRuntimeMode(envDefaults.default_runtime_mode)
    setWorktreeRoot(envDefaults.worktree_root)
    setBranchPrefix(envDefaults.branch_prefix || 'agenthub/')
  }, [envDefaults.default_env_mode, envDefaults.default_runtime_mode, envDefaults.worktree_root, envDefaults.branch_prefix])

  const dirty =
    envMode !== envDefaults.default_env_mode ||
    runtimeMode !== envDefaults.default_runtime_mode ||
    worktreeRoot.trim() !== envDefaults.worktree_root ||
    (branchPrefix.trim() || 'agenthub/') !== (envDefaults.branch_prefix || 'agenthub/')

  async function save(e: React.FormEvent) {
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

  async function browseDir() {
    const picked = await pickDirectory('Choose worktree directory')
    if (picked) setWorktreeRoot(picked)
  }

  return (
    <form onSubmit={e => void save(e)}>
      <header className="settings-header">
        <h1>{t('settings.general')}</h1>
        <p>{t('settings.generalDesc')}</p>
      </header>

      <div className="settings-group">
        <div className="settings-row">
          <div className="settings-row-info">
            <strong>{t('settings.language')}</strong>
            <p>{t('settings.languageDesc')}</p>
          </div>
          <div className="settings-segmented" role="group" aria-label={t('settings.language')}>
            <button type="button" aria-pressed={preference === 'auto'} onClick={() => setLocale('auto')}>
              <Globe size={13}/> {t('settings.languageAuto')}
            </button>
            {locales.map(loc => (
              <button key={loc.id} type="button" aria-pressed={preference === loc.id} onClick={() => setLocale(loc.id)}>
                {loc.label}
              </button>
            ))}
          </div>
        </div>

        <div className="settings-row">
          <div className="settings-row-info">
            <strong>{t('settings.appearance')}</strong>
            <p>{t('settings.appearanceDesc')}</p>
          </div>
          <div className="settings-segmented" role="group" aria-label="Theme">
            <button type="button" aria-pressed={dark} onClick={() => onSetDark(true)}>
              <Moon size={13}/> {t('settings.dark')}
            </button>
            <button type="button" aria-pressed={!dark} onClick={() => onSetDark(false)}>
              <Sun size={13}/> {t('settings.light')}
            </button>
          </div>
        </div>

        <div className="settings-row">
          <div className="settings-row-info">
            <strong>{t('settings.defaultMode')}</strong>
            <p>{t('settings.defaultModeDesc')}</p>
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
              <Button type="button" size="sm" variant="secondary" onClick={() => void browseDir()}>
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
        <Button type="submit" disabled={locked || !online || !dirty}>{t('settings.saveChanges')}</Button>
        {savedFlag && (
          <span role="status" className="inline-flex items-center gap-1 text-xs text-success">
            <Check size={13}/> {t('settings.saved')}
          </span>
        )}
      </div>
    </form>
  )
}
