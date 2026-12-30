import { useState } from 'react'
import { FolderGit2, Plus } from 'lucide-react'
import { Button, Input, Textarea } from '@/components/ui'
import { api, type Repo } from '@/lib/api'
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

export function WorkForm({ filter, harness, choose }: {
  filter: string; harness: string; choose: (id: string) => void
}) {
  const { snapshot, submit, locked } = useControls()
  const [start, setStart] = useState(true)
  return <form className="ah-form" onSubmit={e => {
    e.preventDefault()
    const data = new FormData(e.currentTarget)
    const field = (key: string) => String(data.get(key) ?? '').trim()
    void submit(async () => {
      const { work } = await api.create({ repo_id: field('repo'), harness_id: field('harness'),
        title: field('title'), goal: field('goal'), start_run: start })
      choose(work.work_id)
    })
  }}>
    <label>Repository<select className="ah-field" name="repo" required defaultValue={filter || snapshot?.selected?.work.repo_id}>
      {snapshot?.repos?.map(r => <option key={r.repo_id} value={r.repo_id}>{r.root_path}</option>)}
    </select></label>
    <label>Harness<select className="ah-field" required={start} name="harness" defaultValue={harness}>
      {snapshot?.harnesses?.map(h => <option key={h.id} value={h.id}>{h.display_name || h.id}</option>)}
    </select></label>
    <label>Title<Input name="title" required placeholder="Fix empty search results"/></label>
    <label>First instruction<Textarea name="goal" required rows={5} placeholder="Describe the change and how to verify it…"/></label>
    <label><input type="checkbox" checked={start} onChange={e => setStart(e.target.checked)}/> Start run immediately</label>
    <Button variant="default" disabled={locked || (start && !snapshot?.harnesses?.length)} type="submit">Create work</Button>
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
    <label>Default branch<Input name="branch" placeholder="main"/></label>
    <Button variant="default" type="submit" disabled={locked}>Register repository</Button>
  </form>
}
