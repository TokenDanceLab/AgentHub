import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ArrowLeft, ArrowRight, Cpu, Moon, PanelLeft, Settings, Sun } from 'lucide-react'
import { PromptDrafts } from '@/components/ai-elements/PromptDrafts'
import { Button, Dialog, DialogContent, DialogTitle } from '@/components/ui'
import { api, type HarnessProbeResult, type Project } from '@/lib/api'
import {
  bootstrapHost, exitDesktopDemo, openDirectory, openExternalUrl, openTerminal,
  pickProjectDirectory, setDesktopAttentionCount, setDesktopCloseBehavior, startDesktopDemo,
  type CloseBehavior, type HostBootstrap,
} from '@/lib/host'
import { useDisplayZoom } from '@/lib/displayZoom'
import { formatShortcut } from '@/lib/platform'
import { useThemePreference, type ThemePreference } from '@/lib/theme'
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
import { resolveCommands } from '@/features/shell/commandRegistry'
import { Engine, useEngine } from '@/features/shell/controls'
import { Palette } from '@/features/shell/Dialogs'
import {
  useInspectorEntrance, useInspectorResize, useUnreadThreadTracker, useWorkbenchShortcuts,
} from '@/features/shell/useWorkbenchEffects'
import { WelcomeHero } from '@/features/shell/WelcomeHero'
import { WorkbenchToolbar } from '@/features/shell/WorkbenchToolbar'
import logo from '@/assets/agenthub-icon.svg'
import '@/styles/theme.css'
import '@/styles/motion.css'
import '@/features/shell/workbench.css'

