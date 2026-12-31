import { useEffect, useState } from 'react'
import { Check, FolderOpen, GitBranch, Terminal } from 'lucide-react'
import { Badge, Button, Input, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { api, type EnvMode, type EnvironmentSettings, type Project, type RuntimeMode } from '@/lib/api'
import { pickDirectory } from '@/lib/host'
import { projectName } from '@/features/projects/ProjectsRail'
import { useControls } from '@/features/shell/controls'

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
  const [projName, setProjName] = useState(project.name)
  const [projEnvMode, setProjEnvMode] = useState<string>(project.settings?.default_env_mode || 'inherit')
  const [projRuntimeMode, setProjRuntimeMode] = useState<string>(project.settings?.default_runtime_mode || 'inherit')
  const [projWorktreeRoot, setProjWorktreeRoot] = useState(project.settings?.worktree_root ?? '')
  const [projBranchPrefix, setProjBranchPrefix] = useState(project.settings?.branch_prefix ?? '')
  const [projDefaultBranch, setProjDefaultBranch] = useState(project.settings?.default_branch ?? '')
  const [saved, setSaved] = useState(false)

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
        },
      })
      setSaved(true)
      window.setTimeout(() => setSaved(false), 1800)
    })
  }

  async function browseDir() {
    const picked = await pickDirectory('Choose worktree directory')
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
              <Button type="button" size="sm" variant="secondary" onClick={() => void browseDir()}>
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
        {saved && (
          <span role="status" className="inline-flex items-center gap-1 text-xs text-success">
            <Check size={13}/> Saved
          </span>
        )}
      </div>
    </form>
  )
}
