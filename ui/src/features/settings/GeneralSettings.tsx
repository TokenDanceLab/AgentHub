import { useEffect, useState } from 'react'
import {
  Bell, BellOff, BellRing, Check, FolderOpen, GitBranch, Globe, Laptop, Minimize2,
  Minus, Monitor, Moon, Plus, Power, RotateCcw, Shield, Sun,
} from 'lucide-react'
import { Badge, Button, Input } from '@/components/ui'
import { useI18n } from '@/i18n'
import { api, type EnvMode, type EnvironmentSettings, type RuntimeMode } from '@/lib/api'
import { DEFAULT_ZOOM, formatZoomPercent, MAX_ZOOM, MIN_ZOOM } from '@/lib/displayZoom'
import { pickDirectory, type CloseBehavior } from '@/lib/host'
import { useNotificationMode } from '@/lib/notifications'
import { modKeyLabel } from '@/lib/platform'
import { useRailDensity } from '@/lib/railDensity'
import type { ThemePreference } from '@/lib/theme'
import { useControls } from '@/features/shell/controls'

export function GeneralSettings({
  envDefaults,
  desktop,
  themePreference,
  onSetThemePreference,
  zoom = DEFAULT_ZOOM,
  onZoomIn,
  onZoomOut,
  onResetZoom,
  closeBehavior = 'quit',
  onSetCloseBehavior,
}: {
  envDefaults: EnvironmentSettings
  desktop: boolean
  themePreference: ThemePreference
  onSetThemePreference: (pref: ThemePreference) => void
  zoom?: number
  onZoomIn?: () => void
  onZoomOut?: () => void
  onResetZoom?: () => void
  closeBehavior?: CloseBehavior
  onSetCloseBehavior?: (mode: CloseBehavior) => void
}) {
  const { online, locked, submit, snapshot } = useControls()
  const { preference, locales, setLocale, t } = useI18n()
  const { mode: notifyMode, setMode: setNotifyMode } = useNotificationMode()
  const [railDensity, setRailDensity] = useRailDensity()
  const [envMode, setEnvMode] = useState<EnvMode>(envDefaults.default_env_mode)
  const [runtimeMode, setRuntimeMode] = useState<RuntimeMode>(envDefaults.default_runtime_mode)
  const [worktreeRoot, setWorktreeRoot] = useState(envDefaults.worktree_root)
  const [branchPrefix, setBranchPrefix] = useState(envDefaults.branch_prefix || 'agenthub/')
  const [savedFlag, setSavedFlag] = useState(false)

  const activeProjects = (snapshot?.projects ?? []).filter(p => p.state !== 'archived').length
  const activeThreads = (snapshot?.threads ?? []).filter(th => th.state !== 'archived').length
  const activeWorktrees = (snapshot?.threads ?? []).filter(th => th.state !== 'archived' && th.env_mode === 'worktree').length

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
    const picked = await pickDirectory(t('settings.project.chooseWorktreeDir'))
    if (picked) setWorktreeRoot(picked)
  }

  function resetDefaults() {
    setEnvMode('local')
    setRuntimeMode('auto_edit')
    setWorktreeRoot('')
    setBranchPrefix('agenthub/')
    onSetThemePreference('system')
    onResetZoom?.()
    setRailDensity('compact')
    setLocale('auto')
    setNotifyMode('attention')
    if (desktop) {
      onSetCloseBehavior?.('quit')
    }
    setSavedFlag(false)
  }

  const canZoomOut = zoom > MIN_ZOOM + 0.001
  const canZoomIn = zoom < MAX_ZOOM - 0.001
  const zoomDesc = desktop
    ? t('settings.zoomDescDesktop', { mod: modKeyLabel() })
    : t('settings.zoomDescWeb')

  return (
    <form onSubmit={e => void save(e)}>
      <header className="settings-header">
        <h1>{t('settings.general')}</h1>
        <p>{t('settings.generalDesc')}</p>
      </header>

      <section className="settings-section">
        <h2 className="settings-section-title">{t('settings.general.interface')}</h2>
        <div className="settings-card">
          <div className="settings-card-row">
            <div className="settings-row-info">
              <strong>{t('settings.appearance')}</strong>
              <p>{t('settings.appearanceDesc')}</p>
            </div>
            <div className="settings-segmented" role="group" aria-label={t('settings.appearance')}>
              <button type="button" aria-pressed={themePreference === 'system'} onClick={() => onSetThemePreference('system')}>
                <Monitor size={13}/> {t('settings.system')}
              </button>
              <button type="button" aria-pressed={themePreference === 'light'} onClick={() => onSetThemePreference('light')}>
                <Sun size={13}/> {t('settings.light')}
              </button>
              <button type="button" aria-pressed={themePreference === 'dark'} onClick={() => onSetThemePreference('dark')}>
                <Moon size={13}/> {t('settings.dark')}
              </button>
            </div>
          </div>

          <div className="settings-card-row">
            <div className="settings-row-info">
              <strong>{t('settings.zoom')}</strong>
              <p>{zoomDesc}</p>
            </div>
            <div className="settings-segmented settings-zoom-control" role="group" aria-label={t('settings.zoom')}>
              <button
                type="button"
                aria-label={t('settings.zoomOut')}
                title={t('settings.zoomOut')}
                disabled={!canZoomOut}
                onClick={() => onZoomOut?.()}
              >
                <Minus size={13}/>
              </button>
              <button
                type="button"
                className="settings-zoom-value tabular-nums"
                title={t('settings.zoomReset')}
                onClick={() => onResetZoom?.()}
              >
                {formatZoomPercent(zoom)}
              </button>
              <button
                type="button"
                aria-label={t('settings.zoomIn')}
                title={t('settings.zoomIn')}
                disabled={!canZoomIn}
                onClick={() => onZoomIn?.()}
              >
                <Plus size={13}/>
              </button>
            </div>
          </div>

          <div className="settings-card-row">
            <div className="settings-row-info">
              <strong>{t('settings.sidebarThreads')}</strong>
              <p>{t('settings.sidebarThreadsDesc')}</p>
            </div>
            <div className="settings-segmented" role="group" aria-label={t('settings.sidebarThreads')}>
              <button type="button" aria-pressed={railDensity === 'compact'} onClick={() => setRailDensity('compact')}>
                {t('rail.densityCompact')}
              </button>
              <button type="button" aria-pressed={railDensity === 'detailed'} onClick={() => setRailDensity('detailed')}>
                {t('rail.densityDetailed')}
              </button>
            </div>
          </div>

          <div className="settings-card-row">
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

          <div className="settings-card-row">
            <div className="settings-row-info">
              <strong>{t('settings.notifications')}</strong>
              <p>{t('settings.notificationsDesc')}</p>
            </div>
            <div className="settings-segmented" role="group" aria-label={t('settings.notifications')}>
              <button type="button" aria-pressed={notifyMode === 'off'} onClick={() => setNotifyMode('off')}>
                <BellOff size={13}/> {t('settings.notify.off')}
              </button>
              <button type="button" aria-pressed={notifyMode === 'attention'} onClick={() => setNotifyMode('attention')}>
                <Bell size={13}/> {t('settings.notify.attention')}
              </button>
              <button type="button" aria-pressed={notifyMode === 'all'} onClick={() => setNotifyMode('all')}>
                <BellRing size={13}/> {t('settings.notify.all')}
              </button>
            </div>
          </div>

          {desktop && (
            <div className="settings-card-row">
              <div className="settings-row-info">
                <strong>{t('settings.closeBehavior')}</strong>
                <p>{t('settings.closeBehaviorDesc')}</p>
              </div>
              <div className="settings-segmented" role="group" aria-label={t('settings.closeBehavior')}>
                <button
                  type="button"
                  aria-pressed={closeBehavior === 'quit'}
                  onClick={() => onSetCloseBehavior?.('quit')}
                >
                  <Power size={13}/> {t('settings.closeBehavior.quit')}
                </button>
                <button
                  type="button"
                  aria-pressed={closeBehavior === 'tray'}
                  onClick={() => onSetCloseBehavior?.('tray')}
                >
                  <Minimize2 size={13}/> {t('settings.closeBehavior.tray')}
                </button>
              </div>
            </div>
          )}
        </div>
      </section>

      <section className="settings-section">
        <h2 className="settings-section-title">{t('settings.general.workspaceDefaults')}</h2>
        <div className="settings-card">
          <div className="settings-card-row">
            <div className="settings-row-info">
              <strong>{t('settings.defaultMode')}</strong>
              <p>{t('settings.defaultModeDesc')}</p>
            </div>
            <div className="settings-segmented" role="group" aria-label={t('settings.defaultMode')}>
              <button type="button" aria-pressed={envMode === 'local'} onClick={() => setEnvMode('local')}>
                <Laptop size={13}/> {t('draft.local')}
              </button>
              <button type="button" aria-pressed={envMode === 'worktree'} onClick={() => setEnvMode('worktree')}>
                <GitBranch size={13}/> {t('draft.worktree')}
              </button>
            </div>
          </div>

          <div className="settings-card-row settings-card-row-stack">
            <div className="settings-row-info">
              <strong>{t('settings.defaultAutonomy')}</strong>
              <p>{t('settings.defaultAutonomyDesc')}</p>
            </div>
            <div className="autonomy-grid" role="radiogroup" aria-label={t('settings.defaultAutonomy')}>
              {([
                { id: 'supervised', title: t('composer.autonomy.supervised'), desc: t('settings.general.autonomySupervisedDesc') },
                { id: 'auto_edit', title: t('composer.autonomy.auto_edit'), desc: t('settings.general.autonomyAutoEditDesc') },
                { id: 'full_access', title: t('composer.autonomy.full_access'), desc: t('settings.general.autonomyFullAccessDesc') },
              ] as const).map(opt => (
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
        </div>
      </section>

      <section className="settings-section">
        <h2 className="settings-section-title">{t('settings.gitWorktrees')}</h2>
        <p className="settings-section-desc">{t('settings.gitWorktreesDesc')}</p>
        <div className="settings-card">
          <div className="settings-card-row settings-card-row-stack">
            <label htmlFor="settings-wt-root" className="settings-row-title">{t('settings.worktreeDir')}</label>
            <div className="flex items-center gap-2">
              <Input
                id="settings-wt-root"
                className="flex-1 font-mono text-xs"
                value={worktreeRoot}
                onChange={e => setWorktreeRoot(e.target.value)}
                placeholder={t('settings.general.worktreePlaceholder')}
              />
              {desktop && (
                <Button type="button" size="sm" variant="secondary" onClick={() => void browseDir()}>
                  <FolderOpen size={14}/> {t('settings.browse')}
                </Button>
              )}
            </div>
            <div className="settings-presets">
              <span>{t('settings.general.presets')}</span>
              <button type="button" className="preset-chip" onClick={() => setWorktreeRoot('')}>
                {t('settings.general.presetAppData')}
              </button>
              <button type="button" className="preset-chip" onClick={() => setWorktreeRoot('.worktrees')}>
                {t('settings.general.presetInRepo')}
              </button>
            </div>
          </div>

          <div className="settings-card-row">
            <div className="settings-row-info">
              <label htmlFor="settings-branch-prefix" className="settings-row-title">{t('settings.branchPrefix')}</label>
            </div>
            <Input
              id="settings-branch-prefix"
              className="settings-control font-mono text-xs"
              value={branchPrefix}
              onChange={e => setBranchPrefix(e.target.value)}
              placeholder="agenthub/"
            />
          </div>
        </div>
      </section>

      <section className="settings-section">
        <h2 className="settings-section-title">{t('settings.storage')}</h2>
        <p className="settings-section-desc">{t('settings.storageDesc')}</p>
        <div className="settings-card">
          <div className="settings-card-row">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant="secondary">{t('settings.storage.projects', { count: activeProjects })}</Badge>
              <Badge variant="secondary">{t('settings.storage.threads', { count: activeThreads })}</Badge>
              <Badge variant="secondary">{t('settings.storage.worktrees', { count: activeWorktrees })}</Badge>
            </div>
          </div>
        </div>
      </section>

      <div className="settings-actions">
        <Button type="submit" disabled={locked || !online || !dirty}>{t('settings.saveChanges')}</Button>
        <Button type="button" size="sm" variant="ghost" onClick={resetDefaults}>
          <RotateCcw size={13}/> {t('settings.resetDefaults')}
        </Button>
        {savedFlag && (
          <span role="status" className="inline-flex items-center gap-1 text-xs text-success">
            <Check size={13}/> {t('settings.saved')}
          </span>
        )}
      </div>
    </form>
  )
}
