import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Check, ChevronDown, ChevronRight, CornerDownRight, FileDiff, FolderOpen, GitBranch, Laptop,
  LoaderCircle, PencilLine, Play, Terminal, Trash2,
} from 'lucide-react'
import { HarnessIcon, ModelIcon } from '@/components/HarnessIcon'
import { ApprovalCard } from '@/components/ai-elements/ApprovalCard'
import { Conversation, ConversationContent, ConversationScrollButton } from '@/components/ai-elements/Conversation'
import { CopyButton, Message, MessageContent } from '@/components/ai-elements/Message'
import { usePromptDraft } from '@/components/ai-elements/PromptDrafts'
import { isStoppedTurn, PromptInput } from '@/components/ai-elements/PromptInput'
import { Badge, Button, Popover, PopoverContent, PopoverTrigger } from '@/components/ui'
import { api, type QueuedTurn, type Run, type RuntimeMode, type Thread } from '@/lib/api'
import { formatEffortName, formatModelName } from '@/lib/modelFormat'
import type { ExecutionPaneProps } from '@/types/workbench'
import { RunOutput } from './RunOutput'
import './thread.css'

export function ExecutionPane({
  detail,
  harnesses,
  enabledHarnessIds,
  harnessInstalled,
  harnessStatus,
  probingHarnessId,
  favorites,
  defaultHarnessId,
  online,
  desktop,
  liveDelta,
  onChanged,
  onError,
  onToggleFavorite,
  onProbeHarness,
  onManageAgents,
  onOpenSettings,
  onNewThread,
  onOpenChecks,
  onOpenFiles,
  changes,
  onReview,
  onOpenDirectory,
  onOpenTerminal,
}: ExecutionPaneProps) {
  const { thread, interactions, allowed_actions } = detail
  const queue = detail.queue ?? []
  const agents = detail.runs?.filter(r => r.kind === 'agent' && (r.thread_id === undefined || r.thread_id === thread.thread_id)) ?? []
  const [visible, setVisible] = useState(4)
  const [runtimeMode, setRuntimeMode] = useState<RuntimeMode>(thread.runtime_mode || 'auto_edit')
  const run = agents.find(r => r.resource_state !== 'quiescent') ?? agents.at(-1)
  const activeRun = run && run.resource_state !== 'quiescent'
  const pending = interactions?.filter(i => i.state === 'pending' && i.run_id === run?.run_id)
  const [busy, setBusy] = useState(false)
  const lock = useRef(false)
  const allowed = (action: string) => online && !busy && !!allowed_actions?.includes(action)
  const canStart = allowed('start_run') && !!harnesses.length && !activeRun
  const canQueue = online && !busy && !!harnesses.length && !!activeRun
  const composer = usePromptDraft(thread.thread_id)
  const input = useRef<HTMLTextAreaElement>(null)

  function draftAction(text: string, attempt?: number) {
    if (!text?.trim() || !harnesses.length) return null
    const occupied = !!composer.draft.text
    return (
      <Button
        type="button"
        variant="ghost"
        size="xs"
        className="mt-2"
        disabled={!canStart || occupied || !!composer.draft.sending}
        aria-label={attempt === undefined ? 'Edit prompt' : 'Reuse prompt from turn ' + attempt}
        title={occupied ? 'Clear the composer first' : 'Edit and resend'}
        onClick={() => {
          composer.edit({ text })
          input.current?.focus()
        }}
      >
        <PencilLine size={13}/> Reuse prompt
      </Button>
    )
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

  async function enqueueAction(command: () => Promise<unknown>) {
    if (!online || busy || lock.current) return false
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

  function editQueuedItem(item: QueuedTurn) {
    if (composer.draft.text.trim()) return
    void enqueueAction(async () => {
      await api.deleteQueuedTurn(thread.thread_id, item.queue_id)
      composer.edit({
        text: item.instruction,
        selection: item.harness_id,
        model: item.model,
        reasoningEffort: item.reasoning_effort,
      })
      input.current?.focus()
    })
  }

  function sendQueuedNow(item: QueuedTurn) {
    void enqueueAction(async () => {
      await api.deleteQueuedTurn(thread.thread_id, item.queue_id)
      await api.startRun(thread.thread_id, item.harness_id, item.instruction, item.resume_session, item.runtime_mode, {
        model: item.model || undefined,
        reasoning_effort: item.reasoning_effort || undefined,
      })
    })
  }

  async function handleRuntimeChange(next: RuntimeMode) {
    setRuntimeMode(next)
    if (online && next !== thread.runtime_mode) {
      try {
        await api.updateThread(thread.thread_id, { runtime_mode: next })
        onChanged()
      } catch (error) {
        onError(error)
      }
    }
  }

  const searchFiles = useCallback(
    (q: string, signal?: AbortSignal) => api.listFiles('thread', thread.thread_id, q, 25, signal).then(r => r.files),
    [thread.thread_id],
  )
  const uploadAttachment = useCallback(
    async (file: File) => {
      try {
        const res = await api.uploadAttachment('thread', thread.thread_id, file)
        return { path: res.path, name: res.name, mimeType: res.mime_type, size: res.size }
      } catch (error) {
        onError(error)
        return null
      }
    },
    [thread.thread_id, onError],
  )

  const slashCommands = useMemo(() => [
    ...(onReview ? [{ id: 'diff', label: 'Changes', description: 'Open live workspace diff', run: onReview }] : []),
    ...(onOpenFiles ? [{ id: 'files', label: 'Files', description: 'Browse & preview workspace files (PDF, Office, docs, code)', run: onOpenFiles }] : []),
    ...(onOpenChecks ? [{ id: 'checks', label: 'Checks', description: 'Open checks and delivery panel', run: onOpenChecks }] : []),
    ...(onNewThread ? [{ id: 'new', label: 'New thread', description: 'Start a new thread in this project', run: onNewThread }] : []),
    ...(onManageAgents ? [{ id: 'agents', label: 'Agents', description: 'Manage local agents and models', run: onManageAgents }] : []),
    ...(onOpenSettings ? [{ id: 'settings', label: 'Settings', description: 'Open workbench settings', run: onOpenSettings }] : []),
    ...(activeRun && run && allowed('cancel_run')
      ? [{ id: 'stop', label: 'Stop', description: 'Cancel the running turn', run: () => { void submit('cancel_run', () => api.cancelRun(run.run_id)) } }]
      : []),
  ], [onReview, onOpenFiles, onOpenChecks, onNewThread, onManageAgents, onOpenSettings, activeRun, run, online, busy, allowed_actions])

  const hidden = Math.max(0, agents.length - visible)
  return (
    <section aria-label="Conversation" className="execution">
      <Conversation>
        <ConversationContent>
          {hidden > 0 && (
            <Button size="sm" variant="ghost" className="self-center" onClick={() => setVisible(n => n + 4)}>
              Show earlier turns ({hidden})
            </Button>
          )}
          {!run && (
            <div className="manual-start">
              {thread.goal && <UserMessage text={thread.goal}/>}
              <p>Send a message below to start working in this workspace.</p>
              {draftAction(thread.goal ?? '')}
            </div>
          )}
          {agents.slice(-visible).map((turn, index) => {
            const current = turn.run_id === run?.run_id
            const harness = harnesses.find(h => h.id === turn.harness_id)
            const prompt = turn.instruction || (!hidden && index === 0 ? thread.goal : '')
            return (
              <article key={turn.run_id} className="turn" aria-label={'Turn ' + turn.attempt}>
                {prompt && <UserMessage text={prompt}/>}
                <Message from="assistant">
                  <TurnHeader
                    run={turn}
                    name={harness?.display_name || turn.harness_id}
                    waiting={current && !!pending?.length}
                  />
                  <MessageContent>
                    <RunOutput
                      run={turn}
                      online={online}
                      liveDelta={current ? liveDelta : null}
                      previous={!current}
                      onError={onError}
                    />
                    {turn.error_message && (
                      <p role={current ? 'alert' : undefined} className="mt-2 text-sm text-destructive">
                        {turn.error_message}
                      </p>
                    )}
                    {isStoppedTurn(turn) && draftAction(turn.instruction, turn.attempt)}
                  </MessageContent>
                </Message>
              </article>
            )
          })}
          {changes && changes.files > 0 && onReview && (
            <button type="button" className="change-receipt" onClick={onReview}>
              <FileDiff size={15}/>
              <span>{changes.files} {changes.files === 1 ? 'file' : 'files'} changed</span>
              <span className="text-diff-add-text">+{changes.additions}</span>
              <span className="text-diff-del-text">−{changes.deletions}</span>
              <span className="ml-auto text-muted-foreground">View diff</span>
              <ChevronRight size={14}/>
            </button>
          )}
        </ConversationContent>
        <ConversationScrollButton/>
      </Conversation>

      <div className="composer-wrap">
        {pending && pending.length > 0 && (
          <div className="composer-dock">
            {pending.map(item => (
              <ApprovalCard
                key={item.interaction_id}
                item={item}
                boundary={thread.workspace_path}
                disabled={!allowed('decide_interaction')}
                decide={(decision, answer) =>
                  submit('decide_interaction', () => api.decideInteraction(item, decision, answer))
                }
              />
            ))}
          </div>
        )}

        {queue.length > 0 && (
          <div className="queue-stack" aria-label="Queued follow-ups">
            <div className="queue-stack-head">
              <CornerDownRight size={12}/>
              <span>Queued next ({queue.length})</span>
            </div>
            {queue.map(item => (
              <div key={item.queue_id} className="queue-row">
                <span className="queue-row-text" title={item.instruction}>{item.instruction}</span>
                {item.model && (
                  <span className="queue-row-model">{formatModelName(item.model)}</span>
                )}
                <div className="queue-row-actions">
                  {!activeRun && canStart && (
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      aria-label="Send queued message now"
                      title="Send now"
                      disabled={busy}
                      onClick={() => sendQueuedNow(item)}
                    >
                      <Play size={11}/>
                    </Button>
                  )}
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    aria-label="Edit queued message"
                    title={composer.draft.text.trim() ? 'Clear composer to edit' : 'Move to composer to edit'}
                    disabled={busy || !!composer.draft.text.trim()}
                    onClick={() => editQueuedItem(item)}
                  >
                    <PencilLine size={11}/>
                  </Button>
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    aria-label="Remove queued message"
                    title="Remove from queue"
                    disabled={busy}
                    onClick={() => void enqueueAction(() => api.deleteQueuedTurn(thread.thread_id, item.queue_id))}
                  >
                    <Trash2 size={11}/>
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}

        <PromptInput
          prompt={composer}
          inputRef={input}
          run={run}
          history={agents}
          harnesses={harnesses}
          enabledHarnessIds={enabledHarnessIds}
          harnessInstalled={harnessInstalled}
          harnessStatus={harnessStatus}
          probingHarnessId={probingHarnessId}
          favorites={favorites}
          defaultHarnessId={defaultHarnessId}
          defaultModel={thread.model}
          defaultEffort={thread.reasoning_effort}
          runtimeMode={runtimeMode}
          onRuntimeModeChange={handleRuntimeChange}
          onModelChange={next => {
            if (online && (next.model !== (thread.model ?? '') || next.reasoningEffort !== (thread.reasoning_effort ?? ''))) {
              void api.updateThread(thread.thread_id, {
                model: next.model,
                reasoning_effort: next.reasoningEffort,
              }).then(onChanged).catch(onError)
            }
          }}
          onToggleFavorite={onToggleFavorite}
          onProbeHarness={onProbeHarness}
          onManageAgents={onManageAgents}
          searchFiles={online ? searchFiles : undefined}
          onUploadAttachment={online ? uploadAttachment : undefined}
          slashCommands={slashCommands}
          canStart={canStart}
          canCancel={allowed('cancel_run')}
          canQueue={canQueue}
          online={online}
          start={(id, instruction, resume, mode, options) =>
            submit('start_run', () =>
              options?.model || options?.reasoningEffort
                ? api.startRun(thread.thread_id, id, instruction, resume, mode, {
                    model: options.model,
                    reasoning_effort: options.reasoningEffort,
                  })
                : api.startRun(thread.thread_id, id, instruction, resume, mode),
            )
          }
          enqueue={(id, instruction, resume, mode, options) =>
            enqueueAction(() =>
              api.enqueueTurn(thread.thread_id, id, instruction, resume, mode, {
                model: options?.model,
                reasoning_effort: options?.reasoningEffort,
              }),
            )
          }
          cancel={() => {
            if (run) void submit('cancel_run', () => api.cancelRun(run.run_id))
          }}
        />
        <div className="composer-meta">
          <WorkspaceInfo
            thread={thread}
            desktop={desktop}
            onOpenDirectory={onOpenDirectory}
            onOpenTerminal={onOpenTerminal}
          />
          {!online && <Badge variant="warning">Reconnecting</Badge>}
        </div>
      </div>
    </section>
  )
}

function UserMessage({ text }: { text: string }) {
  return (
    <Message from="user">
      <MessageContent className="user-bubble">{text}</MessageContent>
    </Message>
  )
}

function formatElapsed(ms: number): string {
  const sec = Math.max(0, Math.floor(ms / 1000))
  if (sec < 60) return `${sec}s`
  const min = Math.floor(sec / 60)
  const rem = sec % 60
  return `${min}m ${String(rem).padStart(2, '0')}s`
}

function ElapsedTimer({ startedAt, finishedAt, active }: { startedAt?: number; finishedAt?: number; active: boolean }) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!active || !startedAt) return
    setNow(Date.now())
    const id = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [active, startedAt])

  if (!startedAt) return null
  const end = active ? now : finishedAt
  if (!end || end <= startedAt) return null
  return <span className="text-subtle-foreground tabular-nums">· {formatElapsed(end - startedAt)}</span>
}

function TurnHeader({ run, name, waiting }: { run: Run; name: string; waiting: boolean }) {
  const active = run.resource_state === 'active'
  const done = run.state === 'completed' && !active
  const demo = run.harness_id === 'demo'
  const formattedModel = !demo && run.model ? formatModelName(run.model) : ''
  const formattedEffort = !demo && run.reasoning_effort && run.reasoning_effort !== 'default'
    ? formatEffortName(run.reasoning_effort)
    : ''
  return (
    <div className="turn-heading">
      {formattedModel ? (
        <ModelIcon modelId={run.model} modelName={formattedModel} harnessId={run.harness_id} size={18}/>
      ) : (
        <HarnessIcon id={run.harness_id} size={18}/>
      )}
      <strong>{demo ? 'AgentHub' : name.replace(/ \(ACP\)$/, '')}</strong>
      {formattedModel && <span className="text-subtle-foreground">{formattedModel}</span>}
      {formattedEffort && <span className="text-subtle-foreground">· {formattedEffort}</span>}
      {demo && <span className="text-subtle-foreground">Demo</span>}
      {run.resource_state === 'draining' ? (
        <span className="text-muted-foreground">Stopping…</span>
      ) : waiting ? (
        <span className="text-warning">Needs input</span>
      ) : done ? (
        <Check size={14} className="text-success" aria-label="Completed"/>
      ) : (
        <span className="inline-flex items-center gap-1.5">
          {active && <LoaderCircle size={13} className="motion-safe:animate-spin"/>}
          {run.state === 'running' ? 'Working' : run.state.replaceAll('_', ' ')}
        </span>
      )}
      <ElapsedTimer startedAt={run.created_at} finishedAt={run.finished_at} active={active}/>
      {!!run.created_at && (
        <time dateTime={new Date(run.created_at).toISOString()}>
          {new Date(run.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
        </time>
      )}
    </div>
  )
}

function WorkspaceInfo({
  thread,
  desktop,
  onOpenDirectory,
  onOpenTerminal,
}: {
  thread: Thread
  desktop: boolean
  onOpenDirectory?: (path: string) => void
  onOpenTerminal?: (path: string) => void
}) {
  const isWorktree = thread.env_mode === 'worktree'
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="xs" className="min-w-0 max-w-full shrink px-1.5 text-muted-foreground" aria-label="Workspace details">
          {isWorktree ? <GitBranch size={12}/> : <Laptop size={12}/>}
          <span className="truncate">
            {isWorktree ? (thread.target_branch || 'Worktree') : 'Local workspace'}
          </span>
          <ChevronDown size={11}/>
        </Button>
      </PopoverTrigger>
      <PopoverContent side="top" align="start" className="w-[min(24rem,90vw)] p-4">
        <div className="flex items-center justify-between gap-2">
          <strong className="text-sm">{isWorktree ? 'Isolated worktree' : 'Local workspace'}</strong>
          {isWorktree && thread.target_branch && (
            <span className="text-xs text-muted-foreground">Base · {thread.target_branch}</span>
          )}
        </div>
        <div className="mt-2.5 flex items-center gap-2 rounded-lg border bg-surface-dim px-2.5 py-2">
          <code className="flex-1 text-xs break-all">{thread.workspace_path}</code>
          <CopyButton value={thread.workspace_path} label="Copy workspace path"/>
        </div>
        {desktop && (onOpenDirectory || onOpenTerminal) && (
          <div className="mt-3 flex items-center gap-2">
            {onOpenDirectory && (
              <Button size="sm" variant="secondary" onClick={() => onOpenDirectory(thread.workspace_path)}>
                <FolderOpen size={13}/> Open folder
              </Button>
            )}
            {onOpenTerminal && (
              <Button size="sm" variant="secondary" onClick={() => onOpenTerminal(thread.workspace_path)}>
                <Terminal size={13}/> Open terminal
              </Button>
            )}
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}
