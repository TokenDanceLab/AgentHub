import { useCallback, useEffect, useRef, useState } from 'react'
import { Cpu, FolderGit2, Minus, Moon, PanelLeft, PanelRight, Plus, Search, Square, Sun, X } from 'lucide-react'
import { animate } from 'motion/mini'
import { useReviewPanel } from '@/features/review/useReviewPanel'
import { PromptDrafts } from '@/components/ai-elements/PromptDrafts'
import { Button, Dialog, DialogContent, DialogTitle, Input } from '@/components/ui'
import { api, type Repo } from '@/lib/api'
import { bootstrapHost, desktopWindow, exitDesktopDemo, pickRepoDirectory, startDesktopDemo, type HostBootstrap } from '@/lib/host'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { Engine, useEngine } from '@/features/shell/controls'
import { Harnesses, Palette, type Command } from '@/features/shell/Dialogs'
import { Rail, repoName, RepoForm, WorkForm } from '@/features/works/Works'
import { canRun, Review } from '@/features/review/Review'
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
    document.documentElement.dataset.theme = dark ? 'dark' : 'light'
    localStorage.setItem('agenthub.theme', dark ? 'dark' : 'light')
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
    return <Workbench key={connection.host.baseURL} host={connection.host}
      onHostChange={host => setConnection({ status: 'ready', host })}
      unauthorized={unauthorized} dark={dark} toggle={() => setDark(!dark)}/>
  }
  const heading = connection.status === 'pairing' || (connection.status === 'disconnected' && connection.reason === 'expired')
    ? 'Reconnect to AgentHub' : 'Connecting to AgentHub…'
  const alert = connection.status === 'pairing' || connection.status === 'disconnected' ? connection.error : ''
  return <main className="grid place-items-center h-full p-5">
    <div className="max-w-sm">
      <img src={logo} alt="" width="38"/>
      <h1 className="my-4 font-semibold text-lg">{heading}</h1>
      {alert && <p role="alert">{alert}</p>}
      {connection.status === 'pairing' ? <form className="ah-form" onSubmit={async e => {
        e.preventDefault()
        const code = String(new FormData(e.currentTarget).get('code')).trim()
        e.currentTarget.reset()
        setConnection(prev => prev.status === 'pairing' ? { ...prev, submitting: true } : prev)
        try {
          await api.pair(code)
          setConnection({ status: 'ready', host: connection.host })
        } catch {
          setConnection(prev => prev.status === 'pairing'
            ? { ...prev, submitting: false, error: 'Pairing failed. Try a fresh code.' } : prev)
        }
      }}>
        <p>Run <code>agenthub open</code> or enter a new one-time code.</p>
        <label>Pairing code<Input name="code" type="password" autoComplete="off" required/></label>
        <Button variant="default" disabled={connection.submitting} type="submit">Pair</Button>
      </form> : connection.status === 'disconnected' && <Button onClick={() => {
        setConnection({ status: 'connecting' })
        setAttempt(n => n + 1)
      }}>Reconnect</Button>}
    </div>
  </main>
}

const titles = { create: 'New Work', repo: 'Add repository', commands: 'Command palette', harness: 'Harnesses', rail: 'Works' }
type Modal = keyof typeof titles

