import { useRef, useState } from 'react'
import { Check, ChevronDown, ChevronRight, FileDiff, GitBranch, LoaderCircle, PencilLine } from 'lucide-react'
import { HarnessIcon } from '@/components/HarnessIcon'
import { ApprovalCard } from '@/components/ai-elements/ApprovalCard'
import { Conversation, ConversationContent, ConversationScrollButton } from '@/components/ai-elements/Conversation'
import { CopyButton, Message, MessageContent } from '@/components/ai-elements/Message'
import { usePromptDraft } from '@/components/ai-elements/PromptDrafts'
import { isStoppedTurn, PromptInput } from '@/components/ai-elements/PromptInput'
import { Badge, Button, Popover, PopoverContent, PopoverTrigger } from '@/components/ui'
import { api, type Run, type Work } from '@/lib/api'
import type { ExecutionPaneProps } from '@/types/workbench'
import { RunOutput } from './RunOutput'
import './thread.css'

export function ExecutionPane({ detail, harnesses, defaultHarnessId, online, liveDelta, onChanged, onError,
  changes, onReview }: ExecutionPaneProps) {
  const { work, interactions, allowed_actions } = detail
  const agents = detail.runs?.filter(r => r.kind === 'agent' && (r.work_id === undefined || r.work_id === work.work_id)) ?? []
  const [visible, setVisible] = useState(3)
  const run = agents.find(r => r.resource_state !== 'quiescent') ?? agents.at(-1)
  const pending = interactions?.filter(i => i.state === 'pending' && i.run_id === run?.run_id)
  const [busy, setBusy] = useState(false)
  const lock = useRef(false)
  const allowed = (action: string) => online && !busy && !!allowed_actions?.includes(action)
  const canStart = allowed('start_run') && !!harnesses.length && (!run || run.resource_state === 'quiescent')
  const composer = usePromptDraft(work.work_id)
  const input = useRef<HTMLTextAreaElement>(null)

  function draftAction(text: string, attempt?: number) {
    if (!text?.trim() || !harnesses.length) return null
    const occupied = !!composer.draft.text
    return <Button type="button" variant="ghost" size="xs" className="mt-2"
      disabled={!canStart || occupied || !!composer.draft.sending}
      aria-label={attempt === undefined ? 'Use in draft from the first instruction' : 'Use in draft from turn ' + attempt}
      title={occupied ? 'Your draft already contains text.' : 'Review the instruction before sending.'}
      onClick={() => {
        composer.edit({ text })
        input.current?.focus()
      }}>
      <PencilLine size={13}/>Use in draft
    </Button>
  }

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

  const hidden = Math.max(0, agents.length - visible)
  return <section aria-label="Agent Execution" className="execution">
    <Conversation>
      <ConversationContent>
        {hidden > 0 && <Button size="sm" variant="ghost" className="self-center" onClick={() => setVisible(n => n + 3)}>
          Show earlier turns ({hidden})
        </Button>}
        {!run && <div className="manual-start">
          {work.goal && <UserMessage text={work.goal}/>}
          {!!harnesses.length && <div>
            <p>Send an instruction or capture existing worktree edits.</p>
            {draftAction(work.goal)}
          </div>}
        </div>}
        {agents.slice(-visible).map((turn, index) => {
          const current = turn.run_id === run?.run_id
          const harness = harnesses.find(h => h.id === turn.harness_id)
          const prompt = turn.instruction || (!hidden && index === 0 ? work.goal : '')
          return <article key={turn.run_id} className="turn" aria-label={'Turn ' + turn.attempt}>
            {prompt && <UserMessage text={prompt}/>}
            <Message from="assistant">
              <TurnHeader run={turn} name={harness?.display_name || turn.harness_id}
                waiting={current && !!pending?.length}/>
              <MessageContent>
                {current && harness && !harness.capabilities.interactive_permissions && turn.resource_state === 'active' &&
                  <p className="mb-2 text-xs text-muted-foreground">Non-interactive run · Review changes before delivery.</p>}
                <RunOutput run={turn} online={online} liveDelta={current ? liveDelta : null} previous={!current} onError={onError}/>
                {turn.error_message && <p role={current ? 'alert' : undefined} className="mt-2 text-sm text-destructive">{turn.error_message}</p>}
                {isStoppedTurn(turn) && draftAction(turn.instruction, turn.attempt)}
              </MessageContent>
            </Message>
          </article>
        })}
        {pending?.map(item => <ApprovalCard key={item.interaction_id} item={item} boundary={work.worktree_path}
          disabled={!allowed('decide_interaction')}
          decide={(decision, answer) => submit('decide_interaction', () =>
            api.decide(item, decision, answer))}/>)}
        {changes && changes.files > 0 && onReview && <button type="button" className="change-receipt" onClick={onReview}>
          <FileDiff size={16}/><span>{changes.files} {changes.files === 1 ? 'file' : 'files'} changed</span>
          <span className="text-success">+{changes.additions}</span>
          <span className="text-destructive">−{changes.deletions}</span>
          <span className="ml-auto text-muted-foreground">Review</span><ChevronRight size={14}/>
        </button>}
      </ConversationContent>
      <ConversationScrollButton/>
    </Conversation>
    <div className="composer-wrap">
      <PromptInput prompt={composer} inputRef={input} run={run} history={agents} harnesses={harnesses} defaultHarnessId={defaultHarnessId}
        canStart={canStart} canCapture={allowed('capture_revision')} canCancel={allowed('cancel_run')}
        start={(id, instruction, resume) => submit('start_run', () => api.start(work.work_id, id, instruction, resume))}
        capture={() => void submit('capture_revision', () => api.capture(work.work_id))}
        cancel={() => { if (run) void submit('cancel_run', () => api.cancel(run.run_id)) }}/>
      <div className="composer-meta">
        <WorktreeInfo work={work}/>
        {!online ? <Badge variant="warning">Offline</Badge> : <span>Shift + Enter for a new line</span>}
      </div>
    </div>
  </section>
}

