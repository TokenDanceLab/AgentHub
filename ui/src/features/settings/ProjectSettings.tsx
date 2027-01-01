import { useEffect, useState } from 'react'
import { Check, FolderOpen, GitBranch, ShieldCheck, Terminal } from 'lucide-react'
import { Badge, Button, Input, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { api, type EnvMode, type EnvironmentSettings, type Project, type RuntimeMode } from '@/lib/api'
import { pickDirectory } from '@/lib/host'
import { projectName } from '@/features/projects/ProjectsRail'
import { useControls } from '@/features/shell/controls'
import { useI18n } from '@/i18n'

export function ProjectSettings({
  project,
  envDefaults,
  desktop,
  demo,
  onOpenDirectory,
  onOpenTerminal,
}: {
  project: Project
  envDefaults: EnvironmentSettings
  desktop: boolean
  demo: boolean
  onOpenDirectory: (path: string) => void
  onOpenTerminal: (path: string) => void
}) {
  const { online, locked, submit } = useControls()
  const { t } = useI18n()
  const [projName, setProjName] = useState(project.name)
  const [projEnvMode, setProjEnvMode] = useState<string>(project.settings?.default_env_mode || 'inherit')
  const [projRuntimeMode, setProjRuntimeMode] = useState<string>(project.settings?.default_runtime_mode || 'inherit')
  const [projWorktreeRoot, setProjWorktreeRoot] = useState(project.settings?.worktree_root ?? '')
  const [projBranchPrefix, setProjBranchPrefix] = useState(project.settings?.branch_prefix ?? '')
  const [projDefaultBranch, setProjDefaultBranch] = useState(project.settings?.default_branch ?? '')
  const [saved, setSaved] = useState(false)
  const worktreeSetup = project.config?.worktree_setup ?? ''
  const worktreeSetupApproved = !!project.config?.worktree_setup_approved

  useEffect(() => {
    setProjName(project.name)
    setProjEnvMode(project.settings?.default_env_mode || 'inherit')
    setProjRuntimeMode(project.settings?.default_runtime_mode || 'inherit')
    setProjWorktreeRoot(project.settings?.worktree_root ?? '')
    setProjBranchPrefix(project.settings?.branch_prefix ?? '')
    setProjDefaultBranch(project.settings?.default_branch ?? '')
    setSaved(false)
  }, [project.project_id])

  async function save(e: React.FormEvent) {
    e.preventDefault()
    await submit(async () => {
      await api.updateProject(project.project_id, {
        name: projName.trim() || undefined,
        settings: {
          default_env_mode: projEnvMode === 'inherit' ? '' : (projEnvMode as EnvMode),
          default_runtime_mode: projRuntimeMode === 'inherit' ? '' : (projRuntimeMode as RuntimeMode),
          worktree_root: projWorktreeRoot.trim(),
          branch_prefix: projBranchPrefix.trim(),
          default_branch: projDefaultBranch.trim(),
          ignore_repositories: project.settings?.ignore_repositories,
        },
      })
      setSaved(true)
      window.setTimeout(() => setSaved(false), 1800)
    })
  }

  async function browseDir() {
    const picked = await pickDirectory(t('settings.project.chooseWorktreeDir'))
    if (picked) setProjWorktreeRoot(picked)
  }

  return (
    <form onSubmit={e => void save(e)}>
      <header className="settings-header">
        <div className="flex items-center gap-2">
          <h1>{projectName(project)}</h1>
          <Badge variant="outline">
            {project.vcs.kind === 'git'
              ? `Git${project.vcs.default_branch ? ' · ' + project.vcs.default_branch : ''}`
              : project.vcs.kind === 'multi_repo'
                ? t('draft.reposCount', { count: project.vcs.repositories?.length ?? 0 })
                : t('settings.project.plainFolder')}
          </Badge>
        </div>
        <p className="font-mono text-xs">{project.workspace_root}</p>
      </header>

      {desktop && (
        <div className="settings-toolbar">
          <Button type="button" size="sm" variant="secondary" onClick={() => onOpenDirectory(project.workspace_root)}>
            <FolderOpen size={14}/> {t('nav.openFolder')}
          </Button>
          <Button type="button" size="sm" variant="secondary" onClick={() => onOpenTerminal(project.workspace_root)}>
            <Terminal size={14}/> {t('nav.openTerminal')}
          </Button>
          {project.vcs.kind === 'none' && !demo && (
            <Button
              type="button"
              size="sm"
              variant="secondary"
              disabled={locked}
              onClick={() => void submit(() => api.initProjectGit(project.project_id))}
            >
              <GitBranch size={14}/> {t('rail.initGit')}
            </Button>
          )}
        </div>
      )}

      <section className="settings-section">
        <h2 className="settings-section-title">{t('settings.general')}</h2>
        <div className="settings-card">
          <div className="settings-card-row">
            <div className="settings-row-info">
              <label htmlFor="proj-name" className="settings-row-title">{t('rail.displayName')}</label>
            </div>
            <Input
              id="proj-name"
              className="settings-control"
              value={projName}
              onChange={e => setProjName(e.target.value)}
              placeholder={project.name}
            />
          </div>

          <div className="settings-card-row">
            <div className="settings-row-info">
              <span className="settings-row-title">{t('settings.defaultMode')}</span>
            </div>
            <Select value={projEnvMode} onValueChange={setProjEnvMode}>
              <SelectTrigger className="settings-control"><SelectValue/></SelectTrigger>
              <SelectContent>
                <SelectItem value="inherit">{t('settings.project.inheritGlobal', { value: envDefaults.default_env_mode })}</SelectItem>
                <SelectItem value="local">{t('settings.project.localInPlace')}</SelectItem>
                <SelectItem value="worktree">{t('settings.project.worktreeIsolate')}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="settings-card-row">
            <div className="settings-row-info">
              <span className="settings-row-title">{t('settings.defaultAutonomy')}</span>
            </div>
            <Select value={projRuntimeMode} onValueChange={setProjRuntimeMode}>
              <SelectTrigger className="settings-control"><SelectValue/></SelectTrigger>
              <SelectContent>
                <SelectItem value="inherit">{t('settings.project.inheritGlobal', { value: envDefaults.default_runtime_mode })}</SelectItem>
                <SelectItem value="supervised">{t('composer.autonomy.supervisedDesc')}</SelectItem>
                <SelectItem value="auto_edit">{t('composer.autonomy.auto_editDesc')}</SelectItem>
                <SelectItem value="full_access">{t('composer.autonomy.full_accessDesc')}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </section>

      <section className="settings-section">
        <h2 className="settings-section-title">{t('settings.gitWorktrees')}</h2>
        <p className="settings-section-desc">{t('settings.gitWorktreesDesc')}</p>
        <div className="settings-card">
          <div className="settings-card-row settings-card-row-stack">
            <label htmlFor="proj-wt-root" className="settings-row-title">{t('settings.project.worktreeOverride')}</label>
            <div className="flex items-center gap-2">
              <Input
                id="proj-wt-root"
                className="flex-1 font-mono text-xs"
                value={projWorktreeRoot}
                onChange={e => setProjWorktreeRoot(e.target.value)}
                placeholder={t('settings.project.inheritWorktreeDir')}
              />
              {desktop && (
                <Button type="button" size="sm" variant="secondary" onClick={() => void browseDir()}>
                  <FolderOpen size={14}/> {t('settings.browse')}
                </Button>
              )}
            </div>
          </div>

          <div className="settings-card-row">
            <div className="settings-row-info">
              <label htmlFor="proj-prefix" className="settings-row-title">{t('settings.project.branchPrefixOverride')}</label>
            </div>
            <Input
              id="proj-prefix"
              className="settings-control font-mono text-xs"
              value={projBranchPrefix}
              onChange={e => setProjBranchPrefix(e.target.value)}
              placeholder={envDefaults.branch_prefix || 'agenthub/'}
            />
          </div>

          {project.vcs.kind === 'git' && (
            <div className="settings-card-row">
              <div className="settings-row-info">
                <label htmlFor="proj-branch" className="settings-row-title">{t('settings.project.defaultBaseBranch')}</label>
              </div>
              <Input
                id="proj-branch"
                className="settings-control font-mono text-xs"
                value={projDefaultBranch}
                onChange={e => setProjDefaultBranch(e.target.value)}
                placeholder={project.vcs.default_branch || t('settings.project.autoDetect')}
              />
            </div>
          )}

          {worktreeSetup.trim() && (
            <div className="settings-card-row settings-card-row-stack">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="settings-row-title">{t('settings.project.worktreeSetup')}</span>
                <Badge variant={worktreeSetupApproved ? 'success' : 'warning'}>
                  {worktreeSetupApproved
                    ? t('settings.project.worktreeSetupApproved')
                    : t('settings.project.worktreeSetupNeedsApproval')}
                </Badge>
              </div>
              <div className="agent-setup-strip">
                <code className="min-w-0 flex-1 truncate" title={worktreeSetup}>{worktreeSetup}</code>
              </div>
              <p className="text-xs text-muted-foreground">{t('settings.project.worktreeSetupDesc')}</p>
              {!worktreeSetupApproved && (
                <div>
                  <Button
                    type="button"
                    size="sm"
                    variant="secondary"
                    disabled={locked || !online}
                    onClick={() => void submit(() => api.approveProjectCommand(project.project_id, worktreeSetup))}
                  >
                    <ShieldCheck size={13}/> {t('settings.project.approveWorktreeSetup')}
                  </Button>
                </div>
              )}
            </div>
          )}
        </div>
      </section>

      <div className="settings-actions">
        <Button type="submit" disabled={locked || !online}>{t('settings.project.save')}</Button>
        {saved && (
          <span role="status" className="inline-flex items-center gap-1 text-xs text-success">
            <Check size={13}/> {t('settings.saved')}
          </span>
        )}
      </div>
    </form>
  )
}
