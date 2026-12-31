import { useCallback, useEffect, useRef, useState } from 'react'
import {
  Cpu, Folder, FolderGit2, FolderOpen, FolderPlus, Folders, GitBranch,
  Minus, Moon, PanelLeft, PanelRight, Search, Settings, Sparkles, Square, Sun, Terminal, X,
} from 'lucide-react'
import { animate } from 'motion/mini'
import { PromptDrafts } from '@/components/ai-elements/PromptDrafts'
import { Button, Dialog, DialogContent, DialogTitle, Input } from '@/components/ui'
import { api, type HarnessProbeResult, type Project } from '@/lib/api'
import {
  bootstrapHost, desktopWindow, exitDesktopDemo, openDirectory, openTerminal,
  pickProjectDirectory, startDesktopDemo, type HostBootstrap,
} from '@/lib/host'
import { useStore } from '@/lib/store'
import { harnessActions, harnessStore } from '@/state/harnessStore'
import {
  MAX_INSPECTOR_WIDTH, MIN_INSPECTOR_WIDTH, workbenchActions, workbenchStore,
  type ModalState, type SettingsSection,
} from '@/state/workbenchStore'
import { AddFolderForm, projectName, ProjectsRail } from '@/features/projects/ProjectsRail'
import { Review } from '@/features/review/Review'
import { useReviewPanel } from '@/features/review/useReviewPanel'
import { DraftThreadCanvas } from '@/features/run/DraftThreadCanvas'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { Engine, useEngine } from '@/features/shell/controls'
import { Palette, type Command } from '@/features/shell/Dialogs'
import { SettingsView } from '@/features/settings/SettingsView'
import logo from '@/assets/agenthub-icon.svg'
import '@/styles/theme.css'
import '@/features/shell/workbench.css'

type ConnectionState =
  | { status: 'connecting' }
  | { status: 'ready'; host: HostBootstrap }
  | { status: 'pairing'; host: HostBootstrap; submitting: boolean; error: string }
  | { status: 'disconnected'; reason: 'error' | 'expired'; error: string }

export function App() {
  const [connection, setConnection] = useState<ConnectionState>({ status: 'connecting' })
  const [attempt, setAttempt] = useState(0)
  const unauthorized = useCallback(() => {
    setConnection(prev =>
      prev.status === 'ready' && prev.host.mode === 'web'
        ? { status: 'pairing', host: prev.host, submitting: false, error: '' }
        : { status: 'disconnected', reason: 'expired', error: '' },
    )
  }, [])
  const [dark, setDark] = useState(() => localStorage.getItem('agenthub.theme') !== 'light')

  useEffect(() => {
    const mode = dark ? 'dark' : 'light'
    document.documentElement.dataset.theme = mode
    localStorage.setItem('agenthub.theme', mode)
    const meta = document.querySelector('meta[name="color-scheme"]')
    if (meta) meta.setAttribute('content', mode)
  }, [dark])

  useEffect(() => {
    let active = true
    bootstrapHost()
      .then(host => { if (active) setConnection({ status: 'ready', host }) })
      .catch(() => {
        if (active) setConnection({ status: 'disconnected', reason: 'error', error: 'Could not connect to the desktop host.' })
      })
    return () => { active = false }
  }, [attempt])

  if (connection.status === 'ready') {
    return (
      <Workbench
        key={connection.host.baseURL}
        host={connection.host}
        onHostChange={host => setConnection({ status: 'ready', host })}
        unauthorized={unauthorized}
        dark={dark}
        onSetDark={setDark}
        toggle={() => setDark(!dark)}
      />
    )
  }

  const heading =
    connection.status === 'pairing' || (connection.status === 'disconnected' && connection.reason === 'expired')
      ? 'Reconnect to AgentHub'
      : 'Connecting to AgentHub…'
  const alert = connection.status === 'pairing' || connection.status === 'disconnected' ? connection.error : ''

  return (
    <main className="grid place-items-center h-full p-5">
      <div className="max-w-sm">
        <img src={logo} alt="" width="38"/>
        <h1 className="my-4 font-semibold text-lg">{heading}</h1>
        {alert && <p role="alert" className="mb-3 text-sm text-destructive">{alert}</p>}
        {connection.status === 'pairing' ? (
          <form
            className="ah-form"
            onSubmit={async e => {
              e.preventDefault()
              const code = String(new FormData(e.currentTarget).get('code')).trim()
              e.currentTarget.reset()
              setConnection(prev => prev.status === 'pairing' ? { ...prev, submitting: true } : prev)
              try {
                await api.pair(code)
                setConnection({ status: 'ready', host: connection.host })
              } catch {
                setConnection(prev =>
                  prev.status === 'pairing'
                    ? { ...prev, submitting: false, error: 'Pairing failed. Try a fresh code.' }
                    : prev,
                )
              }
            }}
          >
            <p>Run <code>agenthub open</code> or enter a one-time pairing code.</p>
            <label>Pairing code<Input name="code" type="password" autoComplete="off" required/></label>
            <Button variant="default" disabled={connection.submitting} type="submit">Pair</Button>
          </form>
        ) : (
          connection.status === 'disconnected' && (
            <Button onClick={() => { setConnection({ status: 'connecting' }); setAttempt(n => n + 1) }}>
              Reconnect
            </Button>
          )
        )}
      </div>
    </main>
  )
}

