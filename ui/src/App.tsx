import { useCallback, useEffect, useState } from 'react'
import { Cpu, FolderPlus, Minus, Moon, PanelLeft, Plus, Search, Square, Sun, X } from 'lucide-react'
import { Button, Dialog, DialogContent, DialogTitle, Input } from '@/components/ui'
import { api, type Repo } from '@/lib/api'
import { bootstrapHost, desktopWindow, pickRepoDirectory, type HostBootstrap } from '@/lib/host'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { Engine, useEngine } from '@/features/shell/controls'
import { Harnesses, Palette, type Command } from '@/features/shell/Dialogs'
import { Rail, repoName, RepoForm, WorkForm } from '@/features/works/Works'
import { canRun, Review } from '@/features/review/Review'
import logo from '@/assets/agenthub-icon.svg'
import '@/styles/theme.css'
import '@/features/shell/workbench.css'

export function App() {
  const [host, setHost] = useState<HostBootstrap>()
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const [expired, setExpired] = useState(false)
  const [pending, setPending] = useState(false)
  const unauthorized = useCallback(() => setExpired(true), [])
  const [dark, setDark] = useState(() => localStorage.getItem('agenthub.theme') !== 'light')
  useEffect(() => {
    document.documentElement.dataset.theme = dark ? 'dark' : 'light'
    localStorage.setItem('agenthub.theme', dark ? 'dark' : 'light')
  }, [dark])
  useEffect(() => {
    let active = true
    bootstrapHost().then(value => { if (active) setHost(value) })
      .catch(() => { if (active) setError('Could not connect to the desktop host.') })
    return () => { active = false }
  }, [attempt])

  if (host && !expired) return <Workbench host={host} unauthorized={unauthorized} dark={dark} toggle={() => setDark(!dark)}/>
  return <main className="grid place-items-center h-full p-5">
    <div className="max-w-sm">
      <img src={logo} alt="" width="38"/>
      <h1 className="my-4 font-semibold text-lg">{expired ? 'Reconnect to AgentHub' : 'Connecting to AgentHub…'}</h1>
      {error && <p role="alert">{error}</p>}
      {expired && host?.mode === 'web' ? <form className="ah-form" onSubmit={async e => {
        e.preventDefault()
        const code = String(new FormData(e.currentTarget).get('code')).trim()
        e.currentTarget.reset()
        setPending(true)
        try {
          await api.pair(code)
          setExpired(false)
          setError('')
        } catch { setError('Pairing failed. Try a fresh code.') }
        finally { setPending(false) }
      }}>
        <p>Run <code>agenthub open</code> or enter a new one-time code.</p>
        <label>Pairing code<Input name="code" type="password" autoComplete="off" required/></label>
        <Button variant="default" disabled={pending} type="submit">Pair</Button>
      </form> : (error || expired) && <Button onClick={() => {
        setHost(undefined)
        setExpired(false)
        setError('')
        setAttempt(attempt + 1)
      }}>Reconnect</Button>}
    </div>
  </main>
}

const titles = { create: 'New Work', repo: 'Add repository', commands: 'Command palette', harness: 'Harnesses', rail: 'Works' }
type Modal = keyof typeof titles

