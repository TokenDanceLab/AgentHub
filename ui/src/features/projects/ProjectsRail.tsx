import { useState } from 'react'
import {
  Check, ChevronRight, CircleDashed, Copy, CornerDownRight, Ellipsis, Folder, FolderGit2, FolderOpen,
  FolderPlus, Folders, GitBranch, GitFork, ListFilter, LoaderCircle, PencilLine, Pin, PinOff, Plus, Search,
  Settings2, ShieldAlert, Sparkles, Terminal, Trash2, TriangleAlert,
} from 'lucide-react'
import {
  Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle, Input,
  Popover, PopoverContent, PopoverTrigger,
} from '@/components/ui'
import { api, ApiError, type Project, type Thread } from '@/lib/api'
import { useI18n, type MessageKey } from '@/i18n'
import { formatModelName } from '@/lib/modelFormat'
import { modKeyLabel } from '@/lib/platform'
import { useRailDensity } from '@/lib/railDensity'
import { useNow } from '@/lib/useNow'
import { ModelIcon } from '@/components/HarnessIcon'
import { useControls } from '../shell/controls'
import { formatRelativeTime } from './relativeTime'

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string

export function projectName(project: Project) {
  return project.name?.trim() || project.workspace_root.split(/[\\/]/).filter(Boolean).at(-1) || project.workspace_root
}

export type RailThreadEntry = { thread: Thread; child: boolean }

export function orderRailThreads(items: Thread[]): RailThreadEntry[] {
  const visible = new Set(items.map(item => item.thread_id))
  const childrenByParent = new Map<string, Thread[]>()
  const roots: Thread[] = []
  for (const thread of items) {
    const parentId = thread.parent_thread_id
    if (parentId && parentId !== thread.thread_id && visible.has(parentId)) {
      const siblings = childrenByParent.get(parentId)
      if (siblings) siblings.push(thread)
      else childrenByParent.set(parentId, [thread])
    } else {
      roots.push(thread)
    }
  }
  const ordered: RailThreadEntry[] = []
  const visited = new Set<string>()
  const visit = (thread: Thread, child: boolean) => {
    if (visited.has(thread.thread_id)) return
    visited.add(thread.thread_id)
    ordered.push({ thread, child })
    for (const kid of childrenByParent.get(thread.thread_id) ?? []) visit(kid, true)
  }
  for (const root of roots) visit(root, false)
  for (const thread of items) {
    if (!visited.has(thread.thread_id)) visit(thread, false)
  }
  return ordered
}

const statusLabelKeys: Record<string, MessageKey> = {
  active: 'status.ready',
  open: 'status.ready',
  waiting_interaction: 'status.needs_input',
  running: 'status.running',
  checking: 'status.checking',
  failed: 'status.failed',
  interrupted: 'status.interrupted',
  cancelled: 'status.stopped',
  capture_failed: 'status.failed',
  draft: 'status.changes_ready',
  verified: 'status.checks_passed',
  approved: 'status.approved',
  check_failed: 'status.check_failed',
  rerun_required: 'status.rerun_needed',
  stale: 'status.updated',
  uncertain: 'status.verify_ship',
  delivered: 'status.shipped',
  settled: 'status.shipped',
  rejected: 'status.rejected',
  archived: 'status.archived',
}

function statusLabel(state: string, t: Translate) {
  const key = statusLabelKeys[state]
  return key ? t(key) : state.replaceAll('_', ' ')
}

function ThreadStatus({ state }: { state: string }) {
  const Icon =
    state === 'running' || state === 'checking'
      ? LoaderCircle
      : state === 'waiting_interaction'
        ? ShieldAlert
        : ['failed', 'interrupted', 'capture_failed', 'check_failed'].includes(state)
          ? TriangleAlert
          : CircleDashed
  return <Icon size={13} className="thread-status" data-state={state} aria-hidden/>
}

