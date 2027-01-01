import { useCallback, useEffect, useRef, useState } from 'react'
import { Cpu, FolderPlus, Moon, PanelLeft, Settings, Sparkles, Sun } from 'lucide-react'
import { PromptDrafts } from '@/components/ai-elements/PromptDrafts'
import { Button, Dialog, DialogContent, DialogTitle } from '@/components/ui'
import { api, type HarnessProbeResult, type Project } from '@/lib/api'
import {
  bootstrapHost, exitDesktopDemo, openDirectory, openTerminal,
  pickProjectDirectory, startDesktopDemo, type HostBootstrap,
} from '@/lib/host'
import { useI18n } from '@/i18n'
import { useStore } from '@/lib/store'
import { harnessActions, harnessStore } from '@/state/harnessStore'
import { workbenchActions, workbenchStore, type ModalState, type SettingsSection } from '@/state/workbenchStore'
import { AddFolderForm, projectName, ProjectsRail } from '@/features/projects/ProjectsRail'
import { Review } from '@/features/review/Review'
import { useReviewPanel } from '@/features/review/useReviewPanel'
import { DraftThreadCanvas } from '@/features/run/DraftThreadCanvas'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { SettingsView } from '@/features/settings/SettingsView'
import { ConnectionGate, type ConnectionState } from '@/features/shell/ConnectionGate'
import { Engine, useEngine } from '@/features/shell/controls'
import { Palette, type Command } from '@/features/shell/Dialogs'
import {
  useInspectorEntrance, useInspectorResize, useUnreadThreadTracker, useWorkbenchShortcuts,
} from '@/features/shell/useWorkbenchEffects'
import { WorkbenchToolbar } from '@/features/shell/WorkbenchToolbar'
import logo from '@/assets/agenthub-icon.svg'
import '@/styles/theme.css'
import '@/features/shell/workbench.css'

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

  return (
    <ConnectionGate
      connection={connection}
      onPairSuccess={host => setConnection({ status: 'ready', host })}
      onPairSubmitting={() => setConnection(prev => prev.status === 'pairing' ? { ...prev, submitting: true } : prev)}
      onPairFailed={() =>
        setConnection(prev =>
          prev.status === 'pairing'
            ? { ...prev, submitting: false, error: 'Pairing failed. Try a fresh code.' }
            : prev,
        )
      }
      onReconnect={() => { setConnection({ status: 'connecting' }); setAttempt(n => n + 1) }}
    />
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
  const { snapshot, online, reconnecting, locked, submit, select, startDraft, draftProjectID, refresh, report, liveDelta, notice, dismiss } = engine
  const { t } = useI18n()
  const modal = useStore(workbenchStore, s => s.modal)
  const settingsView = useStore(workbenchStore, s => s.settingsView)
  const collapsed = useStore(workbenchStore, s => s.collapsed)
  const inspectorWidth = useStore(workbenchStore, s => s.inspectorWidth)
  const unreadThreads = useStore(workbenchStore, s => s.unreadThreads)
  const probingHarnessId = useStore(harnessStore, s => s.probingHarnessId)
  const localProbeStatus = useStore(harnessStore, s => s.localProbeStatus)
  const favorites = useStore(harnessStore, s => s.favorites)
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

  const startInspectorResize = useInspectorResize(shellRef, inspectorWidth)

  const projects = (snapshot?.projects ?? []).filter(p => p.state !== 'archived')
  const activeProject = detail
    ? projects.find(p => p.project_id === detail.thread.project_id)
    : draftProjectID
      ? projects.find(p => p.project_id === draftProjectID)
      : projects[0]
  const review = useReviewPanel(detail, activeProject, snapshot?.seq)

  useInspectorEntrance(inspector, review.visible)
  useUnreadThreadTracker(snapshot?.thread_summaries, snapshot?.selected?.thread.thread_id, draftProjectID, settingsView)

  const newThread = useCallback((projectId: string) => {
    workbenchActions.setModal(undefined)
    workbenchActions.closeSettings()
    review.show('conversation')
    startDraft(projectId)
  }, [review, startDraft])

  useWorkbenchShortcuts({
    settingsView,
    modal,
    activeProject,
    locked,
    detail,
    supportsInspector: review.supportsInspector,
    onNewThread: newThread,
    onToggleInspector: review.toggle,
  })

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
    void submit(async () => onHostChange(await startDesktopDemo()))
  }

  function leaveDemo() {
    workbenchActions.setModal(undefined)
    void submit(async () => onHostChange(await exitDesktopDemo()))
  }

  function safeOpenDirectory(path: string) { void openDirectory(path).catch(report) }
  function safeOpenTerminal(path: string) { void openTerminal(path).catch(report) }

  const workspacePath = detail?.thread.workspace_path || activeProject?.workspace_root || ''
  const commands: Command[] = [
    ...(activeProject ? [{ label: `New thread in ${projectName(activeProject)}`, run: () => newThread(activeProject.project_id), disabled: locked }] : []),
    { label: 'Open folder', run: addFolder, disabled: locked || demo },
    { label: 'Start scratch thread', run: startScratch, disabled: locked || demo },
    ...(desktop && !demo ? [{ label: 'Try offline demo', run: launchDemo, disabled: locked }] : []),
    ...(desktop && host.canExitDemo ? [{ label: 'Exit demo', run: leaveDemo, disabled: locked }] : []),
    ...(detail
      ? [
          {
            label: review.visible
              ? (review.supportsDiff ? 'Hide changes & files' : 'Hide files')
              : (review.supportsDiff ? 'Show changes' : 'Show workspace files'),
            run: () => { workbenchActions.setModal(undefined); review.toggle() },
          },
          ...(review.supportsDiff
            ? [{ label: 'Browse workspace files', run: () => { workbenchActions.setModal(undefined); review.show('files') } }]
            : []),
        ]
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

  const themeLabel = dark ? t('nav.toggleThemeLight') : t('nav.toggleThemeDark')
  const statusLabel = reconnecting ? t('nav.reconnecting') : online ? t('nav.connected') : t('nav.connecting')
  const tray = (
    <div className="sidebar-footer">
      <button type="button" className="agents-button" aria-label={t('nav.agents')} onClick={() => openSettings('agents')}>
        <Cpu size={14}/> {t('nav.agents')} <span>{harnesses.length}</span>
      </button>
      <Button size="icon-xs" variant="ghost" title={`${t('nav.settings')} (Ctrl+,)`} aria-label={t('nav.settings')}
        onClick={() => openSettings('general')}>
        <Settings size={14}/>
      </Button>
      <span
        className="link-status"
        role="status"
        data-online={!reconnecting}
        title={statusLabel}
        aria-label={statusLabel}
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
          <WorkbenchToolbar
            railToggle={railToggle}
            onSearch={() => workbenchActions.setModal({ kind: 'commands' })}
            settingsOpen={!!settingsView}
            activeProject={activeProject}
            detail={detail}
            demo={demo}
            desktop={desktop}
            canExitDemo={!!host.canExitDemo}
            locked={locked}
            workspacePath={workspacePath}
            supportsDiff={review.supportsDiff}
            reviewVisible={review.visible}
            changes={review.changes}
            onLeaveDemo={leaveDemo}
            onOpenDirectory={safeOpenDirectory}
            onOpenTerminal={safeOpenTerminal}
            onToggleReview={review.toggle}
          />

          {reconnecting && !notice && <p role="status" className="ah-warning text-xs">{t('nav.reconnectingBanner')}</p>}
          {notice && !modal && (
            <div role="alert" className="ah-warning flex items-center gap-2 text-xs">
              <span className="mr-auto break-all">{notice}</span>
              <Button size="xs" variant="ghost" onClick={() => refresh()}>{t('nav.refresh')}</Button>
              <Button size="xs" variant="ghost" onClick={dismiss}>{t('nav.dismiss')}</Button>
            </div>
          )}

          {!settingsView && detail && review.supportsInspector && (
            <nav className="ah-mobile" aria-label="View switch">
              <Button variant={review.pane === 'run' ? 'secondary' : 'ghost'} size="sm" aria-pressed={review.pane === 'run'}
                onClick={() => review.show('conversation')}>Conversation</Button>
              <Button variant={review.pane === 'review' ? 'secondary' : 'ghost'} size="sm" aria-pressed={review.pane === 'review'}
                onClick={() => review.show(review.supportsDiff ? 'diff' : 'files')}>
                {review.supportsDiff ? 'Changes & Files' : 'Files'}
              </Button>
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
                      onOpenSettings={() => openSettings('general')}
                      onNewThread={activeProject ? () => newThread(activeProject.project_id) : undefined}
                      onOpenChecks={review.supportsDiff ? () => review.show('checks') : undefined}
                      onOpenFiles={() => review.show('files')}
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
                      onOpenSettings={() => openSettings('general')}
                    />
                  ) : (
                    <div className="welcome">
                      <img src={logo} alt="" width="44"/>
                      <h1>{t('welcome.title')}</h1>
                      <p>{t('welcome.subtitle')}</p>
                      <div className="flex flex-wrap items-center justify-center gap-2.5">
                        <Button variant="default" size="lg" disabled={locked} onClick={addFolder}>
                          <FolderPlus size={16}/> {t('nav.openFolder')}
                        </Button>
                        <Button variant="secondary" size="lg" disabled={locked} onClick={startScratch}>
                          <Sparkles size={15}/> {t('nav.scratchThread')}
                        </Button>
                        {desktop && !demo && (
                          <Button variant="ghost" size="lg" disabled={locked} onClick={launchDemo}>
                            {t('nav.tryOfflineDemo')}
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
                    onTab={tab => review.show(tab === 'checks' ? 'checks' : tab === 'files' ? 'files' : 'diff')}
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
