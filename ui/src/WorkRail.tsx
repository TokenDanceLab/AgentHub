import { useEffect, useRef, useState } from 'react'
import { api, type Detail, type EngineSnapshot, type Harness, type Work } from './api'
import { agentRun, useControls } from './controls'

function summary(detail: Detail) {
  const run = agentRun(detail)
  const state = detail.revisions?.at(-1)?.state
  const badge = detail.deliveries?.some(d => d.state === 'uncertain') ? 'uncertain'
    : detail.interactions?.some(i => i.state === 'pending') || run?.state === 'waiting_interaction' ? 'waiting_interaction'
    : detail.runs?.some(r => r.resource_state !== 'quiescent') ? 'running'
    : state === 'approved' ? 'verified' : state ?? detail.work.state
  return { badge, harness: run?.harness_id }
}

// Only selected contains runs and review state. Project other visible rows
// from the same endpoint, discarding their detail after each refresh.
function WorkRow({ work, snapshot, select }: {
  work: Work; snapshot: EngineSnapshot; select: (id: string) => void
}) {
  const { report } = useControls()
  const selected = snapshot.selected?.work.work_id === work.work_id ? snapshot.selected : undefined
  const [other, setOther] = useState<ReturnType<typeof summary>>()
  useEffect(() => {
    if (selected) {
      setOther(undefined)
      return
    }
    const controller = new AbortController()
    api.snapshot(work.work_id, controller.signal).then(result => {
      if (!controller.signal.aborted && result.selected) setOther(summary(result.selected))
    }).catch(error => {
      if (!controller.signal.aborted) {
        setOther(undefined)
        report(error)
      }
    })
    return () => controller.abort()
  }, [snapshot, selected, work.work_id, report])
  const row = selected ? summary(selected) : other
  const status = row?.badge ?? work.state
  return <button className="work" aria-current={!!selected} onClick={() => select(work.work_id)}>
    <strong>{work.title}</strong>
    <code>{work.branch_name}</code>
    <span className="row"><span className="badge" data-state={status}>{status.replaceAll('_', ' ')}</span>
      {row?.harness && <small>{row.harness}</small>}</span>
  </button>
}

export function HarnessPicker({ harnesses, initial }: { harnesses: Harness[]; initial?: string }) {
  return <select name="harness" aria-label="Harness" defaultValue={initial}>
    {harnesses.map(h => <option key={h.id} value={h.id}>{h.display_name || h.id}</option>)}
  </select>
}

export function WorkRail({ snapshot, select }: { snapshot: EngineSnapshot; select: (id: string) => void }) {
  const { locked, submit } = useControls()
  const [filter, setFilter] = useState('')
  const [start, setStart] = useState(true)
  const dialog = useRef<HTMLDialogElement>(null)
  const repos = snapshot.repos?.filter(repo => repo.state === 'active') ?? []
  const works = snapshot.works?.filter(w => !filter || w.repo_id === filter) ?? []
  const options = repos.map(repo => <option key={repo.repo_id} value={repo.repo_id}>{repo.root_path}</option>)
  const harnesses = snapshot.harnesses ?? []
  const current = snapshot.selected?.work.work_id
  return <nav aria-label="Works" className="rail">
    <h1 className="row"><svg viewBox="0 0 24 24" width="23" height="23" aria-hidden="true">
      <path d="M6 5v14M6 15c0-6 12 0 12-10" /><circle cx="6" cy="5" r="3" />
      <circle cx="18" cy="5" r="3"/><circle cx="6" cy="19" r="3"/>
    </svg>AgentHub</h1>
    <select aria-label="Filter repository" value={filter} onChange={e => {
      const value = e.target.value
      setFilter(value)
      if (value && value !== snapshot.selected?.work.repo_id) {
        const first = snapshot.works?.find(w => w.repo_id === value)
        if (first) select(first.work_id)
      }
    }}><option value="">All repositories</option>{options}</select>
    <details open={!repos.length}>
      <summary>Register repository</summary>
      <form className="stack" onSubmit={async event => {
        event.preventDefault()
        const form = event.currentTarget
        const data = new FormData(form)
        if (await submit('repo', () => api.register(String(data.get('path')).trim(), String(data.get('branch')).trim()))) {
          form.reset()
          form.closest('details')?.removeAttribute('open')
          setFilter('')
        }
      }}>
        <label>Repository path<input name="path" placeholder="/path/to/repo" required /></label>
        <label>Default branch<input name="branch" placeholder="main" /></label>
        <button disabled={locked('repo')}>Register</button>
      </form>
    </details>
    <button className="primary" disabled={!repos.length || locked('create')} onClick={() => dialog.current?.showModal()}>+ New Work</button>
    <h2 className="row">Works <small>{works.length}</small></h2>
    <div className="works">
      {works.map(work => <WorkRow key={work.work_id} work={work} snapshot={snapshot} select={select} />)}
    </div>
    <select className="compact" aria-label="Select work" value={current ?? ''} onChange={e => select(e.target.value)}>
      {!works.length && <option value="">No work</option>}
      {works.map(w => <option key={w.work_id} value={w.work_id}>{w.title} · {w.branch_name}</option>)}
    </select>
    <dialog ref={dialog} aria-labelledby="create-title">
      <form className="stack" onSubmit={async event => {
        event.preventDefault()
        const form = event.currentTarget
        const data = new FormData(form)
        const field = (name: string) => String(data.get(name) ?? '').trim()
        const created = await submit('create', async () => {
          const { work } = await api.create({
            repo_id: field('repo'), title: field('title'), goal: field('goal'),
            start_run: start, harness_id: field('harness'),
          })
          setFilter('')
          select(work.work_id)
        })
        dialog.current?.close()
        if (created) {
          form.reset()
          setStart(true)
        }
      }}>
        <h1 id="create-title">New Work</h1>
        <label>Repository<select key={filter} name="repo" required defaultValue={filter || undefined}>{options}</select></label>
        <label>Title<input name="title" required /></label>
        <label>Goal<textarea name="goal" required rows={4} /></label>
        <HarnessPicker harnesses={harnesses} />
        <label className="row"><input type="checkbox" checked={start} onChange={e => setStart(e.target.checked)} />Start run immediately</label>
        <div className="row">
          <button type="button" onClick={() => dialog.current?.close()}>Cancel</button>
          <button className="primary end" disabled={locked('create') || (start && !harnesses.length)}>Create work</button>
        </div>
      </form>
    </dialog>
  </nav>
}