function UserMessage({ text }: { text: string }) {
  return <Message from="user"><MessageContent className="user-bubble">{text}</MessageContent></Message>
}

function TurnHeader({ run, name, waiting }: { run: Run; name: string; waiting: boolean }) {
  const active = run.resource_state === 'active'
  const done = run.state === 'completed' && !active
  const demo = run.harness_id === 'demo'
  return <div className="turn-heading">
    <HarnessIcon id={run.harness_id} size={21}/>
    <strong>{demo ? 'AgentHub' : name.replace(/ \(ACP\)$/, '')}</strong>
    {demo && <span>Demo</span>}
    {run.resource_state === 'draining' ? <span>Draining</span> :
      waiting ? <span className="text-warning">Waiting for input</span> :
      done ? <Check size={14} className="text-success" aria-label="Completed"/> :
        <span className="inline-flex items-center gap-1.5">{active && <LoaderCircle size={13} className="motion-safe:animate-spin"/>}{run.state.replaceAll('_', ' ')}</span>}
    {!!run.created_at && <time dateTime={new Date(run.created_at).toISOString()}>
      {new Date(run.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
    </time>}
  </div>
}

function WorktreeInfo({ work }: { work: Work }) {
  return <Popover>
    <PopoverTrigger asChild>
      <Button variant="ghost" size="xs" className="min-w-0 max-w-full shrink px-1.5" aria-label="Worktree details">
        <GitBranch size={13}/><span className="truncate">{work.target_branch}</span><ChevronDown size={12}/>
      </Button>
    </PopoverTrigger>
    <PopoverContent side="top" className="w-[min(25rem,90vw)] p-4">
      <strong className="text-sm">Isolated worktree</strong>
      <div className="mt-2 flex items-center gap-2">
        <code className="flex-1 text-xs break-all">{work.worktree_path}</code>
        <CopyButton value={work.worktree_path} label="Copy worktree path"/>
      </div>
      <p className="mt-3 border-t pt-3 text-xs break-all text-muted-foreground">Target branch · {work.target_branch}</p>
    </PopoverContent>
  </Popover>
}