function Workbench({ host, onHostChange, unauthorized, dark, toggle }: {
  host: HostBootstrap; onHostChange: (next: HostBootstrap) => void; unauthorized: () => void; dark: boolean; toggle: () => void
}) {
  const engine = useEngine(host.demoWorkID || '', unauthorized, host.recovery?.state.work_id)
  const { snapshot, online, locked, submit, select, refresh, report, liveDelta, notice, dismiss, stale } = engine
  const [modal, setModal] = useState<Modal>()
  const [filter, setFilter] = useState('')
  const [collapsed, setCollapsed] = useState(false)
  const inspector = useRef<HTMLElement>(null)
  const desktop = host.mode === 'desktop'
  const detail = snapshot?.selected
  const revision = detail?.revisions?.at(-1)
  const harnesses = snapshot?.harnesses ?? []
  const demo = harnesses.some(h => h.id === 'demo')
  const harness = demo ? 'demo' : harnesses[0]?.id || ''
  const repos = snapshot?.repos ?? []
  const repo = repos.find(r => r.repo_id === detail?.work.repo_id)
  const review = useReviewPanel(detail)

  useEffect(() => {
    const element = inspector.current
    if (!review.visible || !element?.animate || window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
    const motion = animate(element, { opacity: [.7, 1], transform: ['translateX(10px)', 'translateX(0)'] },
      { duration: .18, ease: [.2, .75, .3, 1] })
    return () => motion.cancel()
  }, [review.visible])

  useEffect(() => {
    function shortcut(e: KeyboardEvent) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setModal(prev => prev === 'commands' ? undefined : prev || 'commands')
      }
    }
    window.addEventListener('keydown', shortcut)
    return () => window.removeEventListener('keydown', shortcut)
  }, [])

  function choose(id: string, message = '') {
    setModal(undefined)
    review.show()
    if (filter && snapshot?.works?.find(w => w.work_id === id)?.repo_id !== filter) setFilter('')
    select(id, message)
  }
  function registered(repo: Repo) {
    setModal(undefined)
    setFilter(repo.repo_id)
    review.show()
  }
  function add() {
    if (!desktop) return setModal('repo')
    setModal(undefined)
    void submit(async () => {
      const repo = await pickRepoDirectory()
      if (repo) registered(repo)
    })
  }
  function create() {
    if (repos.length) setModal('create')
    else add()
  }
  function launchDemo() {
    setModal(undefined)
    void submit(async () => {
      onHostChange(await startDesktopDemo())
    })
  }
  function leaveDemo() {
    setModal(undefined)
    void submit(async () => {
      onHostChange(await exitDesktopDemo())
    })
  }
  const commands: Command[] = [
    { label: 'New Work', run: create, disabled: locked },
    { label: 'Add repository', run: add, disabled: locked || demo },
    ...(desktop && !demo ? [{ label: 'Try offline demo', run: launchDemo, disabled: locked }] : []),
    ...(desktop && host.canExitDemo ? [{ label: 'Exit demo', run: leaveDemo, disabled: locked }] : []),
    { label: review.visible ? 'Hide changes' : 'Review changes', disabled: !detail,
      run: () => { setModal(undefined); review.toggle() } },
    { label: 'Toggle theme', run: () => { toggle(); setModal(undefined) } },
    { label: 'Harnesses', run: () => setModal('harness') },
    { label: 'Capture revision', disabled: locked || !detail?.allowed_actions?.includes('capture_revision'),
      run: () => {
        setModal(undefined)
        review.show('diff')
        void submit(() => api.capture(detail!.work.work_id))
      } },
    ...(snapshot?.check_templates ?? []).map(name => ({
      label: 'Run ' + name, disabled: locked || stale || !detail || !revision || !canRun(detail, revision, name),
      run: () => {
        setModal(undefined)
        review.show('checks')
        void submit(() => api.check(revision!, name))
      },
    })),
    ...(snapshot?.works ?? []).map(w => ({ label: 'Switch to ' + w.title, run: () => choose(w.work_id) })),
  ]
  function filterRepos(id: string) {
    setFilter(id)
    const match = snapshot?.works?.find(w => w.repo_id === id)
    if (match && detail?.work.repo_id !== id) choose(match.work_id)
  }
  const rail = <Rail filter={filter} create={create} choose={choose} onFilter={filterRepos}
    add={add} search={() => setModal('commands')} demo={demo}/>
  const themeLabel = dark ? 'Switch to light theme' : 'Switch to dark theme'
  const theme = <Button size="icon" variant="ghost" title={themeLabel} aria-label={themeLabel} onClick={toggle}>
    {dark ? <Sun size={16}/> : <Moon size={16}/>}
  </Button>
  const tray = <div className="sidebar-footer">
    <button className="agents-button" aria-label="Harnesses" onClick={() => setModal('harness')}>
      <Cpu size={16}/> Agents <span>{harnesses.length}</span>
    </button>
    <span className="link-status" role="status" data-online={online} title={online ? 'Connected' : 'Reconnecting'}
      aria-label={online ? 'Connected' : 'Reconnecting'}/>
    {theme}
  </div>
  const branding = <div className="brand"><img src={logo} alt="" width="25"/><strong>AgentHub</strong></div>
  const railToggle = <Button variant="ghost" size="icon" aria-label="Toggle works" title="Toggle works" onClick={() => {
    if (window.innerWidth < 1120) setModal('rail')
    else setCollapsed(!collapsed)
  }}><PanelLeft size={17}/></Button>
  return <Engine.Provider value={engine}>
    <main className="ah-shell tabular-nums" data-collapsed={collapsed} data-review={review.visible} data-pane={review.pane}>
      <aside className="ah-rail">
        <div className="rail-header app-drag">{branding}{railToggle}</div>
        {rail}
        {tray}
      </aside>
      <div className="work-area">
        <header className="ah-toolbar app-drag">
          <div className="compact-nav">
            {railToggle}
            <Button size="icon" variant="ghost" aria-label="Search actions" onClick={() => setModal('commands')}><Search size={16}/></Button>
            <Button size="icon" variant="ghost" aria-label="Create work" disabled={locked} onClick={create}><Plus size={17}/></Button>
          </div>
          {repo && <div className="work-crumb" title={repo.root_path}>
            <FolderGit2 size={15}/><span className="truncate">{repoName(repo)}</span><span className="crumb-sep">/</span>
          </div>}
          <h1 className="truncate">{detail?.work.title || 'Workspace'}</h1>
          {demo && <span className="demo-tag">Demo</span>}
          {desktop && host.canExitDemo && <Button size="sm" variant="ghost" className="app-no-drag" disabled={locked} onClick={leaveDemo}>Exit demo</Button>}
          <div className="flex-1"/>

          {detail && <button type="button" aria-pressed={review.visible} aria-label="Review changes" aria-controls="changes"
            className="changes-toggle" onClick={review.toggle}>
            <PanelRight size={16}/><span>Changes</span>
            {!!review.changes?.files && <span className="change-number">{review.changes.files}</span>}
          </button>}
          {desktop && <div className="ah-window app-no-drag">
            <Button size="icon" variant="ghost" aria-label="Minimize" onClick={desktopWindow.minimize}><Minus size={14}/></Button>
            <Button size="icon" variant="ghost" aria-label="Maximize" onClick={desktopWindow.toggleMaximize}><Square size={12}/></Button>
            <Button size="icon" variant="ghost" aria-label="Close window" onClick={desktopWindow.close}><X size={15}/></Button>
          </div>}
        </header>
        {!online && !notice && <p role="status" className="ah-warning">Connecting to engine · writes paused</p>}
        {notice && !modal && <div role="alert" className="ah-warning flex items-center gap-2">
          <span className="mr-auto break-all">{notice}</span>
          <Button onClick={() => refresh()}>Refresh</Button><Button onClick={dismiss}>Dismiss</Button>
        </div>}
        {detail && <nav className="ah-mobile" aria-label="Workbench">
          <Button variant={review.pane === 'run' ? 'secondary' : 'ghost'} aria-pressed={review.pane === 'run'} onClick={() => review.show('conversation')}>Conversation</Button>
          <Button variant={review.pane === 'review' ? 'secondary' : 'ghost'} aria-pressed={review.pane === 'review'} onClick={() => review.show('diff')}>Review</Button>
        </nav>}
        <div className="ah-grid">
          <div className="ah-run">
            <PromptDrafts snapshot={snapshot} recovery={host.recovery}>
              {detail ? <ExecutionPane key={detail.work.work_id} detail={detail} harnesses={harnesses} defaultHarnessId={harness}
                online={online} liveDelta={liveDelta} onChanged={refresh} onError={report} changes={review.changes}
                onReview={() => review.show('diff')}/>
              : <div className="welcome">
                <img src={logo} alt="" width="48"/>
                <h1>{repos.length ? 'What are you working on?' : 'Connect a repository'}</h1>
                <p>{repos.length ? 'Start a conversation in an isolated worktree.' : 'Choose a local Git repository to start your first task.'}</p>
                <div className="flex flex-wrap items-center justify-center gap-2">
                  <Button variant="default" size="lg" disabled={locked} onClick={create}>
                    <Plus size={16}/>{repos.length ? 'New Work' : 'Add repository'}
                  </Button>
                  {desktop && !demo && !repos.length && <Button variant="secondary" size="lg" disabled={locked} onClick={launchDemo}>
                    Try offline demo
                  </Button>}
                </div>
              </div>}
            </PromptDrafts>
          </div>
          <aside ref={inspector} className="ah-review" id="changes" hidden={!review.visible}>
            {review.visible && detail && <Review key={detail.work.work_id} detail={detail} tab={review.tab} onTab={tab => review.show(tab === 'checks' ? 'checks' : 'diff')}/>}
          </aside>
        </div>
      </div>
    </main>
    <Dialog open={!!modal} onOpenChange={open => !open && setModal(undefined)}>
      {modal && <DialogContent aria-describedby={undefined} className={modal === 'rail' ? 'ah-drawer' : 'ah-dialog'}>
        <DialogTitle className={modal === 'rail' ? 'sr-only' : 'pr-6'}>{titles[modal]}</DialogTitle>
        {notice && <p role="alert" className="ah-warning">{notice}</p>}
        {modal === 'rail' && <>{rail}{tray}</>}
        {modal === 'create' && <WorkForm filter={filter} harness={harness} choose={choose}/>}
        {modal === 'repo' && <RepoForm registered={registered}/>}
        {modal === 'commands' && <Palette commands={commands}/>}
        {modal === 'harness' && <Harnesses/>}
      </DialogContent>}
    </Dialog>
  </Engine.Provider>
}
