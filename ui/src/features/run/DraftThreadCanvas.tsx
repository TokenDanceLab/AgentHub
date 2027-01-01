import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Check, ChevronDown, Folder, FolderGit2, Folders, GitBranch, Laptop, Sparkles } from 'lucide-react'
import type { FavoriteModel } from '@/components/ai-elements/ModelPicker'
import { usePromptDraft } from '@/components/ai-elements/PromptDrafts'
import { PromptInput, PromptInputSelectTrigger } from '@/components/ai-elements/PromptInput'
import { Button, Popover, PopoverContent, PopoverTrigger, Select, SelectContent, SelectItem, SelectValue } from '@/components/ui'
import { useI18n } from '@/i18n'
import {
  api, ApiError, type AgentCommand, type ContextRef, type EnvMode, type EnvironmentSettings, type Harness,
  type HarnessProbeResult, type Project, type RuntimeMode, type Thread,
} from '@/lib/api'
import { projectName } from '@/features/projects/ProjectsRail'
import { useProjectSkills } from '@/lib/useProjectSkills'

function defaultEnvModeFor(project: Project, env?: EnvironmentSettings): EnvMode {
  const canWorktree = project.vcs.kind === 'git' && !!project.vcs.has_commits
  const preferred =
    project.settings?.default_env_mode ||
    project.config?.default_env_mode ||
    env?.default_env_mode ||
    'local'
  return preferred === 'worktree' && canWorktree ? 'worktree' : 'local'
}

function defaultRuntimeFor(project: Project, env?: EnvironmentSettings): RuntimeMode {
  return (
    (project.settings?.default_runtime_mode || undefined) ??
    env?.default_runtime_mode ??
    'auto_edit'
  )
}

