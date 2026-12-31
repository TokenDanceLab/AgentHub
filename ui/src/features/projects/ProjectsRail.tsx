import { useState } from 'react'
import {
  ChevronRight, CircleCheck, CircleDashed, CircleDot, Copy, Ellipsis, Folder, FolderGit2, FolderOpen,
  FolderPlus, Folders, GitBranch, LoaderCircle, PencilLine, Pin, PinOff, Plus, Search, Settings2,
  ShieldAlert, Sparkles, Terminal, Trash2, TriangleAlert,
} from 'lucide-react'
import {
  Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle, Input,
  Popover, PopoverContent, PopoverTrigger,
} from '@/components/ui'
import { api, ApiError, type Project, type Thread } from '@/lib/api'
import { useControls } from '../shell/controls'

export function projectName(project: Project) {
  return project.name?.trim() || project.workspace_root.split(/[\\/]/).filter(Boolean).at(-1) || project.workspace_root
}

function relativeTime(ms?: number) {
  if (!ms) return ''
  const sec = Math.max(0, Math.floor((Date.now() - ms) / 1000))
  if (sec < 60) return 'now'
  const min = Math.floor(sec / 60)
  if (min < 60) return min + 'm'
  const hr = Math.floor(min / 60)
  if (hr < 24) return hr + 'h'
  const day = Math.floor(hr / 24)
  if (day < 30) return day + 'd'
  return Math.floor(day / 30) + 'mo'
}

const statusLabels: Record<string, string> = {
  active: 'Ready',
  open: 'Ready',
  waiting_interaction: 'Needs input',
  running: 'Running',
  checking: 'Checking',
  failed: 'Failed',
  interrupted: 'Interrupted',
  cancelled: 'Stopped',
  capture_failed: 'Failed',
  draft: 'Changes ready',
  verified: 'Checks passed',
  approved: 'Approved',
  check_failed: 'Check failed',
  rerun_required: 'Rerun needed',
  stale: 'Updated',
  uncertain: 'Verify ship',
  delivered: 'Shipped',
  settled: 'Shipped',
  rejected: 'Rejected',
  archived: 'Archived',
}