export function App() {
  const { t } = useI18n()
  const [connection, setConnection] = useState<ConnectionState>({ status: 'connecting' })
  const [attempt, setAttempt] = useState(0)
  const unauthorized = useCallback(() => {
    setConnection(prev =>
      prev.status === 'ready' && prev.host.mode === 'web'
        ? { status: 'pairing', host: prev.host, submitting: false, error: '' }
        : { status: 'disconnected', reason: 'expired', error: '' },
    )
  }, [])
  const desktopThemeSource = connection.status === 'ready' ? connection.host.themeSource : undefined
  const {
    preference: themePreference,
    dark,
    setPreference: setThemePreference,
    toggleDark,
  } = useThemePreference(desktopThemeSource)

  useEffect(() => {
    let active = true
    bootstrapHost()
      .then(host => { if (active) setConnection({ status: 'ready', host }) })
      .catch(() => {
        if (active) setConnection({ status: 'disconnected', reason: 'error', error: t('gate.desktopHostError') })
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
        themePreference={themePreference}
        onSetThemePreference={setThemePreference}
        toggle={toggleDark}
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
            ? { ...prev, submitting: false, error: t('gate.pairingFailed') }
            : prev,
        )
      }
      onReconnect={() => { setConnection({ status: 'connecting' }); setAttempt(n => n + 1) }}
    />
  )
}

function modalTitle(modal: ModalState, t: ReturnType<typeof useI18n>['t']): string {
  switch (modal.kind) {
    case 'folder': return t('nav.openFolder')
    case 'commands': return t('nav.commandPalette')
    case 'rail': return t('nav.projects')
  }
}

function Workbench({
  host,
  onHostChange,
  unauthorized,
  dark,
  themePreference,
  onSetThemePreference,
  toggle,
}: {
  host: HostBootstrap
  onHostChange: (next: HostBootstrap) => void
  unauthorized: () => void
  dark: boolean
  themePreference: ThemePreference
  onSetThemePreference: (pref: ThemePreference) => void
  toggle: () => void
}) {
  const engine = useEngine(host.demoThreadID || '', unauthorized, host.recovery?.state.thread_id, host.openedFolder)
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
  const [requestedFilePath, setRequestedFilePath] = useState<string | undefined>()
  const [findRequest, setFindRequest] = useState(0)
  const [navHistory, setNavHistory] = useState<{ ids: string[]; index: number }>({ ids: [], index: -1 })
  const desktop = host.mode === 'desktop'
  const displayZoom = useDisplayZoom({ desktop, initialZoom: host.zoomFactor })
  const [closeBehavior, setCloseBehaviorState] = useState<CloseBehavior>(() => host.closeBehavior ?? 'quit')

  useEffect(() => {
    if (host.closeBehavior) setCloseBehaviorState(host.closeBehavior)
  }, [host.closeBehavior])

  const handleCloseBehaviorChange = useCallback((next: CloseBehavior) => {
    setCloseBehaviorState(next)
    if (desktop) {
      void setDesktopCloseBehavior(next)
    }
  }, [desktop])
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
  const projectNames = useMemo(
    () => Object.fromEntries((snapshot?.projects ?? []).map(p => [p.project_id, projectName(p)])),
    [snapshot?.projects],
  )
  const activeProject = detail
    ? projects.find(p => p.project_id === detail.thread.project_id)
    : draftProjectID
      ? projects.find(p => p.project_id === draftProjectID)
      : projects[0]
  const review = useReviewPanel(detail, activeProject, snapshot?.seq)

  useInspectorEntrance(inspector, review.visible)

  const newThread = useCallback((projectId: string) => {
    workbenchActions.setModal(undefined)
    workbenchActions.closeSettings()
    review.show('conversation')
    startDraft(projectId)
  }, [review, startDraft])

  const choose = useCallback((threadId: string, message = '') => {
    workbenchActions.setModal(undefined)
    workbenchActions.closeSettings()
    workbenchActions.clearThreadUnread(threadId)
    setRequestedFilePath(undefined)
    review.show()
    select(threadId, message)
  }, [review, select])

  const duplicateThread = useCallback(() => {
    if (!detail) return
    workbenchActions.setModal(undefined)
    workbenchActions.closeSettings()
    const latestRun = detail.runs?.filter(run => run.kind === 'agent').at(-1)
    void submit(async () => {
      const { thread } = await api.createThread({
        project_id: detail.thread.project_id,
        title: detail.thread.title,
        env_mode: detail.thread.env_mode,
        runtime_mode: detail.thread.runtime_mode,
        model: latestRun?.model || detail.thread.model || undefined,
        reasoning_effort: latestRun?.reasoning_effort || detail.thread.reasoning_effort || undefined,
        target_branch: detail.thread.target_branch || undefined,
        harness_id: latestRun?.harness_id || undefined,
        start_run: false,
      })
      choose(thread.thread_id)
    })
  }, [detail, submit, choose])

  const forkTurn = useCallback((runId: string) => {
    if (!detail) return
    workbenchActions.setModal(undefined)
    workbenchActions.closeSettings()
    void submit(async () => {
      const { thread } = await api.forkThread(detail.thread.thread_id, { after_run_id: runId })
      choose(thread.thread_id)
    })
  }, [detail, submit, choose])

  useUnreadThreadTracker(
    snapshot?.thread_summaries,
    snapshot?.selected?.thread.thread_id,
    draftProjectID,
    settingsView,
    snapshot?.threads ?? undefined,
    choose,
  )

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

  const waitingThreadIds = useMemo(() => {
    const summaries = snapshot?.thread_summaries ?? {}
    const threads = snapshot?.threads ?? []
    const archived = new Set(threads.filter(t => t.state === 'archived').map(t => t.thread_id))
    const ids: string[] = []
    const seen = new Set<string>()
    for (const thread of threads) {
      if (!archived.has(thread.thread_id) && summaries[thread.thread_id]?.badge === 'waiting_interaction') {
        ids.push(thread.thread_id)
        seen.add(thread.thread_id)
      }
    }
    for (const [id, summary] of Object.entries(summaries)) {
      if (summary.badge === 'waiting_interaction' && !seen.has(id) && !archived.has(id)) {
        ids.push(id)
        seen.add(id)
      }
    }
    return ids
  }, [snapshot?.thread_summaries, snapshot?.threads])
  const attentionCount = waitingThreadIds.length

  useEffect(() => {
    document.title = attentionCount > 0 ? `(${attentionCount}) AgentHub` : 'AgentHub'
    setDesktopAttentionCount(attentionCount)
  }, [attentionCount])

  const selectedThreadId = detail?.thread.thread_id
  useEffect(() => {
    if (!selectedThreadId) return
    setNavHistory(prev => {
      if (prev.ids[prev.index] === selectedThreadId) return prev
      const nextIds = [...prev.ids.slice(0, prev.index + 1), selectedThreadId].slice(-30)
      return { ids: nextIds, index: nextIds.length - 1 }
    })
  }, [selectedThreadId])

  const canGoBack = navHistory.index > 0
  const canGoForward = navHistory.index >= 0 && navHistory.index < navHistory.ids.length - 1

  const goBack = useCallback(() => {
    if (navHistory.index <= 0) return
    const nextIdx = navHistory.index - 1
    const targetId = navHistory.ids[nextIdx]
    if (!targetId) return
    setNavHistory(prev => ({ ...prev, index: nextIdx }))
    workbenchActions.closeSettings()
    setRequestedFilePath(undefined)
    select(targetId)
  }, [navHistory, select])

  const goForward = useCallback(() => {
    if (navHistory.index < 0 || navHistory.index >= navHistory.ids.length - 1) return
    const nextIdx = navHistory.index + 1
    const targetId = navHistory.ids[nextIdx]
    if (!targetId) return
    setNavHistory(prev => ({ ...prev, index: nextIdx }))
    workbenchActions.closeSettings()
    setRequestedFilePath(undefined)
    select(targetId)
  }, [navHistory, select])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
      if (e.key === 'ArrowLeft') { e.preventDefault(); goBack() }
      if (e.key === 'ArrowRight') { e.preventDefault(); goForward() }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [goBack, goForward])

  function openSettings(section: SettingsSection, project?: Project) {
    workbenchActions.openSettings(section, project?.project_id)
  }

  const openFileInInspector = useCallback((path: string) => {
    setRequestedFilePath(path)
    review.show('files')
  }, [review])

  const openExternal = useCallback((url: string) => {
    void openExternalUrl(url).catch(report)
  }, [report])

  const jumpToNextWaiting = useCallback(() => {
    if (!waitingThreadIds.length) return
    const currentId = detail?.thread.thread_id
    const currentIndex = currentId ? waitingThreadIds.indexOf(currentId) : -1
    const nextId = waitingThreadIds[(currentIndex + 1) % waitingThreadIds.length]
    if (nextId) choose(nextId)
  }, [waitingThreadIds, detail?.thread.thread_id, choose])

  const findInConversation = useCallback(() => {
    workbenchActions.setModal(undefined)
    workbenchActions.closeSettings()
    if (!detail) return
    setFindRequest(n => n + 1)
  }, [detail])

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
      const { thread } = await api.createThread({ title: t('nav.scratchThread'), start_run: false })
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
  const commands = resolveCommands({
    t,
    activeProjectId: activeProject?.project_id,
    activeProjectName: activeProject ? projectName(activeProject) : undefined,
    hasDetail: !!detail,
    reviewVisible: review.visible,
    supportsDiff: review.supportsDiff,
    desktop,
    demo,
    canExitDemo: !!host.canExitDemo,
    locked,
    waitingThreadCount: attentionCount,
    threads: snapshot?.threads ?? [],
    actions: {
      newThread,
      addFolder,
      startScratch,
      launchDemo,
      leaveDemo,
      toggleReview: () => { workbenchActions.setModal(undefined); review.toggle() },
      openFiles: () => { workbenchActions.setModal(undefined); review.show('files') },
      openSettings: section => openSettings(section),
      toggleTheme: () => { toggle(); workbenchActions.setModal(undefined) },
      chooseThread: choose,
      jumpToNextWaiting,
      findInConversation,
    },
  })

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
      <Button size="icon-xs" variant="ghost" title={`${t('nav.settings')} (${formatShortcut('Mod', ',')})`} aria-label={t('nav.settings')}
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
      aria-label={t('nav.toggleSidebar')}
      title={t('nav.toggleSidebar')}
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
              <img src={logo} alt="" width={18} height={18} className="shrink-0 rounded-[4px]"/>
              <strong>AgentHub</strong>
            </div>
            <div className="rail-history">
              <Button size="icon-xs" variant="ghost" aria-label={t('nav.back')} title={`${t('nav.back')} (${formatShortcut('Alt', '←')})`} disabled={!canGoBack} onClick={goBack}>
                <ArrowLeft size={13}/>
              </Button>
              <Button size="icon-xs" variant="ghost" aria-label={t('nav.forward')} title={`${t('nav.forward')} (${formatShortcut('Alt', '→')})`} disabled={!canGoForward} onClick={goForward}>
                <ArrowRight size={13}/>
              </Button>
              {railToggle}
            </div>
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
            nativeTitleBar={Boolean(host.nativeTitleBar)}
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
            <nav className="ah-mobile" aria-label={t('nav.viewSwitch')}>
              <Button variant={review.pane === 'run' ? 'secondary' : 'ghost'} size="sm" aria-pressed={review.pane === 'run'}
                onClick={() => review.show('conversation')}>{t('nav.conversation')}</Button>
              <Button variant={review.pane === 'review' ? 'secondary' : 'ghost'} size="sm" aria-pressed={review.pane === 'review'}
                onClick={() => review.show(review.supportsDiff ? 'diff' : 'files')}>
                {review.supportsDiff ? t('nav.changesAndFiles') : t('nav.files')}
              </Button>
            </nav>
          )}

          <div className="ah-grid">
            <div className="ah-run">
              <PromptDrafts snapshot={snapshot} recovery={host.recovery}>
                {detail ? (
                  <ExecutionPane
                    key={detail.thread.thread_id}
                    detail={detail}
                    project={activeProject}
                    threads={(snapshot?.threads ?? []).filter(thread => thread.project_id === detail.thread.project_id)}
                    onSendToThread={choose}
                    onForkTurn={forkTurn}
                    onChooseThread={choose}
                    harnesses={harnesses}
                    enabledHarnessIds={enabledHarnessIds}
                    harnessInstalled={harnessInstalled}
                    harnessStatus={harnessStatus}
                    harnessCommands={snapshot?.harness_commands}
                    probingHarnessId={probingHarnessId}
                    favorites={favorites}
                    defaultHarnessId={defaultHarness}
                    online={online}
                    desktop={desktop}
                    liveDelta={liveDelta}
                    refreshKey={snapshot?.seq}
                    onChanged={refresh}
                    onError={report}
                    onToggleFavorite={toggleFavorite}
                    onProbeHarness={probeHarness}
                    onManageAgents={() => openSettings('agents')}
                    onOpenSettings={() => openSettings('general')}
                    onNewThread={activeProject ? () => newThread(activeProject.project_id) : undefined}
                    onOpenChecks={review.supportsDiff ? () => review.show('checks') : undefined}
                    onOpenFiles={() => review.show('files')}
                    onPreviewFile={openFileInInspector}
                    onOpenExternal={openExternal}
                    findRequest={findRequest}
                    findShortcutEnabled={!settingsView}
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
                    threads={(snapshot?.threads ?? []).filter(thread => thread.project_id === activeProject.project_id)}
                    harnessInstalled={harnessInstalled}
                    harnessStatus={harnessStatus}
                    harnessCommands={snapshot?.harness_commands}
                    probingHarnessId={probingHarnessId}
                    favorites={favorites}
                    defaultHarnessId={defaultHarness}
                    online={online}
                    locked={locked}
                    refreshKey={snapshot?.seq}
                    onCreated={choose}
                    onInitGit={() => void submit(() => api.initProjectGit(activeProject.project_id))}
                    onError={report}
                    onToggleFavorite={toggleFavorite}
                    onProbeHarness={probeHarness}
                    onManageAgents={() => openSettings('agents')}
                    onOpenSettings={() => openSettings('general')}
                  />
                ) : (
                  <WelcomeHero
                    harnesses={harnesses}
                    harnessInstalled={harnessInstalled}
                    desktop={desktop}
                    demo={demo}
                    locked={locked}
                    onAddFolder={addFolder}
                    onStartScratch={startScratch}
                    onLaunchDemo={launchDemo}
                    onOpenAgents={() => openSettings('agents')}
                  />
                )}
              </PromptDrafts>
            </div>

            <aside ref={inspector} className="ah-review" id="changes" hidden={!review.visible}>
              {review.visible && (
                <div
                  role="separator"
                  aria-orientation="vertical"
                  aria-label={t('nav.resizeInspector')}
                  className="ah-splitter"
                  onPointerDown={startInspectorResize}
                />
              )}
              {review.visible && detail && (
                <Review
                  key={detail.thread.thread_id}
                  detail={detail}
                  project={activeProject}
                  harnesses={harnesses}
                  seq={snapshot?.seq}
                  tab={review.tab}
                  requestedFilePath={requestedFilePath}
                  onPreviewFile={openFileInInspector}
                  onDuplicateThread={duplicateThread}
                  onTab={tab => review.show(tab === 'overview' ? 'overview' : tab === 'checks' ? 'checks' : tab === 'files' ? 'files' : 'diff')}
                />
              )}
            </aside>
          </div>
        </div>
      </main>

      {settingsView && (
        <SettingsView
          section={settingsView.section}
          onSectionChange={section => workbenchActions.setSettingsSection(section)}
          project={settingsView.projectId ? projects.find(p => p.project_id === settingsView.projectId) : undefined}
          host={host}
          themePreference={themePreference}
          onSetThemePreference={onSetThemePreference}
          zoom={displayZoom.zoom}
          onZoomIn={() => displayZoom.zoomIn()}
          onZoomOut={() => displayZoom.zoomOut()}
          onResetZoom={() => displayZoom.resetZoom()}
          closeBehavior={closeBehavior}
          onSetCloseBehavior={handleCloseBehaviorChange}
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
      )}

      {displayZoom.hudLabel && (
        <div className="ah-zoom-hud" role="status" aria-live="polite">
          {displayZoom.hudLabel}
        </div>
      )}

      <Dialog open={!!modal} onOpenChange={open => !open && workbenchActions.setModal(undefined)}>
        {modal && (
          <DialogContent
            aria-describedby={undefined}
            className={modal.kind === 'rail' ? 'ah-drawer' : modal.kind === 'commands' ? 'ah-dialog ah-dialog-palette' : 'ah-dialog'}
          >
            <DialogTitle className={modal.kind === 'rail' ? 'sr-only' : 'pr-6'}>{modalTitle(modal, t)}</DialogTitle>
            {notice && <p role="alert" className="ah-warning rounded-lg text-xs">{notice}</p>}
            {modal.kind === 'rail' && <>{rail}{tray}</>}
            {modal.kind === 'folder' && <AddFolderForm registered={registered}/>}
            {modal.kind === 'commands' && (
              <Palette
                commands={commands}
                searchHistory={online ? (q, signal) => api.searchHistory(q, { limit: 12, signal }).then(r => r.matches ?? []) : undefined}
                onSelectHistoryMatch={match => { workbenchActions.setModal(undefined); choose(match.thread_id) }}
                projectNames={projectNames}
              />
            )}
          </DialogContent>
        )}
      </Dialog>
    </Engine.Provider>
  )
}
