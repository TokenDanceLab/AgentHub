import { useRef, useState } from 'react'
import { Bot, GitBranch, Plus, Workflow } from 'lucide-react'
import { ApprovalCard } from '@/components/ai-elements/ApprovalCard'
import { Conversation } from '@/components/ai-elements/Conversation'
import { CopyButton } from '@/components/ai-elements/Message'
import { PromptInput } from '@/components/ai-elements/PromptInput'
import { Badge, Button } from '@/components/ui'
import { api, type Detail } from '@/lib/api'
import type { ExecutionPaneProps } from '@/types/workbench'
import { RunOutput } from './RunOutput'

export function ExecutionPane({ detail, ...props }: ExecutionPaneProps) {
  if (!detail) return <section aria-label="Agent Execution"
    className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center">
    <Workflow size={28} className="text-primary"/>
    <h2 className="text-base font-semibold">Start a work item</h2>
    <p className="text-muted-foreground">Select work or give an agent a new task.</p>
    {props.onOpenNewWork && <Button variant="default" disabled={!props.online} onClick={props.onOpenNewWork}>
      <Plus size={14}/> New work
    </Button>}
  </section>
  return <WorkStream key={detail.work.work_id} detail={detail} {...props}/>
}

function WorkStream({ detail, harnesses, defaultHarnessId, online, liveDelta, onChanged, onError,
  onDecideInteraction }: ExecutionPaneProps & { detail: Detail }) {
  const { work, interactions, allowed_actions, revisions } = detail
  const agents = detail.runs?.filter(r => r.kind === 'agent')
  const run = agents?.find(r => r.resource_state !== 'quiescent') ?? agents?.at(-1)
  const harness = harnesses.find(h => h.id === run?.harness_id)
  const revision = revisions?.at(-1)
  const pending = interactions?.filter(i => i.state === 'pending' && i.run_id === run?.run_id)
  const [busy, setBusy] = useState(false)
  const lock = useRef(false)
  const allowed = (action: string) => online && !busy && !!allowed_actions?.includes(action)

  async function submit(action: string, command: () => Promise<unknown>) {
    if (!allowed(action) || lock.current) return false
    lock.current = true
    setBusy(true)
    try {
      await command()
      onChanged()
      return true
    } catch (error) {
      onError(error)
      return false
    } finally {
      lock.current = false
      setBusy(false)
    }
  }

  return <section aria-label="Agent Execution" className="flex h-full min-h-0 min-w-0 flex-col bg-surface">
    <header className="space-y-1 border-b px-5 py-3">
      <div className="flex items-center gap-2">
        <h1 className="min-w-0 flex-1 truncate text-base font-semibold" title={work.title}>{work.title}</h1>
        {revision && <Badge variant="outline">V{revision.seq}</Badge>}
        {!online && <Badge variant="warning">Offline</Badge>}
      </div>
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <GitBranch size={14} className="shrink-0"/>
        <code className="max-w-1/3 shrink-0 truncate" title={work.target_branch}>{work.target_branch}</code>
        <span>·</span>
        <code className="min-w-0 truncate" title={work.worktree_path}>{work.worktree_path.split(/[\\/]/).slice(-3).join('/')}</code>
        <CopyButton value={work.worktree_path} label="Copy worktree path"/>
      </div>
    </header>
    <Conversation key={'conversation:' + run?.run_id}>
      {(run?.instruction || work.goal) && <div className="ml-auto w-fit max-w-[90%] rounded-2xl rounded-br-sm bg-primary-soft px-4 py-3 whitespace-pre-wrap">
        {run?.instruction || work.goal}
      </div>}
      {run ? <>
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <Bot size={17} className="text-primary"/>
          <strong>{harness?.display_name || run.harness_id}</strong>
          {run.harness_id === 'demo' && <Badge variant="info">Demo</Badge>}
          <span className="text-muted-foreground">Run {run.attempt}</span>
          <Badge variant={run.error_message ? 'destructive' : pending?.length ? 'warning' : 'secondary'}>
            {pending?.length ? 'Waiting for input' : run.state.replaceAll('_', ' ')}
          </Badge>
          {run.resource_state === 'draining' && <Badge>Draining</Badge>}
        </div>
        {harness && !harness.capabilities.interactive_permissions &&
          <p className="text-xs text-muted-foreground">Non-interactive run · Review changes before delivery.</p>}
        <RunOutput run={run} online={online} liveDelta={liveDelta} onError={onError}/>
        {run.error_message && <p role="alert" className="text-destructive">{run.error_message}</p>}
      </> : <p className="text-muted-foreground">Send an instruction or capture existing worktree edits.</p>}
      {pending?.map(item => <ApprovalCard key={item.interaction_id} item={item} boundary={work.worktree_path}
        disabled={!allowed('decide_interaction')}
        decide={(decision, answer) => submit('decide_interaction', () =>
          (onDecideInteraction ?? api.decide)(item, decision, answer))}/>)}
    </Conversation>
    <PromptInput key={run?.run_id} run={run} history={agents ?? []} harnesses={harnesses} defaultHarnessId={defaultHarnessId}
      canStart={allowed('start_run')} canCapture={allowed('capture_revision')} canCancel={allowed('cancel_run')}
      start={(id, instruction, resume) => submit('start_run', () => api.start(work.work_id, id, instruction, resume))}
      capture={() => void submit('capture_revision', () => api.capture(work.work_id))}
      cancel={() => { if (run) void submit('cancel_run', () => api.cancel(run.run_id)) }}/>
  </section>
}