function ThreadStatus({ state }: { state: string }) {
  const Icon =
    state === 'running' || state === 'checking'
      ? LoaderCircle
      : state === 'waiting_interaction'
        ? ShieldAlert
        : ['verified', 'approved', 'delivered', 'settled'].includes(state)
          ? CircleCheck
          : ['failed', 'interrupted', 'capture_failed', 'check_failed', 'uncertain', 'rerun_required'].includes(state)
            ? TriangleAlert
            : state === 'active' || state === 'open'
              ? CircleDashed
              : CircleDot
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
  const projects = (snapshot?.projects ?? []).filter(p => p.state !== 'archived')
  const threads = (snapshot?.threads ?? []).filter(t => t.state !== 'archived')
  const [closed, setClosed] = useState<Set<string>>(() => new Set())
  const [dirtyConfirm, setDirtyConfirm] = useState<Thread | null>(null)
  const [menuProjectId, setMenuProjectId] = useState<string | null>(null)
  const [menuThreadId, setMenuThreadId] = useState<string | null>(null)
  const [renamingId, setRenamingId] = useState<string | null>(null)
  const [renameText, setRenameText] = useState('')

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
    <nav aria-label="Projects and threads" className="projects-nav">
      <div className="rail-tools">
        <button type="button" className="rail-search" aria-label="Search commands and threads" onClick={search}>
          <Search size={14}/>
          <span>Search</span>
          <kbd className="ml-auto">Ctrl K</kbd>
        </button>
      </div>

      <div className="rail-section-head">
        <span>Projects</span>
        <Button
          size="icon-xs"
          variant="ghost"
          title={demo ? 'Demo uses a temporary folder' : 'Open folder'}
          aria-label="Open folder"
          disabled={locked || demo}
          onClick={addFolder}
        >
          <FolderPlus size={14}/>
        </Button>
      </div>

      <div className="rail-list">
        {!projects.length && (
          <p className="px-3 py-4 text-xs text-subtle-foreground">
            Open any local folder to start a thread.
          </p>
        )}

        {projects.map(project => {
          const items = threads.filter(t => t.project_id === project.project_id)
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
                <div className="project-actions">
                  <Button
                    size="icon-xs"
                    variant="ghost"
                    aria-label={'New thread in ' + projectName(project)}
                    title="New thread"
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
                        aria-label={'Project options for ' + projectName(project)}
                        title="Project options"
                      >
                        <Ellipsis size={14}/>
                      </Button>
                    </PopoverTrigger>
                    <PopoverContent side="right" align="start" className="w-48 p-1.5">
                      <div className="project-menu">
                        {desktop && (
                          <>
                            <button type="button" className="project-menu-item" onClick={() => { setMenuProjectId(null); onOpenDirectory(project.workspace_root) }}>
                              <FolderOpen size={14}/> Open folder
                            </button>
                            <button type="button" className="project-menu-item" onClick={() => { setMenuProjectId(null); onOpenTerminal(project.workspace_root) }}>
                              <Terminal size={14}/> Open terminal
                            </button>
                          </>
                        )}
                        {project.vcs.kind === 'none' && !demo && (
                          <button type="button" className="project-menu-item" disabled={locked} onClick={() => {
                            setMenuProjectId(null)
                            void submit(() => api.initProjectGit(project.project_id))
                          }}>
                            <GitBranch size={14}/> Initialize Git
                          </button>
                        )}
                        <button type="button" className="project-menu-item" onClick={() => { setMenuProjectId(null); openProjectSettings(project) }}>
                          <Settings2 size={14}/> Project settings
                        </button>
                        <button type="button" className="project-menu-item" disabled={locked} onClick={() => {
                          setMenuProjectId(null)
                          void submit(() => api.updateProject(project.project_id, { pinned: !project.pinned }))
                        }}>
                          {project.pinned ? <><PinOff size={14}/> Unpin</> : <><Pin size={14}/> Pin to top</>}
                        </button>
                        {!project.is_scratch && !demo && (
                          <button type="button" className="project-menu-item text-destructive" disabled={locked} onClick={() => {
                            setMenuProjectId(null)
                            void submit(() => api.deleteProject(project.project_id))
                          }}>
                            <Trash2 size={14}/> Remove project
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
                      <Plus size={12}/> New thread
                    </button>
                  )}
                  {items.map(thread => {
                    const summary = snapshot?.thread_summaries?.[thread.thread_id]
                    const state = summary?.badge || thread.state
                    const statusText = statusLabels[state] ?? state.replaceAll('_', ' ')
                    const selected = !draftProjectID && snapshot?.selected?.thread.thread_id === thread.thread_id
                    const unread = !selected && !!unreadThreadIds?.has(thread.thread_id)
                    const isRenaming = renamingId === thread.thread_id
                    return (
                      <div key={thread.thread_id} className="thread-row-wrap" data-selected={selected}>
                        {isRenaming ? (
                          <form
                            className="thread-rename-form"
                            onSubmit={e => {
                              e.preventDefault()
                              commitRename(thread)
                            }}
                          >
                            <Input
                              aria-label="Rename thread"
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
                              onClick={() => choose(thread.thread_id)}
                              onDoubleClick={() => { if (!demo && !locked) startRename(thread) }}
                              aria-label={[thread.title, statusText, unread ? 'New activity' : '', thread.env_mode === 'worktree' ? thread.target_branch : ''].filter(Boolean).join(', ')}
                              title={[thread.title, statusText, thread.env_mode === 'worktree' && thread.branch_name ? thread.branch_name : ''].filter(Boolean).join(' · ')}
                              aria-current={selected ? 'true' : undefined}
                            >
                              <ThreadStatus state={state}/>
                              <span className="truncate flex-1">{thread.title}</span>
                              {unread && <span className="thread-unread-dot" aria-hidden="true"/>}
                              <span className="thread-meta">
                                {thread.env_mode === 'worktree' ? (
                                  <span className="thread-branch-dot" title={'Worktree · ' + (thread.target_branch || '')}>
                                    <GitBranch size={11}/>
                                  </span>
                                ) : null}
                                <span>{relativeTime(thread.updated_at)}</span>
                              </span>
                            </button>
                            {!demo && (
                              <div className="thread-actions">
                                <Popover open={menuThreadId === thread.thread_id} onOpenChange={open => setMenuThreadId(open ? thread.thread_id : null)}>
                                  <PopoverTrigger asChild>
                                    <Button
                                      size="icon-xs"
                                      variant="ghost"
                                      aria-label={'Thread options for ' + thread.title}
                                      title="Thread options"
                                      disabled={locked}
                                    >
                                      <Ellipsis size={12}/>
                                    </Button>
                                  </PopoverTrigger>
                                  <PopoverContent side="right" align="start" className="w-44 p-1.5">
                                    <div className="project-menu">
                                      <button type="button" className="project-menu-item" onClick={() => startRename(thread)}>
                                        <PencilLine size={13}/> Rename
                                      </button>
                                      <button
                                        type="button"
                                        className="project-menu-item"
                                        onClick={() => {
                                          setMenuThreadId(null)
                                          void navigator.clipboard?.writeText(thread.workspace_path).catch(() => {})
                                        }}
                                      >
                                        <Copy size={13}/> Copy path
                                      </button>
                                      {desktop && (
                                        <>
                                          <button type="button" className="project-menu-item" onClick={() => { setMenuThreadId(null); onOpenDirectory(thread.workspace_path) }}>
                                            <FolderOpen size={13}/> Open folder
                                          </button>
                                          <button type="button" className="project-menu-item" onClick={() => { setMenuThreadId(null); onOpenTerminal(thread.workspace_path) }}>
                                            <Terminal size={13}/> Open terminal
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
                                        <Trash2 size={13}/> Archive thread
                                      </button>
                                    </div>
                                  </PopoverContent>
                                </Popover>
                                <Button
                                  size="icon-xs"
                                  variant="ghost"
                                  aria-label={'Archive thread ' + thread.title}
                                  title="Archive thread"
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
      </div>

      <Dialog open={!!dirtyConfirm} onOpenChange={open => !open && setDirtyConfirm(null)}>
        {dirtyConfirm && (
          <DialogContent className="ah-dialog">
            <DialogTitle>Discard uncommitted worktree changes?</DialogTitle>
            <DialogDescription className="mt-2 text-sm text-muted-foreground">
              The isolated worktree for <strong>{dirtyConfirm.title}</strong> has uncommitted edits. Archiving with force will permanently remove that worktree directory.
            </DialogDescription>
            <div className="mt-5 flex justify-end gap-2">
              <DialogClose asChild><Button variant="ghost">Keep thread</Button></DialogClose>
              <Button variant="destructive" disabled={locked} onClick={() => void submit(() => removeThread(dirtyConfirm, true))}>
                Discard &amp; archive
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
        Open any local folder authorized via <code>--allow</code> — Git repository, multi-repo folder, or plain directory.
      </p>
      <label>
        Folder path
        <Input name="path" required placeholder="/path/to/folder"/>
      </label>
      <label>
        Display name
        <Input name="name" placeholder="Optional (defaults to folder name)"/>
      </label>
      <Button variant="default" type="submit" disabled={locked}>Open folder</Button>
    </form>
  )
}