function ProjectIcon({ project }: { project: Project }) {
  if (project.is_scratch) return <Sparkles size={14} className="text-muted-foreground"/>
  if (project.vcs.kind === 'git') return <FolderGit2 size={14} className="text-muted-foreground"/>
  if (project.vcs.kind === 'multi_repo') return <Folders size={14} className="text-muted-foreground"/>
  return <Folder size={14} className="text-muted-foreground"/>
}

export function ProjectsRail({
  choose,
  newThread,
  addFolder,
  search,
  openProjectSettings,
  onOpenDirectory,
  onOpenTerminal,
  unreadThreadIds,
  desktop,
  demo,
}: {
  choose: (threadId: string) => void
  newThread: (projectId: string) => void
  addFolder: () => void
  search: () => void
  openProjectSettings: (project: Project) => void
  onOpenDirectory: (path: string) => void
  onOpenTerminal: (path: string) => void
  unreadThreadIds?: ReadonlySet<string>
  desktop: boolean
  demo: boolean
}) {
  const { snapshot, locked, submit, draftProjectID, select } = useControls()
  const { t } = useI18n()
  const now = useNow()
  const projects = (snapshot?.projects ?? [])
    .filter(p => p.state !== 'archived')
    .map((project, index) => ({ project, index }))
    .sort((a, b) => Number(Boolean(b.project.pinned)) - Number(Boolean(a.project.pinned)) || a.index - b.index)
    .map(({ project }) => project)
  const threads = (snapshot?.threads ?? []).filter(thread => thread.state !== 'archived')
  const [closed, setClosed] = useState<Set<string>>(() => new Set())
  const [dirtyConfirm, setDirtyConfirm] = useState<Thread | null>(null)
  const [menuProjectId, setMenuProjectId] = useState<string | null>(null)
  const [menuThreadId, setMenuThreadId] = useState<string | null>(null)
  const [renamingId, setRenamingId] = useState<string | null>(null)
  const [renameText, setRenameText] = useState('')
  const [filterMode, setFilterMode] = useState<'all' | 'active' | 'attention'>('all')
  const [filterOpen, setFilterOpen] = useState(false)
  const [railDensity, setRailDensity] = useRailDensity()

  const matchesFilter = (thread: Thread) => {
    if (filterMode === 'all') return true
    const st = snapshot?.thread_summaries?.[thread.thread_id]?.badge || thread.state
    if (filterMode === 'active') return st === 'running' || st === 'checking'
    return ['waiting_interaction', 'failed', 'interrupted', 'capture_failed', 'check_failed', 'uncertain', 'rerun_required'].includes(st)
  }

  const filterLabel =
    filterMode === 'active'
      ? t('rail.filterActive')
      : filterMode === 'attention'
        ? t('rail.filterAttention')
        : t('rail.filterAll')
  const filterOptions: Array<{ mode: typeof filterMode; label: string }> = [
    { mode: 'all', label: t('rail.filterAll') },
    { mode: 'active', label: t('rail.filterActive') },
    { mode: 'attention', label: t('rail.filterAttention') },
  ]
  const [dirtyBodyBefore, dirtyBodyAfter = ''] = t('rail.dirtyBody').split('{title}')

  function startRename(thread: Thread) {
    setMenuThreadId(null)
    setRenamingId(thread.thread_id)
    setRenameText(thread.title)
  }

  function commitRename(thread: Thread) {
    const next = renameText.trim()
    setRenamingId(null)
    if (!next || next === thread.title) return
    void submit(() => api.updateThread(thread.thread_id, { title: next }))
  }

  function toggleProject(id: string) {
    setClosed(prev => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  async function removeThread(thread: Thread, force = false) {
    const selectedId = snapshot?.selected?.thread.thread_id
    try {
      await api.deleteThread(thread.thread_id, force)
      setDirtyConfirm(null)
      if (selectedId === thread.thread_id) {
        const remaining = threads.find(t => t.thread_id !== thread.thread_id)
        if (remaining) select(remaining.thread_id)
        else newThread(thread.project_id)
      } else {
        await submit(async () => {})
      }
    } catch (error) {
      if (!force && error instanceof ApiError && error.code === 'WORKSPACE_DIRTY') {
        setDirtyConfirm(thread)
        return
      }
      throw error
    }
  }

  return (
    <nav aria-label={t('nav.projectsAndThreads')} className="projects-nav">
      <div className="rail-tools">
        <button type="button" className="rail-search" aria-label={t('nav.searchCommandsAndThreads')} onClick={search}>
          <Search size={14}/>
          <span>{t('nav.search')}</span>
          <kbd className="ml-auto">{modKeyLabel()} K</kbd>
        </button>
        <Popover open={filterOpen} onOpenChange={setFilterOpen}>
          <PopoverTrigger asChild>
            <Button
              size="icon-xs"
              variant={filterMode === 'all' ? 'ghost' : 'secondary'}
              aria-label={`${t('rail.filterThreads')}: ${filterLabel}`}
              title={`${t('rail.filterThreads')}: ${filterLabel}`}
              aria-haspopup="menu"
              aria-expanded={filterOpen}
            >
              <ListFilter size={13}/>
            </Button>
          </PopoverTrigger>
          <PopoverContent side="bottom" align="end" className="w-44 p-1.5">
            <div className="project-menu" role="menu" aria-label={t('rail.filterThreads')}>
              {filterOptions.map(option => (
                <button
                  key={option.mode}
                  type="button"
                  role="menuitemradio"
                  aria-checked={filterMode === option.mode}
                  className="project-menu-item"
                  onClick={() => {
                    setFilterMode(option.mode)
                    setFilterOpen(false)
                  }}
                >
                  <span className="flex-1">{option.label}</span>
                  {filterMode === option.mode && <Check size={13}/>}
                </button>
              ))}
              <div className="rail-menu-divider" role="separator"/>
              <div className="rail-menu-label">{t('rail.density')}</div>
              {([
                { id: 'compact' as const, label: t('rail.densityCompact') },
                { id: 'detailed' as const, label: t('rail.densityDetailed') },
              ]).map(opt => (
                <button
                  key={opt.id}
                  type="button"
                  role="menuitemradio"
                  aria-checked={railDensity === opt.id}
                  className="project-menu-item"
                  onClick={() => {
                    setRailDensity(opt.id)
                    setFilterOpen(false)
                  }}
                >
                  <span className="flex-1">{opt.label}</span>
                  {railDensity === opt.id && <Check size={13}/>}
                </button>
              ))}
            </div>
          </PopoverContent>
        </Popover>
      </div>

      {filterMode !== 'all' && (
        <div className="rail-filter-banner">
          <span>{filterLabel}</span>
          <button type="button" onClick={() => setFilterMode('all')}>{t('rail.filterAll')}</button>
        </div>
      )}

      <div className="rail-section-head">
        <span>{t('nav.projects')}</span>
        <Button
          size="icon-xs"
          variant="ghost"
          title={demo ? t('rail.demoTempFolder') : t('nav.openFolder')}
          aria-label={t('nav.openFolder')}
          disabled={locked || demo}
          onClick={addFolder}
        >
          <FolderPlus size={14}/>
        </Button>
      </div>

      <div className="rail-list">
        {!projects.length && (
          <p className="px-3 py-4 text-xs text-subtle-foreground">
            {t('rail.emptyProjects')}
          </p>
        )}

        {projects.map(project => {
          const projectThreads = threads.filter(item => item.project_id === project.project_id)
          const items = projectThreads.filter(matchesFilter)
          const orderedItems = orderRailThreads(items)
          if (filterMode !== 'all' && !items.length) return null
          const expanded = !closed.has(project.project_id)
          const isDraftingHere = draftProjectID === project.project_id
          return (
            <section key={project.project_id} className="project-group">
              <div className="project-row" data-drafting={isDraftingHere}>
                <button
                  type="button"
                  className="project-toggle"
                  aria-expanded={expanded}
                  title={project.workspace_root}
                  onClick={() => toggleProject(project.project_id)}
                >
                  <ChevronRight size={13} className="project-chevron"/>
                  <ProjectIcon project={project}/>
                  <span className="truncate">{projectName(project)}</span>
                </button>
                {projectThreads.length > 0 && (
                  <span className="project-count">{projectThreads.length}</span>
                )}
                <div className="project-actions">
                  <Button
                    size="icon-xs"
                    variant="ghost"
                    aria-label={t('nav.newThreadIn', { project: projectName(project) })}
                    title={t('nav.newThread')}
                    disabled={locked}
                    onClick={() => newThread(project.project_id)}
                  >
                    <Plus size={14}/>
                  </Button>
                  <Popover open={menuProjectId === project.project_id} onOpenChange={open => setMenuProjectId(open ? project.project_id : null)}>
                    <PopoverTrigger asChild>
                      <Button
                        size="icon-xs"
                        variant="ghost"
                        aria-label={t('rail.projectOptionsFor', { project: projectName(project) })}
                        title={t('rail.projectOptions')}
                      >
                        <Ellipsis size={14}/>
                      </Button>
                    </PopoverTrigger>
                    <PopoverContent side="right" align="start" className="w-48 p-1.5">
                      <div className="project-menu">
                        {desktop && (
                          <>
                            <button type="button" className="project-menu-item" onClick={() => { setMenuProjectId(null); onOpenDirectory(project.workspace_root) }}>
                              <FolderOpen size={14}/> {t('nav.openFolder')}
                            </button>
                            <button type="button" className="project-menu-item" onClick={() => { setMenuProjectId(null); onOpenTerminal(project.workspace_root) }}>
                              <Terminal size={14}/> {t('nav.openTerminal')}
                            </button>
                          </>
                        )}
                        {project.vcs.kind === 'none' && !demo && (
                          <button type="button" className="project-menu-item" disabled={locked} onClick={() => {
                            setMenuProjectId(null)
                            void submit(() => api.initProjectGit(project.project_id))
                          }}>
                            <GitBranch size={14}/> {t('rail.initGit')}
                          </button>
                        )}
                        <button type="button" className="project-menu-item" onClick={() => { setMenuProjectId(null); openProjectSettings(project) }}>
                          <Settings2 size={14}/> {t('rail.projectSettings')}
                        </button>
                        <button type="button" className="project-menu-item" disabled={locked} onClick={() => {
                          setMenuProjectId(null)
                          void submit(() => api.updateProject(project.project_id, { pinned: !project.pinned }))
                        }}>
                          {project.pinned ? <><PinOff size={14}/> {t('rail.unpin')}</> : <><Pin size={14}/> {t('rail.pinToTop')}</>}
                        </button>
                        {!project.is_scratch && !demo && (
                          <button type="button" className="project-menu-item text-destructive" disabled={locked} onClick={() => {
                            setMenuProjectId(null)
                            void submit(() => api.deleteProject(project.project_id))
                          }}>
                            <Trash2 size={14}/> {t('rail.removeProject')}
                          </button>
                        )}
                      </div>
                    </PopoverContent>
                  </Popover>
                </div>
              </div>

              {expanded && (
                <div className="thread-list">
                  {!items.length && !isDraftingHere && (
                    <button
                      type="button"
                      className="thread-empty-cta"
                      disabled={locked}
                      onClick={() => newThread(project.project_id)}
                    >
                      <Plus size={12}/> {t('nav.newThread')}
                    </button>
                  )}
                  {orderedItems.map(({ thread, child }) => {
                    const summary = snapshot?.thread_summaries?.[thread.thread_id]
                    const state = summary?.badge || thread.state
                    const statusText = statusLabel(state, t)
                    const selected = !draftProjectID && snapshot?.selected?.thread.thread_id === thread.thread_id
                    const unread = !selected && !!unreadThreadIds?.has(thread.thread_id)
                    const isRenaming = renamingId === thread.thread_id
                    const modelText = thread.model ? formatModelName(thread.model) : ''
                    const branchText = thread.env_mode === 'worktree'
                      ? (thread.target_branch || t('draft.worktree'))
                      : ''
                    const originKind = child ? (thread.origin_kind === 'delegate' ? 'delegate' : 'fork') : undefined
                    const originText = originKind === 'delegate'
                      ? t('rail.originDelegate')
                      : originKind === 'fork'
                        ? t('rail.originFork')
                        : ''
                    const rowTitle = [thread.title, originText, statusText, modelText, branchText].filter(Boolean).join(' · ')
                    const rowAriaLabel = [
                      thread.title,
                      originText,
                      statusText,
                      unread ? t('rail.newActivity') : '',
                      modelText,
                      branchText,
                    ].filter(Boolean).join(', ')
                    return (
                      <div
                        key={thread.thread_id}
                        className="thread-row-wrap"
                        data-selected={selected}
                        data-child={child ? 'true' : undefined}
                      >
                        {isRenaming ? (
                          <form
                            className="thread-rename-form"
                            onSubmit={e => {
                              e.preventDefault()
                              commitRename(thread)
                            }}
                          >
                            <Input
                              aria-label={t('rail.renameThread')}
                              autoFocus
                              className="h-7 text-xs px-2"
                              value={renameText}
                              onChange={e => setRenameText(e.target.value)}
                              onBlur={() => commitRename(thread)}
                              onKeyDown={e => {
                                if (e.key === 'Escape') {
                                  e.preventDefault()
                                  setRenamingId(null)
                                }
                              }}
                            />
                          </form>
                        ) : (
                          <>
                            <button
                              type="button"
                              className="thread-row"
                              data-density={railDensity}
                              data-child={child ? 'true' : undefined}
                              onClick={() => choose(thread.thread_id)}
                              onDoubleClick={() => { if (!demo && !locked) startRename(thread) }}
                              aria-label={rowAriaLabel}
                              title={rowTitle}
                              aria-current={selected ? 'true' : undefined}
                            >
                              <div className="thread-row-line">
                                {child && (originKind === 'delegate'
                                  ? <CornerDownRight size={11} className="thread-child-icon" data-origin="delegate" aria-hidden="true"/>
                                  : <GitFork size={11} className="thread-child-icon" data-origin="fork" aria-hidden="true"/>)}
                                <ThreadStatus state={state}/>
                                <span className="truncate flex-1">{thread.title}</span>
                                {unread && <span className="thread-unread-dot" aria-hidden="true"/>}
                                <span className="thread-meta">
                                  <span>{formatRelativeTime(thread.updated_at, t, now)}</span>
                                </span>
                              </div>
                              {railDensity === 'detailed' && (branchText || modelText) && (
                                <div className="thread-subline">
                                  <span className="thread-subline-branch truncate">
                                    {branchText && <><GitBranch size={10} aria-hidden="true"/><span>{branchText}</span></>}
                                  </span>
                                  {modelText && (
                                    <span className="thread-subline-model">
                                      <ModelIcon modelId={thread.model} size={11}/>
                                      <span className="truncate">{modelText}</span>
                                    </span>
                                  )}
                                </div>
                              )}
                            </button>
                            {!demo && (
                              <div className="thread-actions">
                                <Popover open={menuThreadId === thread.thread_id} onOpenChange={open => setMenuThreadId(open ? thread.thread_id : null)}>
                                  <PopoverTrigger asChild>
                                    <Button
                                      size="icon-xs"
                                      variant="ghost"
                                      aria-label={t('rail.threadOptionsFor', { title: thread.title })}
                                      title={t('rail.threadOptions')}
                                      disabled={locked}
                                    >
                                      <Ellipsis size={12}/>
                                    </Button>
                                  </PopoverTrigger>
                                  <PopoverContent side="right" align="start" className="w-44 p-1.5">
                                    <div className="project-menu">
                                      <button type="button" className="project-menu-item" onClick={() => startRename(thread)}>
                                        <PencilLine size={13}/> {t('rail.rename')}
                                      </button>
                                      <button
                                        type="button"
                                        className="project-menu-item"
                                        onClick={() => {
                                          setMenuThreadId(null)
                                          void navigator.clipboard?.writeText(thread.workspace_path).catch(() => {})
                                        }}
                                      >
                                        <Copy size={13}/> {t('rail.copyPath')}
                                      </button>
                                      {desktop && (
                                        <>
                                          <button type="button" className="project-menu-item" onClick={() => { setMenuThreadId(null); onOpenDirectory(thread.workspace_path) }}>
                                            <FolderOpen size={13}/> {t('nav.openFolder')}
                                          </button>
                                          <button type="button" className="project-menu-item" onClick={() => { setMenuThreadId(null); onOpenTerminal(thread.workspace_path) }}>
                                            <Terminal size={13}/> {t('nav.openTerminal')}
                                          </button>
                                        </>
                                      )}
                                      <button
                                        type="button"
                                        className="project-menu-item text-destructive"
                                        onClick={() => {
                                          setMenuThreadId(null)
                                          void submit(() => removeThread(thread, false))
                                        }}
                                      >
                                        <Trash2 size={13}/> {t('rail.archiveThread')}
                                      </button>
                                    </div>
                                  </PopoverContent>
                                </Popover>
                                <Button
                                  size="icon-xs"
                                  variant="ghost"
                                  aria-label={t('rail.archiveThreadNamed', { title: thread.title })}
                                  title={t('rail.archiveThread')}
                                  disabled={locked}
                                  onClick={() => void submit(() => removeThread(thread, false))}
                                >
                                  <Trash2 size={12}/>
                                </Button>
                              </div>
                            )}
                          </>
                        )}
                      </div>
                    )
                  })}
                </div>
              )}
            </section>
          )
        })}
        {filterMode !== 'all' && projects.length > 0 && !threads.some(matchesFilter) && (
          <p className="px-3 py-4 text-xs text-subtle-foreground">
            {t('rail.noMatchingThreads')}
          </p>
        )}
      </div>

      <Dialog open={!!dirtyConfirm} onOpenChange={open => !open && setDirtyConfirm(null)}>
        {dirtyConfirm && (
          <DialogContent className="ah-dialog">
            <DialogTitle>{t('rail.dirtyTitle')}</DialogTitle>
            <DialogDescription className="mt-2 text-sm text-muted-foreground">
              {dirtyBodyBefore}<strong>{dirtyConfirm.title}</strong>{dirtyBodyAfter}
            </DialogDescription>
            <div className="mt-5 flex justify-end gap-2">
              <DialogClose asChild><Button variant="ghost">{t('rail.keepThread')}</Button></DialogClose>
              <Button variant="destructive" disabled={locked} onClick={() => void submit(() => removeThread(dirtyConfirm, true))}>
                {t('rail.discardAndArchive')}
              </Button>
            </div>
          </DialogContent>
        )}
      </Dialog>
    </nav>
  )
}

export function AddFolderForm({ registered }: { registered: (project: Project) => void }) {
  const { locked, submit } = useControls()
  const { t } = useI18n()
  const [hintBefore, hintAfter = ''] = t('rail.addFolderHint').split('--allow')
  return (
    <form
      className="ah-form"
      onSubmit={e => {
        e.preventDefault()
        const data = new FormData(e.currentTarget)
        const path = String(data.get('path') ?? '').trim()
        const name = String(data.get('name') ?? '').trim()
        if (!path) return
        void submit(async () => registered(await api.registerProject(path, name || undefined)))
      }}
    >
      <p className="text-muted-foreground">
        {hintBefore}<code>--allow</code>{hintAfter}
      </p>
      <label>
        {t('rail.folderPath')}
        <Input name="path" required placeholder={t('rail.folderPathPlaceholder')}/>
      </label>
      <label>
        {t('rail.displayName')}
        <Input name="name" placeholder={t('rail.displayNamePlaceholder')}/>
      </label>
      <Button variant="default" type="submit" disabled={locked}>{t('nav.openFolder')}</Button>
    </form>
  )
}
