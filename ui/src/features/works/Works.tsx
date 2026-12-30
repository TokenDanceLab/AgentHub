import { useEffect, useState } from 'react'
import { FolderGit2, Plus } from 'lucide-react'
import { Button, Input, Textarea } from '@/components/ui'
import { api, ApiError, type Repo } from '@/lib/api'
import { useControls } from '../shell/controls'

export function repoName(repo: Repo) {
  return repo.root_path.split(/[\\/]/).filter(Boolean).at(-1) || repo.root_path
}

export function Rail({ filter, create, choose }: {
  filter: string; create: () => void; choose: (id: string) => void
}) {
  const { snapshot, locked } = useControls()
  return <nav aria-label="Works" className="h-full overflow-auto p-3">
    <Button variant="default" className="w-full h-10" disabled={locked} onClick={create}><Plus size={16}/>New Work</Button>
    {snapshot?.repos?.filter(r => !filter || r.repo_id === filter).map(repo => {
      const works = snapshot.works?.filter(w => w.repo_id === repo.repo_id) ?? []
      return <section key={repo.repo_id}>
        <h2 className="flex gap-2 items-center text-muted-foreground mx-2 mt-6 mb-2 font-semibold" title={repo.root_path}>
          <FolderGit2 size={15}/><span className="mr-auto truncate">{repoName(repo)}</span>{works.length}
        </h2>
        {!works.length && <p className="p-3 text-muted-foreground">No work yet</p>}
        {works.map(work => {
          const summary = snapshot.work_summaries?.[work.work_id]
          const state = summary?.badge || work.state
          return <button key={work.work_id} className="ah-row rounded-md" onClick={() => choose(work.work_id)}
            aria-current={snapshot.selected?.work.work_id === work.work_id}>
            <span className="ah-dot" data-state={state}/>
            <span className="min-w-0">
              <span className="line-clamp-2 font-medium">{work.title}</span>
              <span className="block truncate text-muted-foreground text-[11px] mt-1">
                {summary?.harness_id && summary.harness_id + ' · '}{state === 'waiting_interaction' ? 'Waiting for approval' : state.replaceAll('_', ' ')}
              </span>
            </span>
          </button>
        })}
      </section>
    })}
  </nav>
}

function useHarnessProbe(id: string) {
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<{ id: string; available: boolean; reason?: string }>()
  useEffect(() => {
    setResult(undefined)
    if (!id) return
    let active = true
    api.probeHarness(id).then(probe => {
      if (!active) return
      setResult(probe.harness_id === id
        ? { id, available: probe.available === true, reason: probe.reason }
        : { id, available: false, reason: 'Unexpected harness response.' })
    }, error => {
      if (active) setResult({ id, available: false, reason: error instanceof Error ? error.message : 'Probe failed.' })
    })
    return () => { active = false }
  }, [id, attempt])

  return {
    probe: result?.id === id ? result : undefined,
    retry() {
      setResult(undefined)
      setAttempt(n => n + 1)
    },
  }
}

export function WorkForm({ filter, harness, choose }: {
  filter: string; harness: string; choose: (id: string, notice?: string) => void
}) {
  const { snapshot, submit, locked } = useControls()
  const [start, setStart] = useState(true)
  const [repoId, setRepoId] = useState(filter || snapshot?.selected?.work.repo_id)
  const [selected, setSelected] = useState(harness)
  const repo = snapshot?.repos?.find(r => r.repo_id === repoId) ?? snapshot?.repos?.[0]
  const harnesses = snapshot?.harnesses ?? []
  const harnessId = harnesses.find(h => h.id === selected)?.id ?? harnesses[0]?.id ?? ''
  const demo = harnessId === 'demo'
  const { probe, retry } = useHarnessProbe(start && !demo ? harnessId : '')
  const disabled = locked || !repo || (start && (!harnessId || (!demo && !probe?.available)))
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
    <label>Repository<select className="ah-field" name="repo" required value={repo?.repo_id ?? ''}
      onChange={e => setRepoId(e.target.value)}>
      {snapshot?.repos?.map(r => <option key={r.repo_id} value={r.repo_id}>{r.root_path}</option>)}
    </select></label>
    {!demo && repo && <div>
      <label>Target branch<Input key={repo.repo_id} name="target_branch" placeholder={repo.default_branch}
        aria-describedby="branch-hint"/></label>
      <p id="branch-hint" className="mt-1 text-muted-foreground break-all">Leave blank to use the repository default ({repo.default_branch}).</p>
    </div>}
    <label>Harness<select className="ah-field" required={start} name="harness" value={harnessId}
      onChange={e => setSelected(e.target.value)}>
      {harnesses.map(h => <option key={h.id} value={h.id}>{h.display_name || h.id}</option>)}
    </select></label>
    {start && !demo && <div className="flex items-center gap-2">
      <p role="status" className="break-words min-w-0">{!harnessId ? 'No harness configured.' :
        !probe ? 'Checking harness…' : probe.available ? 'Harness available.' :
          'Harness unavailable. ' + (probe.reason || 'Check your installation.')}
        {(!harnessId || (probe && !probe.available)) && ' Uncheck “Start run immediately” to create work without a run.'}
      </p>
      {probe && !probe.available && <Button onClick={retry}>Retry</Button>}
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
