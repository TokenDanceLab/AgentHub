import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ChevronDown, ChevronRight, ChevronUp, CornerDownRight, FileDiff, FolderOpen, Forward, GitBranch, GitFork, Laptop,
  LoaderCircle, Merge, MessageSquare, PencilLine, Play, RotateCcw, Search, ShieldAlert, Terminal, Trash2, TriangleAlert, X,
} from 'lucide-react'
import { HarnessIcon, ModelIcon } from '@/components/HarnessIcon'
import { ApprovalCard } from '@/components/ai-elements/ApprovalCard'
import { filterThreads, type SlashAction } from '@/components/ai-elements/composerTriggers'
import { Conversation, ConversationContent, ConversationScrollButton } from '@/components/ai-elements/Conversation'
import { CopyButton, Message, MessageContent } from '@/components/ai-elements/Message'
import { usePromptDraftHandoff } from '@/components/ai-elements/PromptDrafts'
import { isStoppedTurn, PromptInput } from '@/components/ai-elements/PromptInput'
import { TurnScrubber } from '@/components/ai-elements/TurnScrubber'
import { Button, Popover, PopoverContent, PopoverTrigger } from '@/components/ui'
import { formatRelativeTime } from '@/features/projects/relativeTime'
import { useI18n } from '@/i18n'
import { api, type ContextRef, type Run, type RunOutputPage, type Thread } from '@/lib/api'
import { formatEffortName, formatModelName } from '@/lib/modelFormat'
import { useNow } from '@/lib/useNow'
import type { ExecutionPaneProps } from '@/types/workbench'
import { DelegateDialog } from './DelegateDialog'
import { DelegatedTasksStrip } from './DelegatedTasksStrip'
import { RunOutput } from './RunOutput'
import { classifyRunFailure, displayRunFailure, needsAgentSetup } from './runFailure'
import { prefersReducedMotion, THREAD_FIND_QUERY_LIMIT } from './threadFind'
import { useComposer } from './useComposer'
import { useThreadFind } from './useThreadFind'
import './thread.css'

const INITIAL_VISIBLE_TURNS = 4
const EARLIER_TURN_STEP = 4
const LONG_ERROR_LINES = 6
const LONG_ERROR_CHARS = 600
const isUnfinishedTurn = (turn: Run) => (turn.error_code ?? '').toUpperCase() === 'HARNESS_UNFINISHED_TURN'

function TurnErrorBody({ text, alert, expandLabel, collapseLabel }: {
  text: string
  alert: boolean
  expandLabel: string
  collapseLabel: string
}) {
  const [expanded, setExpanded] = useState(false)
  const long = text.length > LONG_ERROR_CHARS || text.split('\n').length > LONG_ERROR_LINES
  return (
    <div className="turn-error-body">
      <p
        role={alert ? 'alert' : undefined}
        className="turn-error-text"
        data-clamped={long && !expanded ? '' : undefined}
        data-find-text=""
      >
        {text}
      </p>
      {long && (
        <Button
          type="button"
          size="xs"
          variant="ghost"
          className="turn-error-toggle"
          onClick={() => setExpanded(value => !value)}
        >
          {expanded ? collapseLabel : expandLabel}
        </Button>
      )}
    </div>
  )
}

