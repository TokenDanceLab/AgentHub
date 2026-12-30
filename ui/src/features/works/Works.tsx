import { useEffect, useState } from 'react'
import { ChevronRight, CircleCheck, CircleDashed, CircleDot, FolderClosed, FolderPlus, GitPullRequest, LoaderCircle, Plus, Search, ShieldAlert, SquarePen, TriangleAlert } from 'lucide-react'
import { HarnessIcon, HarnessLabel, HarnessProbeInfo } from '@/components/HarnessIcon'
import { Button, Input, Textarea, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { api, ApiError, type HarnessProbeResult, type Repo } from '@/lib/api'
import { useControls } from '../shell/controls'

export function repoName(repo: Repo) {
  return repo.root_path.split(/[\\/]/).filter(Boolean).at(-1) || repo.root_path
}

const workLabels: Record<string, string> = {
  open: 'Ready to start', waiting_interaction: 'Needs approval', running: 'Running', checking: 'Checking',
  failed: 'Run failed', interrupted: 'Interrupted', cancelled: 'Stopped', capture_failed: 'Capture failed',
  draft: 'Ready for review', verified: 'Checks passed', approved: 'Approved', check_failed: 'Check failed',
  rerun_required: 'Rerun required', stale: 'Recapture changes', uncertain: 'Verify delivery',
  delivered: 'Delivered', rejected: 'Rejected', archived: 'Archived',
}

function WorkStatus({ state }: { state: string }) {
  const Icon = state === 'running' || state === 'checking' ? LoaderCircle : state === 'waiting_interaction' ? ShieldAlert :
    ['verified', 'approved', 'delivered'].includes(state) ? CircleCheck :
    ['failed', 'interrupted', 'capture_failed', 'check_failed', 'uncertain', 'stale', 'rerun_required'].includes(state) ? TriangleAlert :
      state === 'draft' ? GitPullRequest : state === 'open' ? CircleDashed : CircleDot
  return <Icon size={15} className="work-status" data-state={state} aria-hidden/>
}

const all = 'all-repositories'

export function Rail({ filter, create, choose, onFilter, add, search, demo }: {
  filter: string; create: () => void; choose: (id: string) => void
  onFilter: (id: string) => void; add: () => void; search: () => void; demo: boolean
}) {
  const { snapshot, locked } = useControls()
  const repos = snapshot?.repos ?? []
  const [closed, setClosed] = useState<Set<string>>(() => new Set())
  function collapse(id: string) {
    setClosed(prev => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }
  return <nav aria-label="Works" className="works-nav">
    <div className="rail-tools">
      <Button className="rail-action" disabled={locked} onClick={create} aria-label="New Work">
        <SquarePen size={16}/>New work<Plus size={15} className="ml-auto text-muted-foreground"/>
      </Button>
      <button className="rail-action" aria-label="Command palette" onClick={search}>
        <Search size={16}/>Search<kbd className="ml-auto">Ctrl K</kbd>
      </button>
    </div>
    <div className="rail-filter">
      <Select value={filter || all} onValueChange={id => onFilter(id === all ? '' : id)}>
        <SelectTrigger size="sm" aria-label="Filter repositories" className="border-0 bg-transparent px-1.5 font-medium text-muted-foreground">
          <SelectValue placeholder="All repositories"/>
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={all}>All repositories</SelectItem>
          {repos.map(r => <SelectItem key={r.repo_id} value={r.repo_id} title={r.root_path}>{repoName(r)}</SelectItem>)}
        </SelectContent>
      </Select>
      <Button size="icon" variant="ghost" title={demo ? 'Demo uses a temporary repository' : 'Add repository'}
        aria-label="Add repository" disabled={locked || demo} onClick={add}><FolderPlus size={16}/></Button>
    </div>
    <div className="rail-list">
      {repos.filter(r => !filter || r.repo_id === filter).map(repo => {
        const works = snapshot?.works?.filter(w => w.repo_id === repo.repo_id) ?? []
        const expanded = !closed.has(repo.repo_id)
        return <section key={repo.repo_id}>
          <button className="repo-row" aria-expanded={expanded} title={repo.root_path} onClick={() => collapse(repo.repo_id)}>
            <FolderClosed size={16}/><span className="truncate">{repoName(repo)}</span>
            <ChevronRight size={14} className="repo-chevron ml-auto"/>
          </button>
          {expanded && <>
            {!works.length && <p className="px-4 py-2 text-xs text-muted-foreground">No work yet</p>}
            {works.map(work => {
              const summary = snapshot?.work_summaries?.[work.work_id]
              const state = summary?.badge || work.state
              const status = workLabels[state] ?? state.replaceAll('_', ' ')
              const agent = snapshot?.harnesses?.find(h => h.id === summary?.harness_id)
              const label = agent?.display_name?.replace(/ \(ACP\)$/, '') || summary?.harness_id
              const target = work.branch_name + ' → ' + work.target_branch
              return <button key={work.work_id} className="work-row" onClick={() => choose(work.work_id)}
                aria-label={[work.title, status, label, work.target_branch].filter(Boolean).join(', ')}
                title={[work.title, status, label, target].filter(Boolean).join(' · ')}
                aria-current={snapshot?.selected?.work.work_id === work.work_id}>
                <WorkStatus state={state}/>
                <span className="min-w-0">
                  <span className="block truncate">{work.title}</span>
                  <span className="work-context">
                    <span>{status}</span>
                    <span className="flex min-w-0 items-center gap-1">
                      {summary?.harness_id && <HarnessIcon id={summary.harness_id} size={13}/>}
                      <span className="truncate">{label || work.target_branch}</span>
                    </span>
                  </span>
                </span>
              </button>
            })}
          </>}
        </section>
      })}
    </div>
  </nav>
}

function useHarnessProbe(id: string) {
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<HarnessProbeResult>()
  useEffect(() => {
    setResult(undefined)
    if (!id) return
    let active = true
    const unavailable = { harness_id: id, protocol: '', available: false }
    api.probeHarness(id).then(probe => {
      if (!active) return
      setResult(probe.harness_id === id ? probe : { ...unavailable, reason: 'Unexpected harness response.' })
    }, error => {
      if (active) setResult({ ...unavailable, reason: error instanceof Error ? error.message : 'Probe failed.' })
    })
    return () => { active = false }
  }, [id, attempt])

  return {
    probe: result?.harness_id === id ? result : undefined,
    retry() {
      setResult(undefined)
      setAttempt(n => n + 1)
    },
  }
}

export function WorkForm({ filter, harness, choose }: {
  filter: string; harness: string; choose: (id: string, notice?: string) => void
}) {
  const { snapshot, submit, locked, online } = useControls()
  const [start, setStart] = useState(true)
  const [repoId, setRepoId] = useState(filter || snapshot?.selected?.work.repo_id)
  const [selected, setSelected] = useState(harness)
  const repo = snapshot?.repos?.find(r => r.repo_id === repoId) ?? snapshot?.repos?.[0]
  const harnesses = snapshot?.harnesses ?? []
  const harnessId = harnesses.find(h => h.id === selected)?.id ?? harnesses[0]?.id ?? ''
  const demo = harnessId === 'demo'
  const { probe, retry } = useHarnessProbe(online && start && !demo ? harnessId : '')
  const unavailable = !harnessId || (probe && probe.available !== true)
  const disabled = locked || !repo || (start && !demo && probe?.available !== true)
  return <form className="ah-form" onSubmit={e => {
    e.preventDefault()
    if (disabled) return
    const data = new FormData(e.currentTarget)
    const field = (key: string) => String(data.get(key) ?? '').trim()
    const target = field('target_branch')
    void submit(async () => {
      try {
        const { work } = await api.create({ repo_id: repo.repo_id, harness_id: harnessId,
          ...(target && { target_branch: target }),
          title: field('title'), goal: field('goal'), start_run: start })
        choose(work.work_id)
      } catch (error) {
        if (!(error instanceof ApiError) || typeof error.details?.created_work_id !== 'string') throw error
        choose(error.details.created_work_id, error.message)
      }
    })
  }}>
    <div>Repository
      <Select name="repo" required value={repo?.repo_id ?? ''} onValueChange={setRepoId}>
        <SelectTrigger aria-label="Repository" className="mt-1.5 w-full"><SelectValue/></SelectTrigger>
        <SelectContent>
          {snapshot?.repos?.map(r => <SelectItem key={r.repo_id} value={r.repo_id}>{r.root_path}</SelectItem>)}
        </SelectContent>
      </Select>
    </div>
    {!demo && repo && <div>
      <label>Target branch<Input key={repo.repo_id} name="target_branch" placeholder={repo.default_branch}
        aria-describedby="branch-hint"/></label>
      <p id="branch-hint" className="mt-1 text-muted-foreground break-all">Leave blank to use the repository default ({repo.default_branch}).</p>
    </div>}
    <div>Agent
      <Select name="harness" disabled={!harnessId} required={start} value={harnessId} onValueChange={setSelected}>
        <SelectTrigger aria-label="Harness" className="mt-1.5 w-full"><SelectValue placeholder="Choose agent"/></SelectTrigger>
        <SelectContent>
          {harnesses.map(h => <SelectItem key={h.id} value={h.id}><HarnessLabel harness={h}/></SelectItem>)}
        </SelectContent>
      </Select>
    </div>
    {!demo && <div className="flex items-center gap-2">
      <p role="status" className="wrap-anywhere min-w-0">{!online ? 'Offline. Waiting to reconnect…' :
        !start ? 'After creating the work, edit its isolated worktree and select Capture.' :
        !harnessId ? 'No harness configured.' : !probe ? 'Checking harness…' : <HarnessProbeInfo result={probe}/>}
        {online && start && unavailable && ' Uncheck “Start run immediately”, create the work, then edit its isolated worktree and select Capture.'}
      </p>
      {probe && unavailable && <Button onClick={retry}>Retry</Button>}
    </div>}
    <label>Title<Input name="title" required placeholder="Fix empty search results"/></label>
    <label>First instruction<Textarea name="goal" required rows={5} placeholder="Describe the change and how to verify it…"/></label>
    <label><input type="checkbox" checked={start} onChange={e => setStart(e.target.checked)}/> Start run immediately</label>
    <Button variant="default" disabled={disabled} type="submit">Create work</Button>
  </form>
}

export function RepoForm({ registered }: { registered: (repo: Repo) => void }) {
  const { locked, submit } = useControls()
  return <form className="ah-form" onSubmit={e => {
    e.preventDefault()
    const data = new FormData(e.currentTarget)
    void submit(async () => registered(await api.register(String(data.get('path')).trim(), String(data.get('branch')).trim())))
  }}>
    <p>Choose a Git repository authorized with <code>--allow</code> when starting the engine.</p>
    <label>Repository path<Input name="path" required placeholder="/path/to/repository"/></label>
    <label>Default branch<Input name="branch" placeholder="Auto-detect" aria-describedby="default-hint"/></label>
    <p id="default-hint" className="text-muted-foreground">Leave blank to let the engine use the currently checked-out branch.</p>
    <Button variant="default" type="submit" disabled={locked}>Register repository</Button>
  </form>
}