export function DraftThreadCanvas({
  project,
  environment,
  harnesses,
  threads = [],
  harnessInstalled,
  harnessStatus,
  harnessCommands,
  probingHarnessId,
  favorites,
  defaultHarnessId,
  online,
  locked,
  refreshKey,
  onCreated,
  onInitGit,
  onError,
  onToggleFavorite,
  onProbeHarness,
  onManageAgents,
  onOpenSettings,
}: {
  project: Project
  environment?: EnvironmentSettings
  harnesses: Harness[]
  threads?: Thread[]
  harnessInstalled?: Record<string, boolean>
  harnessStatus?: Record<string, HarnessProbeResult>
  harnessCommands?: Record<string, AgentCommand[]>
  probingHarnessId?: string
  favorites?: FavoriteModel[]
  defaultHarnessId: string
  online: boolean
  locked: boolean
  refreshKey?: number
  onCreated: (threadId: string, notice?: string) => void
  onInitGit: () => void
  onError: (error: unknown) => void
  onToggleFavorite?: (harnessId: string, modelId: string, label?: string) => void
  onProbeHarness?: (harnessId: string) => void
  onManageAgents?: () => void
  onOpenSettings?: () => void
}) {
  const { t } = useI18n()
  const canWorktree = project.vcs.kind === 'git' && !!project.vcs.has_commits
  const branches = project.vcs.branches ?? []
  const defaultBranch = project.settings?.default_branch || project.vcs.default_branch || branches[0] || ''

  const [envMode, setEnvMode] = useState<EnvMode>(() => defaultEnvModeFor(project, environment))
  const [targetBranch, setTargetBranch] = useState(defaultBranch)
  const [runtimeMode, setRuntimeMode] = useState<RuntimeMode>(() => defaultRuntimeFor(project, environment))
  const [submitting, setSubmitting] = useState(false)
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const prompt = usePromptDraft('draft:' + project.project_id)
  const skills = useProjectSkills(project.project_id, online, refreshKey)

  useEffect(() => {
    setEnvMode(defaultEnvModeFor(project, environment))
    setTargetBranch(project.settings?.default_branch || project.vcs.default_branch || project.vcs.branches?.[0] || '')
    setRuntimeMode(defaultRuntimeFor(project, environment))
  }, [project.project_id, project.vcs.kind, project.vcs.has_commits, project.vcs.default_branch])

  useEffect(() => {
    inputRef.current?.focus()
  }, [project.project_id])

  const effectiveEnvMode: EnvMode = envMode === 'worktree' && canWorktree ? 'worktree' : 'local'

  async function start(
    harnessId: string,
    instruction: string,
    _resume: boolean,
    mode: RuntimeMode,
    options?: { model?: string; reasoningEffort?: string; contextRefs?: ContextRef[] },
  ) {
    if (!online || locked || submitting) return false
    setSubmitting(true)
    const contextRefs = options?.contextRefs?.length ? options.contextRefs : undefined
    try {
      const { thread } = await api.createThread({
        project_id: project.project_id,
        env_mode: effectiveEnvMode,
        runtime_mode: mode,
        model: options?.model || undefined,
        reasoning_effort: options?.reasoningEffort || undefined,
        target_branch: effectiveEnvMode === 'worktree' && targetBranch ? targetBranch : undefined,
        harness_id: harnessId,
        instruction,
        start_run: !contextRefs,
      })
      if (contextRefs) {
        try {
          await api.startRun(thread.thread_id, harnessId, instruction, false, mode, {
            ...(options?.model ? { model: options.model } : {}),
            ...(options?.reasoningEffort ? { reasoning_effort: options.reasoningEffort } : {}),
            context_refs: contextRefs,
          })
        } catch (error) {
          onCreated(thread.thread_id, error instanceof Error ? error.message : String(error))
          return true
        }
      }
      onCreated(thread.thread_id)
      return true
    } catch (error) {
      if (error instanceof ApiError && typeof error.details?.created_thread_id === 'string') {
        onCreated(error.details.created_thread_id, error.message)
        return true
      }
      onError(error)
      return false
    } finally {
      setSubmitting(false)
    }
  }

  const searchFiles = useCallback(
    (q: string, signal?: AbortSignal) => api.listFiles('project', project.project_id, q, 25, signal).then(r => r.files),
    [project.project_id],
  )
  const uploadAttachment = useCallback(
    async (file: File) => {
      try {
        const res = await api.uploadAttachment('project', project.project_id, file)
        return { path: res.path, name: res.name, mimeType: res.mime_type, size: res.size }
      } catch (error) {
        onError(error)
        return null
      }
    },
    [project.project_id, onError],
  )
  const slashCommands = useMemo(() => [
    ...(onManageAgents ? [{ id: 'agents', label: t('nav.agents'), description: t('composer.slash.agentsDesc'), run: onManageAgents }] : []),
    ...(onOpenSettings ? [{ id: 'settings', label: t('nav.settings'), description: t('composer.slash.settingsDesc'), run: onOpenSettings }] : []),
  ], [onManageAgents, onOpenSettings, t])

  const ProjectGlyph = project.is_scratch
    ? Sparkles
    : project.vcs.kind === 'git'
      ? FolderGit2
      : project.vcs.kind === 'multi_repo'
        ? Folders
        : Folder

  return (
    <section aria-label={t('nav.newThread')} className="draft-canvas">
      <div className="draft-inner">
        <div className="draft-header">
          <span className="draft-project-chip" title={project.workspace_root}>
            <ProjectGlyph size={14}/>
            <span>{projectName(project)}</span>
            {project.vcs.kind === 'multi_repo' && project.vcs.repositories?.length ? (
              <span className="text-subtle-foreground">· {t('draft.reposCount', { count: project.vcs.repositories.length })}</span>
            ) : null}
          </span>
          <h1>{t('draft.startThread')}</h1>
          {project.vcs.kind === 'none' && (
            <Button variant="link" size="xs" className="px-0 h-auto" disabled={locked} onClick={onInitGit}>
              {t('rail.initGit')}
            </Button>
          )}
        </div>

        <PromptInput
          prompt={prompt}
          inputRef={inputRef}
          harnesses={harnesses}
          enabledHarnessIds={environment?.enabled_harnesses}
          harnessInstalled={harnessInstalled}
          harnessStatus={harnessStatus}
          probingHarnessId={probingHarnessId}
          favorites={favorites}
          defaultHarnessId={defaultHarnessId}
          runtimeMode={runtimeMode}
          onRuntimeModeChange={setRuntimeMode}
          onToggleFavorite={onToggleFavorite}
          onProbeHarness={onProbeHarness}
          onManageAgents={onManageAgents}
          searchFiles={online ? searchFiles : undefined}
          onUploadAttachment={online ? uploadAttachment : undefined}
          slashCommands={slashCommands}
          skills={skills}
          threads={threads}
          harnessCommands={harnessCommands}
          history={[]}
          canStart={online && !locked && !submitting}
          canCancel={false}
          start={start}
          cancel={() => {}}
          extraTools={
            canWorktree ? (
              <Popover>
                <PopoverTrigger asChild>
                  <Button
                    variant="ghost"
                    size="xs"
                    className="min-w-0 max-w-full shrink px-1.5 text-muted-foreground"
                    title={t('draft.workspaceMode')}
                  >
                    {effectiveEnvMode === 'worktree' ? <GitBranch size={12}/> : <Laptop size={12}/>}
                    <span className="truncate">
                      {effectiveEnvMode === 'worktree'
                        ? `${t('composer.newWorktree')}${targetBranch ? ` · ${targetBranch}` : ''}`
                        : t('composer.localFolder')}
                    </span>
                    <ChevronDown size={11}/>
                  </Button>
                </PopoverTrigger>
                <PopoverContent side="top" align="start" className="w-64 p-1.5">
                  <div role="group" aria-label={t('draft.workspaceMode')} className="flex flex-col gap-0.5">
                    <button
                      type="button"
                      className="workspace-option"
                      aria-pressed={effectiveEnvMode === 'local'}
                      onClick={() => setEnvMode('local')}
                    >
                      <Laptop size={13} className="shrink-0 text-subtle-foreground"/>
                      <span className="flex-1 truncate">{t('composer.localFolder')}</span>
                      {effectiveEnvMode === 'local' && <Check size={13} className="shrink-0 text-primary"/>}
                    </button>
                    <button
                      type="button"
                      className="workspace-option"
                      aria-pressed={effectiveEnvMode === 'worktree'}
                      onClick={() => setEnvMode('worktree')}
                    >
                      <GitBranch size={13} className="shrink-0 text-subtle-foreground"/>
                      <span className="flex-1 truncate">{t('composer.newWorktree')}</span>
                      {effectiveEnvMode === 'worktree' && <Check size={13} className="shrink-0 text-primary"/>}
                    </button>
                  </div>
                  {effectiveEnvMode === 'worktree' && branches.length > 0 && (
                    <div className="mt-1.5 border-t border-border px-1 pt-2">
                      <div className="pb-1 text-[11px] font-medium text-subtle-foreground">{t('draft.baseBranch')}</div>
                      <Select value={targetBranch} onValueChange={setTargetBranch}>
                        <PromptInputSelectTrigger aria-label={t('draft.baseBranch')} className="w-full justify-between border border-border-strong bg-surface-dim px-2 text-xs" size="sm">
                          <GitBranch size={12} className="shrink-0 text-subtle-foreground"/>
                          <SelectValue placeholder={t('draft.baseBranch')}/>
                        </PromptInputSelectTrigger>
                        <SelectContent side="top">
                          {branches.map(branch => (
                            <SelectItem key={branch} value={branch}>{branch}</SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  )}
                </PopoverContent>
              </Popover>
            ) : null
          }
        />
      </div>
    </section>
  )
}