export function ExecutionPane({
  detail,
  project,
  harnesses,
  threads = [],
  onSendToThread,
  onForkTurn,
  onChooseThread,
  enabledHarnessIds,
  harnessInstalled,
  harnessStatus,
  harnessCommands,
  probingHarnessId,
  favorites,
  defaultHarnessId,
  online,
  desktop,
  liveDelta,
  refreshKey,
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
  onPreviewFile,
  onOpenExternal,
  findRequest,
  findShortcutEnabled,
}: ExecutionPaneProps & {
  threads?: Thread[]
  onSendToThread?: (threadId: string) => void
  onForkTurn?: (runId: string) => void
  onChooseThread?: (threadId: string) => void
}) {
  const { t } = useI18n()
  const { thread, interactions } = detail
  const queue = detail.queue ?? []
  const agents = detail.runs?.filter(r => r.kind === 'agent' && (r.thread_id === undefined || r.thread_id === thread.thread_id)) ?? []
  const parentThread = thread.parent_thread_id
    ? threads.find(item => item.thread_id === thread.parent_thread_id)
    : undefined
  const parentTitle = parentThread?.title.trim() || t('thread.parentThread')
  const canMergeBack = !!parentThread && parentThread.state !== 'archived' && agents.some(item => item.state === 'completed')
  const provenanceLabel = thread.origin_kind === 'delegate'
    ? t('thread.delegatedFrom', { title: parentTitle })
    : t('thread.forkedFrom', { title: parentTitle })
  const isGitRepo = project?.vcs.kind === 'git' || thread.env_mode === 'worktree'
  const [revealed, setRevealed] = useState({ threadId: thread.thread_id, count: INITIAL_VISIBLE_TURNS, all: false })
  const reveal = revealed.threadId === thread.thread_id ? revealed : { count: INITIAL_VISIBLE_TURNS, all: false }
  const visible = reveal.all ? agents.length : reveal.count
  const [queueExpanded, setQueueExpanded] = useState(false)
  const [mergingBack, setMergingBack] = useState(false)
  const [delegateOpen, setDelegateOpen] = useState(false)
  const [delegationEpoch, setDelegationEpoch] = useState(0)
  const [activeTurnId, setActiveTurnId] = useState<string | undefined>()
  const run = agents.find(r => r.resource_state !== 'quiescent') ?? agents.at(-1)
  const pending = interactions?.filter(i => i.state === 'pending' && i.run_id === run?.run_id)
  const input = useRef<HTMLTextAreaElement>(null)
  const conversationRef = useRef<HTMLElement>(null)
  const handoff = usePromptDraftHandoff()
  const composer = useComposer({
    detail,
    run,
    harnesses,
    online,
    inputRef: input,
    skillsRefreshKey: refreshKey,
    onChanged,
    onError,
    onReview,
    onOpenFiles,
    onOpenChecks,
    onNewThread,
    onManageAgents,
    onOpenSettings,
  })
  const findResetKey = useMemo(() => ({ detail, visible }), [detail, visible])
  const find = useThreadFind({
    containerRef: conversationRef,
    fallbackFocusRef: input,
    findRequest,
    shortcutEnabled: findShortcutEnabled,
    resetKey: findResetKey,
  })

  useEffect(() => {
    const active = document.activeElement
    const idle = !active || active === document.body
    if (idle && !document.querySelector('[role="dialog"]')) {
      input.current?.focus({ preventScroll: true })
    }
  }, [thread.thread_id])

  function draftAction(text: string, attempt?: number) {
    if (!text?.trim() || !harnesses.length) return null
    const occupied = !!composer.prompt.draft.text
    return (
      <Button
        type="button"
        variant="ghost"
        size="xs"
        className="mt-2"
        disabled={!composer.canStart || occupied || !!composer.prompt.draft.sending}
        aria-label={attempt === undefined ? t('thread.editPrompt') : t('thread.reusePromptFromTurn', { attempt })}
        title={occupied ? t('thread.clearComposerFirst') : t('thread.editAndResend')}
        onClick={() => composer.reusePrompt(text)}
      >
        <PencilLine size={13}/> {t('thread.reusePrompt')}
      </Button>
    )
  }

  function showEarlierTurns() {
    const count = Math.min(visible + EARLIER_TURN_STEP, agents.length)
    const all = count >= agents.length
    setRevealed({ threadId: thread.thread_id, count, all })
    // The reveal button unmounts once every turn is shown; keep the keyboard on the composer.
    if (all) input.current?.focus({ preventScroll: true })
  }

  function retryTurn(turn: Run) {
    const harness = harnesses.find(h => h.id === turn.harness_id)
    const resume = !!harness?.capabilities.session_resume && !!turn.harness_session_ref &&
      (composer.prompt.draft.resume?.get(turn.harness_id) ?? true)
    const discard = isUnfinishedTurn(turn)
    const options = turn.model || turn.reasoning_effort || discard
      ? { model: turn.model || undefined, reasoningEffort: turn.reasoning_effort || undefined, discardUnfinishedTurn: discard || undefined }
      : undefined
    void composer.start(turn.harness_id, turn.instruction, resume, composer.runtimeMode, options)
  }

  const hidden = Math.max(0, agents.length - visible)
  const visibleTurns = agents.slice(-visible)
  const turns = visibleTurns.map((turn, index) => ({
    turn,
    prompt: turn.instruction || (!hidden && index === 0 ? thread.goal : ''),
    previous: agents[agents.length - visibleTurns.length + index - 1],
  }))
  const queueCollapsed = queue.length > 1 && !queueExpanded
  const queueFocus = queue.find(item => item.queue_id === composer.editingQueuedId) ?? queue[0]
  const visibleQueue = queueCollapsed ? (queueFocus ? [queueFocus] : []) : queue
  const slashCommands = useMemo<SlashAction[]>(() => {
    const delegate: SlashAction[] = online
      ? [{
          id: 'delegate',
          label: t('delegate.commandLabel'),
          description: t('composer.slash.delegateDesc'),
          run: () => setDelegateOpen(true),
        }]
      : []
    return [...composer.slashCommands, ...delegate]
  }, [composer.slashCommands, online, t])
  const scrubberItems = useMemo(
    () =>
      visibleTurns.map((turn, idx) => ({
        id: turn.run_id,
        attempt: turn.attempt,
        label: (turn.instruction || (!hidden && idx === 0 ? thread.goal : '') || '').slice(0, 80),
        state: turn.resource_state === 'active' ? 'running' : turn.state,
      })),
    [visibleTurns, hidden, thread.goal],
  )
  const jumpToTurn = useCallback((runId: string) => {
    setActiveTurnId(runId)
    document.getElementById('turn-' + runId)?.scrollIntoView?.({
      behavior: prefersReducedMotion() ? 'auto' : 'smooth',
      block: 'start',
    })
  }, [])

  async function mergeBack() {
    if (!thread.parent_thread_id || mergingBack) return
    setMergingBack(true)
    try {
      const result = await api.mergeBackThread(thread.thread_id)
      handoff(result.target_thread_id, result.context_ref)
      onChooseThread?.(result.target_thread_id)
    } catch (error) {
      onError(error)
    } finally {
      setMergingBack(false)
    }
  }

  return (
    <section ref={conversationRef} aria-label={t('nav.conversation')} className="execution">
      {find.open && (
        <div className="thread-find" role="search" aria-label={t('find.label')}>
          <Search size={13} className="thread-find-icon" aria-hidden="true"/>
          <input
            ref={find.inputRef}
            type="search"
            className="thread-find-input"
            value={find.query}
            aria-label={t('find.inputLabel')}
            placeholder={t('find.placeholder')}
            maxLength={THREAD_FIND_QUERY_LIMIT}
            spellCheck={false}
            autoComplete="off"
            onChange={event => find.setQuery(event.target.value)}
            onKeyDown={find.onInputKeyDown}
          />
          <span className="sr-only" aria-live="polite">{find.announcement}</span>
          <span
            className="thread-find-count"
            aria-hidden="true"
            data-empty={find.noResults ? 'true' : undefined}
          >
            {find.label}
          </span>
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            disabled={!find.total}
            aria-label={t('find.previous')}
            title={t('find.previous')}
            onClick={() => find.step(-1)}
          >
            <ChevronUp size={13}/>
          </Button>
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            disabled={!find.total}
            aria-label={t('find.next')}
            title={t('find.next')}
            onClick={() => find.step(1)}
          >
            <ChevronDown size={13}/>
          </Button>
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            aria-label={t('find.close')}
            title={t('find.close')}
            onClick={find.closeFind}
          >
            <X size={13}/>
          </Button>
        </div>
      )}
      <TurnScrubber
        items={scrubberItems}
        activeId={activeTurnId ?? visibleTurns.at(-1)?.run_id}
        onJump={jumpToTurn}
      />
      <Conversation>
        <ConversationContent>
          {thread.parent_thread_id && (
            <div
              className="fork-provenance"
              data-parent-thread-id={thread.parent_thread_id}
              data-origin-kind={thread.origin_kind ?? 'fork'}
            >
              <button
                type="button"
                className="fork-provenance-link"
                title={provenanceLabel}
                onClick={() => onChooseThread?.(thread.parent_thread_id!)}
              >
                <span className="fork-provenance-arrow" aria-hidden="true">↳</span>
                <span className="truncate">{provenanceLabel}</span>
              </button>
              {canMergeBack && (
                <Button
                  type="button"
                  size="xs"
                  variant="ghost"
                  className="fork-merge-button"
                  disabled={mergingBack}
                  aria-label={t('thread.mergeBack')}
                  title={t('thread.mergeBack')}
                  onClick={() => void mergeBack()}
                >
                  <Merge size={12}/> {t('thread.mergeBack')}
                </Button>
              )}
            </div>
          )}
          {hidden > 0 && (
            <Button type="button" size="sm" variant="ghost" className="self-center" onClick={showEarlierTurns}>
              {t('thread.showEarlierTurns', { count: hidden })}
            </Button>
          )}
          {!run && (
            <div className="manual-start">
              {thread.goal && <UserMessage text={thread.goal} onPreviewFile={onPreviewFile}/>}
              <p>{t('thread.manualStartHint')}</p>
              {draftAction(thread.goal ?? '')}
            </div>
          )}
          {turns.map(({ turn, prompt, previous }, index) => {
            const current = turn.run_id === run?.run_id
            const latest = index === visibleTurns.length - 1
            const harness = harnesses.find(h => h.id === turn.harness_id)
            const rawName = harness?.display_name || turn.harness_id
            const agentName = turn.harness_id === 'demo' ? 'AgentHub' : rawName.replace(/ \(ACP\)$/, '')
            const handoffLabel = t('thread.handoffDivider', { agent: agentName })
            const harnessChanged = !!previous && previous.harness_id !== turn.harness_id
            const errorText = turn.error_message ?? ''
            const errorCode = (turn.error_code ?? '').toUpperCase()
            const failureKind = classifyRunFailure(errorText)
            const authLike = !!(errorText && (
              ['AUTH_REQUIRED', 'HARNESS_UNAVAILABLE'].includes(errorCode)
              || /auth|login|sign in|api key|not found|path|unavailable/i.test(errorText)
            ))
            const terminalLike = !!errorText && /git|worktree|merge|conflict|command/i.test(errorText)
            const stopped = isStoppedTurn(turn)
            const canRetry = !!errorText && ['failed', 'interrupted'].includes(turn.state) && !!turn.instruction?.trim() &&
              !!harness && composer.canStart && composer.editingQueuedId === null
            const showAgents = (authLike || needsAgentSetup(failureKind)) && !!onManageAgents
            const showTerminal = terminalLike && desktop && !!onOpenTerminal
            const showRecovery = !!errorText && (current || latest) && (showAgents || canRetry || showTerminal)
            const displayError = displayRunFailure(errorText)
            const findState = find.stateForTurn(turn.run_id)
            return (
              <Fragment key={turn.run_id}>
                {harnessChanged && (
                  <div className="turn-handoff" role="separator" aria-label={handoffLabel}>
                    <span className="turn-handoff-label">
                      <HarnessIcon id={turn.harness_id} size={12}/>
                      <span>{handoffLabel}</span>
                    </span>
                  </div>
                )}
                <article
                  id={'turn-' + turn.run_id}
                  className="turn"
                  data-turn-id={turn.run_id}
                  data-find-match={findState}
                  aria-label={t('thread.turnLabel', { attempt: turn.attempt })}
                >
                {prompt && <UserMessage text={prompt} onPreviewFile={onPreviewFile}/>}
                <Message from="assistant">
                  <TurnHeader
                    run={turn}
                    name={rawName}
                    waiting={current && !!pending?.length}
                    showModel={!!previous && (previous.model ?? '') !== (turn.model ?? '')}
                  />
                  <MessageContent>
                    <RunOutput
                      run={turn}
                      online={online}
                      liveDelta={current ? liveDelta : null}
                      previous={!current}
                      onError={onError}
                      onPreviewFile={onPreviewFile}
                      onOpenExternal={onOpenExternal}
                    />
                    {turn.error_message && (
                      <div className="turn-error">
                        <TriangleAlert size={13} className="turn-error-icon" aria-hidden="true"/>
                        <TurnErrorBody
                          text={displayError}
                          alert={current}
                          expandLabel={t('error.showFull')}
                          collapseLabel={t('error.showLess')}
                        />
                        {showRecovery && (
                          <div className="turn-error-actions">
                            {canRetry && (
                              <Button type="button" size="xs" variant="secondary" onClick={() => retryTurn(turn)}>
                                <RotateCcw size={12}/> {t(isUnfinishedTurn(turn) ? 'error.discardAndRetry' : 'error.retry')}
                              </Button>
                            )}
                            {showAgents && onManageAgents && (
                              <Button type="button" size="xs" variant="secondary" onClick={() => onManageAgents()}>
                                {t('error.openAgents')}
                              </Button>
                            )}
                            {showTerminal && onOpenTerminal && (
                              <Button type="button" size="xs" variant="ghost" onClick={() => onOpenTerminal(thread.workspace_path)}>
                                <Terminal size={12}/> {t('error.openTerminal')}
                              </Button>
                            )}
                          </div>
                        )}
                      </div>
                    )}
                    {stopped && draftAction(turn.instruction, turn.attempt)}
                    {turn.resource_state === 'quiescent' && (onSendToThread || (onForkTurn && turn.state === 'completed')) && (
                      <TurnActions
                        thread={thread}
                        run={turn}
                        threads={threads}
                        onSendToThread={onSendToThread}
                        onFork={turn.state === 'completed' && onForkTurn ? () => onForkTurn(turn.run_id) : undefined}
                        handoff={handoff}
                      />
                    )}
                  </MessageContent>
                </Message>
                </article>
              </Fragment>
            )
          })}
          {changes && changes.files > 0 && onReview && (
            <button type="button" className="change-receipt" onClick={onReview}>
              <FileDiff size={15}/>
              <span>{changes.files === 1 ? t('thread.fileChangedOne') : t('thread.fileChangedMany', { count: changes.files })}</span>
              <span className="text-diff-add-text">+{changes.additions}</span>
              <span className="text-diff-del-text">−{changes.deletions}</span>
              <span className="ml-auto text-muted-foreground">{t('thread.viewDiff')}</span>
              <ChevronRight size={14}/>
            </button>
          )}
        </ConversationContent>
        <ConversationScrollButton/>
      </Conversation>

      <div className="composer-wrap">
        <DelegatedTasksStrip
          threadId={thread.thread_id}
          online={online}
          refreshKey={refreshKey}
          refreshToken={delegationEpoch}
          detail={detail}
          fallbackHarnessId={run?.harness_id ?? defaultHarnessId}
          onOpenChild={threadId => onChooseThread?.(threadId)}
          onBringBack={(targetThreadId, ref) => handoff(targetThreadId, ref)}
          onBringAllBack={(targetThreadId, refs) => handoff(targetThreadId, refs)}
          onChanged={onChanged}
          onError={onError}
        />
        {pending && pending.length > 0 && (
          <div className="composer-dock">
            {pending.map(item => (
              <ApprovalCard
                key={item.interaction_id}
                item={item}
                boundary={thread.workspace_path}
                disabled={!composer.allowed('decide_interaction')}
                decide={(decision, options) =>
                  composer.submit('decide_interaction', () => api.decideInteraction(item, decision, options))
                }
              />
            ))}
          </div>
        )}

        {queue.length > 0 && (
          <div className="queue-stack" aria-label={t('composer.queuedFollowUps')}>
            <div className="queue-stack-head">
              <CornerDownRight size={12}/>
              <span>{t('composer.queuedNext', { count: queue.length })}</span>
              {queue.length > 1 && (
                <button
                  type="button"
                  className="queue-toggle"
                  aria-expanded={queueExpanded}
                  aria-controls="queued-follow-ups"
                  title={queueExpanded ? t('composer.collapseQueue') : t('composer.expandQueue')}
                  onClick={() => setQueueExpanded(open => !open)}
                >
                  {queueExpanded ? t('composer.collapseQueue') : t('composer.queueMore', { count: queue.length - 1 })}
                  <ChevronDown size={12} className="queue-toggle-chevron" data-open={queueExpanded}/>
                </button>
              )}
            </div>
            <div id="queued-follow-ups" className="queue-list">
              {visibleQueue.map(item => (
                <div key={item.queue_id} className="queue-row">
                  <span className="queue-row-text" title={item.instruction}>{item.instruction}</span>
                  {composer.editingQueuedId === item.queue_id && (
                    <span className="queue-row-model">{t('composer.editingQueued')}</span>
                  )}
                  {item.model && (
                    <span className="queue-row-model">{formatModelName(item.model)}</span>
                  )}
                  <div className="queue-row-actions">
                    {!composer.activeRun && composer.canStart && (
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        aria-label={t('composer.sendQueuedNow')}
                        title={t('composer.sendNow')}
                        disabled={composer.busy}
                        onClick={() => composer.sendQueuedNow(item)}
                      >
                        <Play size={11}/>
                      </Button>
                    )}
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      aria-label={t('composer.editQueued')}
                      title={composer.prompt.draft.text.trim() ? t('composer.clearComposerToEdit') : t('composer.moveToComposerToEdit')}
                      disabled={composer.busy || !!composer.prompt.draft.text.trim()}
                      onClick={() => composer.editQueuedItem(item)}
                    >
                      <PencilLine size={11}/>
                    </Button>
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      aria-label={t('composer.removeQueued')}
                      title={t('composer.removeFromQueue')}
                      disabled={composer.busy}
                      onClick={() => composer.removeQueuedItem(item)}
                    >
                      <Trash2 size={11}/>
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}

        <PromptInput
          prompt={composer.prompt}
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
          runtimeMode={composer.runtimeMode}
          onRuntimeModeChange={composer.changeRuntimeMode}
          onModelChange={composer.changeModel}
          onToggleFavorite={onToggleFavorite}
          onProbeHarness={onProbeHarness}
          onManageAgents={onManageAgents}
          searchFiles={online ? composer.searchFiles : undefined}
          onUploadAttachment={online ? composer.uploadAttachment : undefined}
          slashCommands={slashCommands}
          onOpenDelegate={() => setDelegateOpen(true)}
          skills={composer.skills}
          threads={threads}
          currentThreadId={thread.thread_id}
          harnessCommands={harnessCommands}
          canStart={composer.canStart}
          canCancel={composer.allowed('cancel_run')}
          canQueue={composer.canQueue}
          online={online}
          start={composer.start}
          enqueue={composer.enqueue}
          cancel={composer.cancel}
          extraTools={
            <WorkspaceInfo
              thread={thread}
              desktop={desktop}
              onOpenDirectory={onOpenDirectory}
              onOpenTerminal={onOpenTerminal}
            />
          }
        />
        {!online && <span className="sr-only">{t('nav.offline')}</span>}
      </div>

      <DelegateDialog
        open={delegateOpen}
        onOpenChange={setDelegateOpen}
        parentThreadId={thread.thread_id}
        harnesses={harnesses}
        enabledHarnessIds={enabledHarnessIds}
        harnessInstalled={harnessInstalled}
        initialHarnessId={composer.prompt.draft.selection || run?.harness_id || defaultHarnessId}
        isGitRepo={isGitRepo}
        onDelegated={() => {
          setDelegateOpen(false)
          setDelegationEpoch(n => n + 1)
          onChanged()
        }}
        onError={onError}
      />
    </section>
  )
}

const USER_FILE_MENTION = /(^|\s)@([A-Za-z0-9._-]+(?:[\\/][A-Za-z0-9._-]+)*\.[A-Za-z0-9_-]+)/g

type UserMessagePart = { kind: 'text'; value: string } | { kind: 'mention'; path: string }

function splitUserMessage(text: string): UserMessagePart[] | null {
  const parts: UserMessagePart[] = []
  let last = 0
  let matched = false
  USER_FILE_MENTION.lastIndex = 0
  let match: RegExpExecArray | null
  while ((match = USER_FILE_MENTION.exec(text)) !== null) {
    matched = true
    const start = match.index
    parts.push({ kind: 'text', value: text.slice(last, start + match[1].length) })
    parts.push({ kind: 'mention', path: match[2] })
    last = start + match[0].length
  }
  if (!matched) return null
  if (last < text.length) parts.push({ kind: 'text', value: text.slice(last) })
  return parts
}

function UserMessage({ text, onPreviewFile }: { text: string; onPreviewFile?: (path: string) => void }) {
  const { t } = useI18n()
  const parts = useMemo(() => (onPreviewFile ? splitUserMessage(text) : null), [text, onPreviewFile])
  return (
    <Message from="user">
      <div className="user-message-row">
        <CopyButton
          value={text}
          label={t('thread.copyResponse')}
          size="icon-xs"
          className="user-copy"
        />
        <MessageContent className="user-bubble" data-find-text="">
          {parts
            ? parts.map((part, index) =>
                part.kind === 'mention' ? (
                  <button
                    key={index}
                    type="button"
                    className="user-file-pill"
                    title={t('thread.previewFileTooltip', { path: part.path })}
                    onClick={() => onPreviewFile?.(part.path)}
                  >@{part.path}</button>
                ) : (
                  <span key={index}>{part.value}</span>
                ),
              )
            : text}
        </MessageContent>
      </div>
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

function turnDuration(run: Run): string {
  if (!run.created_at || !run.finished_at || run.finished_at <= run.created_at) return ''
  return formatElapsed(run.finished_at - run.created_at)
}

function TurnStatus({ run, active, waiting }: { run: Run; active: boolean; waiting: boolean }) {
  const { t } = useI18n()
  if (run.resource_state === 'draining') {
    return <span className="turn-status text-muted-foreground">{t('thread.stopping')}</span>
  }
  if (waiting) {
    return (
      <span className="turn-status text-warning">
        <ShieldAlert size={12}/> {t('status.needs_input')}
      </span>
    )
  }
  if (run.state === 'failed') {
    return (
      <span className="turn-status text-destructive">
        <TriangleAlert size={12}/> {t('status.failed')}
      </span>
    )
  }
  if (run.state === 'interrupted') {
    return (
      <span className="turn-status text-warning">
        <TriangleAlert size={12}/> {t('status.interrupted')}
      </span>
    )
  }
  if (run.state === 'cancelled') {
    return <span className="turn-status text-muted-foreground">{t('status.stopped')}</span>
  }
  if (run.state === 'queued') {
    return <span className="turn-status text-muted-foreground">{t('status.queued')}</span>
  }
  if (active || run.state === 'running') {
    return (
      <span className="turn-status turn-status-live">
        {active && <LoaderCircle size={13} className="motion-safe:animate-spin"/>}
        {run.state === 'running' ? t('worklog.working') : run.state.replaceAll('_', ' ')}
      </span>
    )
  }
  return null
}

function TurnHeader({ run, name, waiting, showModel }: { run: Run; name: string; waiting: boolean; showModel: boolean }) {
  const active = run.resource_state === 'active'
  const demo = run.harness_id === 'demo'
  const formattedModel = !demo && run.model ? formatModelName(run.model) : ''
  const formattedEffort = !demo && run.reasoning_effort && run.reasoning_effort !== 'default'
    ? formatEffortName(run.reasoning_effort)
    : ''
  const details = [formattedModel, formattedEffort, turnDuration(run)].filter(Boolean).join(' · ')
  return (
    <div className="turn-heading" title={details || undefined}>
      <HarnessIcon id={run.harness_id} size={16}/>
      <strong>{demo ? 'AgentHub' : name.replace(/ \(ACP\)$/, '')}</strong>
      {showModel && formattedModel && (
        <span className="turn-model-chip">
          <ModelIcon modelId={run.model} modelName={formattedModel} harnessId={run.harness_id} size={13}/>
          <span>{formattedModel}</span>
        </span>
      )}
      <TurnStatus run={run} active={active} waiting={waiting}/>
      {!!run.created_at && (
        <time dateTime={new Date(run.created_at).toISOString()}>
          {new Date(run.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
        </time>
      )}
    </div>
  )
}

const EXCERPT_LIMIT = 600

export function excerptFromRunOutput(page: RunOutputPage): string {
  const messages = (page.items ?? [])
    .filter(item => item.kind === 'message' && item.text?.trim())
    .map(item => item.text!.trim())
  if (messages.length) return messages.join('\n\n')
  return (page.content ?? '')
    .split(/\r?\n/)
    .filter(line => !/^\s*\[(?:thinking|reasoning|tool_call|tool_result)\]/.test(line))
    .join('\n')
    .trim()
}

export function boundExcerpt(text: string, limit = EXCERPT_LIMIT): string {
  const clean = text.replace(/\r\n/g, '\n').trim()
  if (clean.length <= limit) return clean
  return `${clean.slice(0, limit).trimEnd()}…`
}

function selectionInside(elementId: string): string {
  const selection = window.getSelection()
  if (!selection || selection.isCollapsed || selection.rangeCount === 0) return ''
  const text = selection.toString().trim()
  if (!text) return ''
  const root = document.getElementById(elementId)
  if (!root) return ''
  const anchor = selection.anchorNode
  const focus = selection.focusNode
  if ((anchor && root.contains(anchor)) || (focus && root.contains(focus))) return text
  return ''
}

function TurnActions({
  thread,
  run,
  threads,
  onSendToThread,
  onFork,
  handoff,
}: {
  thread: Thread
  run: Run
  threads: Thread[]
  onSendToThread?: (threadId: string) => void
  onFork?: () => void
  handoff: (threadId: string, ref: ContextRef | ContextRef[]) => void
}) {
  const { t } = useI18n()
  const now = useNow()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const [sending, setSending] = useState(false)
  const selectionRef = useRef('')
  const available = useMemo(() => filterThreads(threads, '', thread.thread_id), [threads, thread.thread_id])
  const matched = useMemo(
    () => filterThreads(threads, query, thread.thread_id).slice(0, 20),
    [threads, query, thread.thread_id],
  )

  useEffect(() => {
    setActive(0)
  }, [query, open])

  async function sendTo(target: Thread) {
    if (sending || !onSendToThread) return
    setSending(true)
    try {
      let excerpt = selectionRef.current
      if (!excerpt) {
        try {
          excerpt = excerptFromRunOutput(await api.output(run.run_id))
        } catch {
          excerpt = ''
        }
      }
      const bounded = boundExcerpt(excerpt)
      handoff(target.thread_id, {
        kind: 'turn',
        thread_id: thread.thread_id,
        run_id: run.run_id,
        title: thread.title,
        ...(bounded ? { excerpt: bounded } : {}),
      })
      setOpen(false)
      setQuery('')
      selectionRef.current = ''
      onSendToThread(target.thread_id)
    } finally {
      setSending(false)
    }
  }

  const step = (delta: number) => {
    const count = Math.max(1, matched.length)
    setActive(index => (index + delta + count) % count)
  }

  return (
    <div className="turn-actions">
      {onFork && (
        <Button
          type="button"
          size="icon-xs"
          variant="ghost"
          className="turn-action-button"
          aria-label={t('thread.forkFromHere')}
          title={t('thread.forkFromHere')}
          onClick={onFork}
        >
          <GitFork size={13}/>
        </Button>
      )}
      {onSendToThread && (
      <Popover
        open={open}
        onOpenChange={next => {
          setOpen(next)
          if (!next) {
            setQuery('')
            selectionRef.current = ''
          }
        }}
      >
        <PopoverTrigger asChild>
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            className="turn-action-button"
            aria-label={t('thread.sendToThread')}
            title={t('thread.sendToThread')}
            onMouseDown={() => {
              selectionRef.current = selectionInside('turn-' + run.run_id)
            }}
          >
            <Forward size={13}/>
          </Button>
        </PopoverTrigger>
        <PopoverContent side="bottom" align="start" className="send-thread-popover">
          <div className="send-thread-search">
            <Search size={13} className="shrink-0 text-subtle-foreground"/>
            <input
              autoFocus
              value={query}
              placeholder={t('thread.sendToThreadSearch')}
              aria-label={t('thread.sendToThreadSearch')}
              onChange={event => setQuery(event.target.value)}
              onKeyDown={event => {
                if (event.key === 'ArrowDown') {
                  event.preventDefault()
                  step(1)
                } else if (event.key === 'ArrowUp') {
                  event.preventDefault()
                  step(-1)
                } else if (event.key === 'Enter') {
                  event.preventDefault()
                  const target = matched[active]
                  if (target) void sendTo(target)
                }
              }}
            />
          </div>
          <div role="listbox" aria-label={t('thread.sendToThread')} className="send-thread-list">
            {matched.length ? (
              matched.map((target, idx) => {
                const title = target.title.trim() || t('thread.untitled')
                const time = formatRelativeTime(target.updated_at, t, now)
                return (
                  <button
                    key={target.thread_id}
                    type="button"
                    role="option"
                    aria-selected={idx === active}
                    className="send-thread-item"
                    data-active={idx === active}
                    disabled={sending}
                    onMouseEnter={() => setActive(idx)}
                    onClick={() => void sendTo(target)}
                  >
                    <MessageSquare size={13} className="shrink-0 text-subtle-foreground"/>
                    <span className="send-thread-title">{title}</span>
                    {time && <span className="send-thread-time">{time}</span>}
                  </button>
                )
              })
            ) : (
              <div className="send-thread-empty">
                {available.length ? t('thread.sendToThreadNoMatch') : t('thread.sendToThreadEmpty')}
              </div>
            )}
          </div>
        </PopoverContent>
      </Popover>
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
  const { t } = useI18n()
  const isWorktree = thread.env_mode === 'worktree'
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="xs" className="min-w-0 max-w-full shrink px-1.5 text-muted-foreground" aria-label={t('thread.workspaceDetails')}>
          {isWorktree ? <GitBranch size={12}/> : <Laptop size={12}/>}
          <span className="truncate">
            {isWorktree ? (thread.target_branch || t('draft.worktree')) : t('thread.localWorkspace')}
          </span>
          <ChevronDown size={11}/>
        </Button>
      </PopoverTrigger>
      <PopoverContent side="top" align="start" className="w-[min(24rem,90vw)] p-4">
        <div className="flex items-center justify-between gap-2">
          <strong className="text-sm">{isWorktree ? t('thread.isolatedWorktree') : t('thread.localWorkspace')}</strong>
          {isWorktree && thread.target_branch && (
            <span className="text-xs text-muted-foreground">{t('thread.baseBranch', { branch: thread.target_branch })}</span>
          )}
        </div>
        <div className="mt-2.5 flex items-center gap-2 rounded-lg border bg-surface-dim px-2.5 py-2">
          <code className="flex-1 text-xs break-all">{thread.workspace_path}</code>
          <CopyButton value={thread.workspace_path} label={t('thread.copyWorkspacePath')}/>
        </div>
        {desktop && (onOpenDirectory || onOpenTerminal) && (
          <div className="mt-3 flex items-center gap-2">
            {onOpenDirectory && (
              <Button size="sm" variant="secondary" onClick={() => onOpenDirectory(thread.workspace_path)}>
                <FolderOpen size={13}/> {t('nav.openFolder')}
              </Button>
            )}
            {onOpenTerminal && (
              <Button size="sm" variant="secondary" onClick={() => onOpenTerminal(thread.workspace_path)}>
                <Terminal size={13}/> {t('nav.openTerminal')}
              </Button>
            )}
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}