function Workbench({ host, unauthorized, dark, toggle }: {
  host: HostBootstrap; unauthorized: () => void; dark: boolean; toggle: () => void
}) {
  const engine = useEngine(host.demoWorkID || '', unauthorized)
  const { snapshot, online, locked, submit, select, refresh, report, liveDelta, notice, dismiss, stale } = engine
  const [modal, setModal] = useState<Modal>()
  const [filter, setFilter] = useState('')
  const [collapsed, setCollapsed] = useState(false)
  const [pane, setPane] = useState('run')
  const [tab, setTab] = useState('diff')
  const desktop = host.mode === 'desktop'
  const detail = snapshot?.selected
  const revision = detail?.revisions?.at(-1)
  const harnesses = snapshot?.harnesses ?? []
  const demo = harnesses.some(h => h.id === 'demo')
  const harness = demo ? 'demo' : harnesses[0]?.id || ''
  const repos = snapshot?.repos ?? []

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
    setPane('run')
    setTab('diff')
    if (filter && snapshot?.works?.find(w => w.work_id === id)?.repo_id !== filter) setFilter('')
    select(id, message)
  }
  function registered(repo: Repo) {
    setModal(undefined)
    setFilter(repo.repo_id)
    setPane('works')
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
  const commands: Command[] = [
    { label: 'New Work', run: create, disabled: locked },
    { label: 'Add repository', run: add, disabled: locked || demo },
    { label: 'Toggle theme', run: () => { toggle(); setModal(undefined) } },
    { label: 'Harnesses', run: () => setModal('harness') },
    { label: 'Capture revision', disabled: locked || !detail?.allowed_actions?.includes('capture_revision'),
      run: () => {
        setModal(undefined)
        setPane('review')
        setTab('diff')
        void submit(() => api.capture(detail!.work.work_id))
      } },
    ...(snapshot?.check_templates ?? []).map(name => ({
      label: 'Run ' + name, disabled: locked || stale || !detail || !revision || !canRun(detail, revision, name),
      run: () => {
        setModal(undefined)
        setPane('review')
        setTab('checks')
        void submit(() => api.check(revision!, name))
      },
    })),
    ...(snapshot?.works ?? []).map(w => ({ label: 'Switch to ' + w.title, run: () => choose(w.work_id) })),
  ]
  const rail = <Rail filter={filter} create={create} choose={choose}/>
  const themeLabel = dark ? 'Switch to light theme' : 'Switch to dark theme'
  return <Engine.Provider value={engine}>
    <main className="ah-shell tabular-nums">
      <header className="ah-toolbar app-drag">
        <img src={logo} width="24" alt="AgentHub"/><strong className="ah-brand">AgentHub</strong>
        <Button variant="ghost" size="icon" className="ah-rail-toggle" aria-label="Toggle works" onClick={() => {
          if (window.innerWidth < 1200) setModal('rail')
          else setCollapsed(!collapsed)
        }}><PanelLeft size={16}/></Button>
        {demo && <span className="text-primary font-medium">Demo</span>}
        <select className="ah-filter" aria-label="Filter repositories" value={filter} onChange={e => {
          setFilter(e.target.value)
          if (e.target.value) {
            const match = snapshot?.works?.find(w => w.repo_id === e.target.value)
            if (match && detail?.work.repo_id !== e.target.value) select(match.work_id)
          }
          setPane('works')
        }}>
          <option value="">All repositories</option>
          {repos.map(r => <option key={r.repo_id} value={r.repo_id} title={r.root_path}>{repoName(r)}</option>)}
        </select>
        <Button size="icon" variant="ghost" title={demo ? "Demo uses a temporary repository" : "Add repository"} aria-label="Add repository" disabled={locked || demo} onClick={add}><FolderPlus size={16}/></Button>
        <div className="flex-1"/>
        <Button size="sm" variant="outline" aria-label="Harnesses" onClick={() => setModal('harness')}><Cpu size={15}/><span>Harnesses · {harnesses.length}</span></Button>
        <Button size="sm" variant="ghost" aria-label="Command palette" onClick={() => setModal('commands')}><Search size={15}/><span>Ctrl K</span></Button>
        <Button variant="ghost" size="icon" aria-label={themeLabel} title={themeLabel} onClick={toggle}>{dark ? <Sun size={16}/> : <Moon size={16}/>}</Button>
        <span className="ah-dot" data-state={online ? 'verified' : 'uncertain'} role="status" aria-label={online ? 'Connected' : 'Reconnecting'}/>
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
      <nav className="ah-mobile" aria-label="Workbench">
        {['works', 'run', 'review'].map(name => <Button key={name} className="capitalize flex-1"
          variant={pane === name ? 'secondary' : 'ghost'} aria-pressed={pane === name} onClick={() => setPane(name)}>{name}</Button>)}
      </nav>
      <div className="ah-grid" data-pane={pane} data-collapsed={collapsed}>
        <aside className="ah-rail">{rail}</aside>
        <div className="ah-run">
          {detail ? <ExecutionPane key={detail.work.work_id} detail={detail} harnesses={harnesses} defaultHarnessId={harness}
            online={online} liveDelta={liveDelta} onChanged={refresh} onError={report} onOpenNewWork={create}/>
          : <div className="h-full grid place-items-center text-center p-6">
            <div><img src={logo} alt="" width="42" className="mx-auto"/>
              <h1 className="font-semibold text-xl mt-4">{repos.length ? 'Start a work item' : 'Connect a repository'}</h1>
              <p className="text-muted-foreground mb-5 mt-2">{repos.length ? 'Run an agent in an isolated Git worktree.' : 'Choose a local Git repository to get started.'}</p>
              <Button variant="default" disabled={locked} onClick={create}><Plus size={16}/>{repos.length ? 'New Work' : 'Add repository'}</Button>
            </div>
          </div>}
        </div>
        <aside className="ah-review">{detail ? <Review key={detail.work.work_id} detail={detail} tab={tab} onTab={setTab}/>
          : <p className="p-6 text-muted-foreground">Select work to review changes.</p>}</aside>
      </div>
    </main>
    <Dialog open={!!modal} onOpenChange={open => !open && setModal(undefined)}>
      {modal && <DialogContent aria-describedby={undefined} className={modal === 'rail' ? 'ah-drawer' : 'ah-dialog'}>
        <DialogTitle>{titles[modal]}</DialogTitle>
        {notice && <p role="alert" className="ah-warning">{notice}</p>}
        {modal === 'rail' && rail}
        {modal === 'create' && <WorkForm filter={filter} harness={harness} choose={choose}/>}
        {modal === 'repo' && <RepoForm registered={registered}/>}
        {modal === 'commands' && <Palette commands={commands}/>}
        {modal === 'harness' && <Harnesses/>}
      </DialogContent>}
    </Dialog>
  </Engine.Provider>
}