function modalTitle(modal: ModalState): string {
  switch (modal.kind) {
    case 'folder': return 'Open folder'
    case 'commands': return 'Command palette'
    case 'rail': return 'Projects'
  }
}

function Workbench({
  host,
  onHostChange,
  unauthorized,
  dark,
  onSetDark,
  toggle,
}: {
  host: HostBootstrap
  onHostChange: (next: HostBootstrap) => void
  unauthorized: () => void
  dark: boolean
  onSetDark: (dark: boolean) => void
  toggle: () => void
}) {
  const engine = useEngine(host.demoThreadID || '', unauthorized, host.recovery?.state.thread_id)
  const { snapshot, online, locked, submit, select, startDraft, draftProjectID, refresh, report, liveDelta, notice, dismiss } = engine
  const modal = useStore(workbenchStore, s => s.modal)
  const settingsView = useStore(workbenchStore, s => s.settingsView)
  const collapsed = useStore(workbenchStore, s => s.collapsed)
  const inspectorWidth = useStore(workbenchStore, s => s.inspectorWidth)
  const unreadThreads = useStore(workbenchStore, s => s.unreadThreads)
  const probingHarnessId = useStore(harnessStore, s => s.probingHarnessId)
  const localProbeStatus = useStore(harnessStore, s => s.localProbeStatus)
  const favorites = useStore(harnessStore, s => s.favorites)
  const prevBadgesRef = useRef<Record<string, string>>({})
  const shellRef = useRef<HTMLElement>(null)
  const inspector = useRef<HTMLElement>(null)
  const desktop = host.mode === 'desktop'
  const detail = draftProjectID ? undefined : snapshot?.selected
  const harnesses = snapshot?.harnesses ?? []
  const harnessInstalled = snapshot?.harness_installed
  const harnessStatus: Record<string, HarnessProbeResult> = {
    ...(snapshot?.harness_status ?? {}),
    ...localProbeStatus,
  }
  const enabledHarnessIds = snapshot?.environment?.settings.enabled_harnesses
  const demo = harnesses.some(h => h.id === 'demo')
  const defaultHarness = demo
    ? 'demo'
    : (enabledHarnessIds?.find(id => harnesses.some(h => h.id === id)) ??
        harnesses.find(h => harnessInstalled?.[h.id])?.id ??
        harnesses[0]?.id ??
        '')

  const toggleFavorite = useCallback((harnessId: string, modelId: string, label?: string) => {
    harnessActions.toggleFavorite(harnessId, modelId, label)
  }, [])

  const probeHarness = useCallback((harnessId: string) => {
    harnessActions.probe(harnessId, online, harnesses, report)
  }, [online, harnesses, report])

  useEffect(() => {
    shellRef.current?.style.setProperty('--inspector-width', `${inspectorWidth}px`)
  }, [inspectorWidth])

  function startInspectorResize(e: React.PointerEvent<HTMLDivElement>) {
    if (e.button !== 0) return
    e.preventDefault()
    const startX = e.clientX
    const startWidth = inspectorWidth
    const onMove = (ev: PointerEvent) => {
      const next = Math.min(MAX_INSPECTOR_WIDTH, Math.max(MIN_INSPECTOR_WIDTH, startWidth + (startX - ev.clientX)))
      shellRef.current?.style.setProperty('--inspector-width', `${Math.round(next)}px`)
    }
    const onUp = (ev: PointerEvent) => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      workbenchActions.setInspectorWidth(startWidth + (startX - ev.clientX))
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
  }
  const projects = (snapshot?.projects ?? []).filter(p => p.state !== 'archived')
  const activeProject = detail
    ? projects.find(p => p.project_id === detail.thread.project_id)
    : draftProjectID
      ? projects.find(p => p.project_id === draftProjectID)
      : projects[0]
  const review = useReviewPanel(detail, activeProject, snapshot?.seq)

  useEffect(() => {
    const element = inspector.current
    if (!review.visible || !element?.animate || window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
    const motion = animate(
      element,
      { opacity: [0.72, 1], transform: ['translateX(10px)', 'translateX(0)'] },
      { duration: 0.16, ease: [0.2, 0.75, 0.3, 1] },
    )
    return () => motion.cancel()
  }, [review.visible])

  // Mark background threads unread when a running/checking turn finishes while viewing another thread.
  useEffect(() => {
    const summaries = snapshot?.thread_summaries
    if (!summaries) return
    const prev = prevBadgesRef.current
    const activeId = !draftProjectID && !settingsView ? snapshot?.selected?.thread.thread_id : ''
    const newlyFinished: string[] = []
    for (const [id, summary] of Object.entries(summaries)) {
      const wasActive = prev[id] === 'running' || prev[id] === 'checking'
      const nowIdle = summary.badge !== 'running' && summary.badge !== 'checking'
      if (wasActive && nowIdle && id !== activeId) {
        newlyFinished.push(id)
      }
    }
    const nextBadges: Record<string, string> = {}
    for (const [id, summary] of Object.entries(summaries)) {
      nextBadges[id] = summary.badge
    }
    prevBadgesRef.current = nextBadges
    if (newlyFinished.length > 0) {
      workbenchActions.markThreadsUnread(newlyFinished)
    }
  }, [snapshot?.thread_summaries, snapshot?.selected?.thread.thread_id, draftProjectID, settingsView])

  useEffect(() => {
    function shortcut(e: KeyboardEvent) {
      const mod = e.ctrlKey || e.metaKey
      if (e.key === 'Escape' && settingsView && !modal) {
        e.preventDefault()
        workbenchActions.closeSettings()
        return
      }
      if (!mod) return
      const key = e.key.toLowerCase()
      if (key === 'k') {
        e.preventDefault()
        workbenchActions.toggleModal('commands')
      } else if (key === ',') {
        e.preventDefault()
        workbenchActions.toggleSettings()
      } else if (key === 'b' && !e.shiftKey) {
        e.preventDefault()
        if (window.innerWidth < 1120) workbenchActions.toggleModal('rail')
        else workbenchActions.toggleCollapsed()
      } else if (key === 'n' && !e.shiftKey && activeProject && !locked) {
        e.preventDefault()
        newThread(activeProject.project_id)
      } else if (key === 'd' && e.shiftKey && detail && review.supportsDiff && !settingsView) {
        e.preventDefault()
        review.toggle()
      }
    }
    window.addEventListener('keydown', shortcut)
    return () => window.removeEventListener('keydown', shortcut)
  }, [settingsView, modal, activeProject, locked, detail, review])

  function openSettings(section: SettingsSection, project?: Project) {
    workbenchActions.openSettings(section, project?.project_id)
  }

  function choose(threadId: string, message = '') {
    workbenchActions.setModal(undefined)
    workbenchActions.closeSettings()
    workbenchActions.clearThreadUnread(threadId)
    review.show()
    select(threadId, message)
  }

  function newThread(projectId: string) {
    workbenchActions.setModal(undefined)
    workbenchActions.closeSettings()
    review.show('conversation')
    startDraft(projectId)
  }

  function registered(project: Project) {
    workbenchActions.setModal(undefined)
    workbenchActions.closeSettings()
    startDraft(project.project_id)
  }

  function addFolder() {
    if (!desktop) return workbenchActions.setModal({ kind: 'folder' })
    workbenchActions.setModal(undefined)
    void submit(async () => {
      const project = await pickProjectDirectory()
      if (project) registered(project)
    })
  }

  function startScratch() {
    workbenchActions.setModal(undefined)
    void submit(async () => {
      const existing = projects.find(p => p.is_scratch)
      if (existing) {
        startDraft(existing.project_id)
        return
      }
      const { thread } = await api.createThread({ title: 'Scratch thread', start_run: false })
      choose(thread.thread_id)
    })
  }

  function launchDemo() {
    workbenchActions.setModal(undefined)
    void submit(async () => {
      onHostChange(await startDesktopDemo())
    })
  }

  function leaveDemo() {
    workbenchActions.setModal(undefined)
    void submit(async () => {
      onHostChange(await exitDesktopDemo())
    })
  }

  function safeOpenDirectory(path: string) {
    void openDirectory(path).catch(report)
  }

  function safeOpenTerminal(path: string) {
    void openTerminal(path).catch(report)
  }

  const workspacePath = detail?.thread.workspace_path || activeProject?.workspace_root || ''

  const commands: Command[] = [
    ...(activeProject ? [{ label: `New thread in ${projectName(activeProject)}`, run: () => newThread(activeProject.project_id), disabled: locked }] : []),
    { label: 'Open folder', run: addFolder, disabled: locked || demo },
    { label: 'Start scratch thread', run: startScratch, disabled: locked || demo },
    ...(desktop && !demo ? [{ label: 'Try offline demo', run: launchDemo, disabled: locked }] : []),
    ...(desktop && host.canExitDemo ? [{ label: 'Exit demo', run: leaveDemo, disabled: locked }] : []),
    ...(review.supportsDiff && detail
      ? [{ label: review.visible ? 'Hide changes' : 'Show changes', run: () => { workbenchActions.setModal(undefined); review.toggle() } }]
      : []),
    { label: 'Settings', run: () => openSettings('general') },
    { label: 'Agents & Models', run: () => openSettings('agents') },
    { label: 'Keyboard shortcuts', run: () => openSettings('shortcuts') },
    { label: 'About AgentHub', run: () => openSettings('about') },
    { label: 'Toggle theme', run: () => { toggle(); workbenchActions.setModal(undefined) } },
    ...(snapshot?.threads ?? []).filter(t => t.state !== 'archived').map(t => ({
      label: 'Switch to ' + t.title,
      run: () => choose(t.thread_id),
    })),
  ]

  const rail = (
    <ProjectsRail
      choose={choose}
      newThread={newThread}
      addFolder={addFolder}
      search={() => workbenchActions.setModal({ kind: 'commands' })}
      openProjectSettings={project => openSettings('project', project)}
      onOpenDirectory={safeOpenDirectory}
      onOpenTerminal={safeOpenTerminal}
      unreadThreadIds={unreadThreads}
      desktop={desktop}
      demo={demo}
    />
  )

  const themeLabel = dark ? 'Switch to light theme' : 'Switch to dark theme'
  const tray = (
    <div className="sidebar-footer">
      <button type="button" className="agents-button" aria-label="Agents" onClick={() => openSettings('agents')}>
        <Cpu size={14}/> Agents <span>{harnesses.length}</span>
      </button>
      <Button size="icon-xs" variant="ghost" title="Settings (Ctrl+,)" aria-label="Workspace settings"
        onClick={() => openSettings('general')}>
        <Settings size={14}/>
      </Button>
      <span
        className="link-status"
        role="status"
        data-online={online}
        title={online ? 'Connected' : 'Reconnecting'}
        aria-label={online ? 'Connected' : 'Reconnecting'}
      />
      <Button size="icon-xs" variant="ghost" title={themeLabel} aria-label={themeLabel} onClick={toggle}>
        {dark ? <Sun size={14}/> : <Moon size={14}/>}
      </Button>
    </div>
  )

  const railToggle = (
    <Button
      variant="ghost"
      size="icon-xs"
      aria-label="Toggle sidebar"
      title="Toggle sidebar"
      onClick={() => {
        if (window.innerWidth < 1120) workbenchActions.setModal({ kind: 'rail' })
        else workbenchActions.toggleCollapsed()
      }}
    >
      <PanelLeft size={16}/>
    </Button>
  )

  const CrumbIcon = activeProject?.is_scratch
    ? Sparkles
    : activeProject?.vcs.kind === 'git'
      ? FolderGit2
      : activeProject?.vcs.kind === 'multi_repo'
        ? Folders
        : Folder

  return (
    <Engine.Provider value={engine}>
      <main ref={shellRef} className="ah-shell tabular-nums" data-collapsed={collapsed} data-review={review.visible} data-pane={review.pane}>
        <aside className="ah-rail">
          <div className="rail-header app-drag">
            <div className="brand">
              <img src={logo} alt="" width="22"/>
              <strong>AgentHub</strong>
            </div>
            {railToggle}
          </div>
          {rail}
          {tray}
        </aside>

        <div className="work-area">
          <header className="ah-toolbar app-drag">
            <div className="compact-nav">
              {railToggle}
              <Button size="icon-xs" variant="ghost" aria-label="Search" onClick={() => workbenchActions.setModal({ kind: 'commands' })}>
                <Search size={15}/>
              </Button>
            </div>

            {!settingsView && activeProject && (
              <div className="work-crumb" title={activeProject.workspace_root}>
                <CrumbIcon size={14}/>
                <span className="truncate">{projectName(activeProject)}</span>
                <span className="crumb-sep">/</span>
              </div>
            )}

            <h1 className="truncate">
              {settingsView ? 'Settings' : detail ? detail.thread.title : activeProject ? 'New thread' : 'AgentHub'}
            </h1>

            {!settingsView && detail?.thread.env_mode === 'worktree' && detail.thread.target_branch && (
              <span className="branch-pill" title={detail.thread.branch_name || detail.thread.target_branch}>
                <GitBranch size={11}/>
                <span>{detail.thread.target_branch}</span>
              </span>
            )}

            {demo && <span className="demo-tag">Demo</span>}
            {desktop && host.canExitDemo && (
              <Button size="xs" variant="ghost" className="app-no-drag" disabled={locked} onClick={leaveDemo}>
                Exit demo
              </Button>
            )}

            <div className="flex-1"/>

            {!settingsView && desktop && workspacePath && (
              <div className="toolbar-actions app-no-drag">
                <Button size="icon-xs" variant="ghost" title="Open folder" aria-label="Open folder"
                  onClick={() => safeOpenDirectory(workspacePath)}>
                  <FolderOpen size={14}/>
                </Button>
                <Button size="icon-xs" variant="ghost" title="Open terminal" aria-label="Open terminal"
                  onClick={() => safeOpenTerminal(workspacePath)}>
                  <Terminal size={14}/>
                </Button>
              </div>
            )}

            {!settingsView && detail && review.supportsDiff && (
              <button
                type="button"
                aria-pressed={review.visible}
                aria-label="Toggle changes inspector"
                aria-controls="changes"
                className="changes-toggle"
                onClick={review.toggle}
              >
                <PanelRight size={14}/>
                <span>Changes</span>
                {!!review.changes?.files && (
                  <span className="diff-pill-counts">
                    <span className="text-diff-add-text">+{review.changes.additions}</span>
                    <span className="text-diff-del-text">−{review.changes.deletions}</span>
                  </span>
                )}
              </button>
            )}

            {desktop && (
              <div className="ah-window app-no-drag">
                <Button size="icon-xs" variant="ghost" aria-label="Minimize" onClick={desktopWindow.minimize}>
                  <Minus size={14}/>
                </Button>
                <Button size="icon-xs" variant="ghost" aria-label="Maximize" onClick={desktopWindow.toggleMaximize}>
                  <Square size={11}/>
                </Button>
                <Button size="icon-xs" variant="ghost" aria-label="Close window" onClick={desktopWindow.close}>
                  <X size={14}/>
                </Button>
              </div>
            )}
          </header>

          {!online && !notice && <p role="status" className="ah-warning text-xs">Reconnecting to local engine…</p>}
          {notice && !modal && (
            <div role="alert" className="ah-warning flex items-center gap-2 text-xs">
              <span className="mr-auto break-all">{notice}</span>
              <Button size="xs" variant="ghost" onClick={() => refresh()}>Refresh</Button>
              <Button size="xs" variant="ghost" onClick={dismiss}>Dismiss</Button>
            </div>
          )}

          {!settingsView && detail && review.supportsDiff && (
            <nav className="ah-mobile" aria-label="View switch">
              <Button variant={review.pane === 'run' ? 'secondary' : 'ghost'} size="sm" aria-pressed={review.pane === 'run'}
                onClick={() => review.show('conversation')}>Conversation</Button>
              <Button variant={review.pane === 'review' ? 'secondary' : 'ghost'} size="sm" aria-pressed={review.pane === 'review'}
                onClick={() => review.show('diff')}>Changes</Button>
            </nav>
          )}

          {settingsView ? (
            <SettingsView
              section={settingsView.section}
              onSectionChange={section => workbenchActions.setSettingsSection(section)}
              project={settingsView.projectId ? projects.find(p => p.project_id === settingsView.projectId) : undefined}
              host={host}
              dark={dark}
              onSetDark={onSetDark}
              harnessStatus={harnessStatus}
              probingHarnessId={probingHarnessId}
              favorites={favorites}
              onProbeHarness={probeHarness}
              onToggleFavorite={toggleFavorite}
              onOpenDirectory={safeOpenDirectory}
              onOpenTerminal={safeOpenTerminal}
              onLaunchDemo={desktop && !demo ? launchDemo : undefined}
              onExitDemo={desktop && host.canExitDemo ? leaveDemo : undefined}
              onClose={() => workbenchActions.closeSettings()}
            />
          ) : (
          <div className="ah-grid">
            <div className="ah-run">
              <PromptDrafts snapshot={snapshot} recovery={host.recovery}>
                {detail ? (
                  <ExecutionPane
                    key={detail.thread.thread_id}
                    detail={detail}
                    project={activeProject}
                    harnesses={harnesses}
                    enabledHarnessIds={enabledHarnessIds}
                    harnessInstalled={harnessInstalled}
                    harnessStatus={harnessStatus}
                    probingHarnessId={probingHarnessId}
                    favorites={favorites}
                    defaultHarnessId={defaultHarness}
                    online={online}
                    desktop={desktop}
                    liveDelta={liveDelta}
                    onChanged={refresh}
                    onError={report}
                    onToggleFavorite={toggleFavorite}
                    onProbeHarness={probeHarness}
                    onManageAgents={() => openSettings('agents')}
                    changes={review.changes}
                    onReview={review.supportsDiff ? () => review.show('diff') : undefined}
                    onOpenDirectory={desktop ? safeOpenDirectory : undefined}
                    onOpenTerminal={desktop ? safeOpenTerminal : undefined}
                  />
                ) : activeProject ? (
                  <DraftThreadCanvas
                    key={activeProject.project_id}
                    project={activeProject}
                    environment={snapshot?.environment?.settings}
                    harnesses={harnesses}
                    harnessInstalled={harnessInstalled}
                    harnessStatus={harnessStatus}
                    probingHarnessId={probingHarnessId}
                    favorites={favorites}
                    defaultHarnessId={defaultHarness}
                    online={online}
                    locked={locked}
                    onCreated={choose}
                    onInitGit={() => void submit(() => api.initProjectGit(activeProject.project_id))}
                    onError={report}
                    onToggleFavorite={toggleFavorite}
                    onProbeHarness={probeHarness}
                    onManageAgents={() => openSettings('agents')}
                  />
                ) : (
                  <div className="welcome">
                    <img src={logo} alt="" width="44"/>
                    <h1>What should we work on?</h1>
                    <p>
                      Open any local folder — Git repository, multi-repo workspace, or plain directory.
                    </p>
                    <div className="flex flex-wrap items-center justify-center gap-2.5">
                      <Button variant="default" size="lg" disabled={locked} onClick={addFolder}>
                        <FolderPlus size={16}/> Open folder
                      </Button>
                      <Button variant="secondary" size="lg" disabled={locked} onClick={startScratch}>
                        <Sparkles size={15}/> Scratch thread
                      </Button>
                      {desktop && !demo && (
                        <Button variant="ghost" size="lg" disabled={locked} onClick={launchDemo}>
                          Try offline demo
                        </Button>
                      )}
                    </div>
                  </div>
                )}
              </PromptDrafts>
            </div>

            <aside ref={inspector} className="ah-review" id="changes" hidden={!review.visible}>
              {review.visible && (
                <div
                  role="separator"
                  aria-orientation="vertical"
                  aria-label="Resize changes inspector"
                  className="ah-splitter"
                  onPointerDown={startInspectorResize}
                />
              )}
              {review.visible && detail && (
                <Review
                  key={detail.thread.thread_id}
                  detail={detail}
                  project={activeProject}
                  seq={snapshot?.seq}
                  tab={review.tab}
                  onTab={tab => review.show(tab === 'checks' ? 'checks' : 'diff')}
                />
              )}
            </aside>
          </div>
          )}
        </div>
      </main>

      <Dialog open={!!modal} onOpenChange={open => !open && workbenchActions.setModal(undefined)}>
        {modal && (
          <DialogContent aria-describedby={undefined} className={modal.kind === 'rail' ? 'ah-drawer' : 'ah-dialog'}>
            <DialogTitle className={modal.kind === 'rail' ? 'sr-only' : 'pr-6'}>{modalTitle(modal)}</DialogTitle>
            {notice && <p role="alert" className="ah-warning rounded-lg text-xs">{notice}</p>}
            {modal.kind === 'rail' && <>{rail}{tray}</>}
            {modal.kind === 'folder' && <AddFolderForm registered={registered}/>}
            {modal.kind === 'commands' && <Palette commands={commands}/>}
          </DialogContent>
        )}
      </Dialog>
    </Engine.Provider>
  )
}
