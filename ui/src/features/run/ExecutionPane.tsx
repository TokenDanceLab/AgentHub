import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Check, ChevronDown, ChevronRight, ChevronUp, CornerDownRight, FileDiff, FolderOpen, GitBranch, Laptop,
  LoaderCircle, PencilLine, Play, Search, Terminal, Trash2, X,
} from 'lucide-react'
import { HarnessIcon, ModelIcon } from '@/components/HarnessIcon'
import { ApprovalCard } from '@/components/ai-elements/ApprovalCard'
import { Conversation, ConversationContent, ConversationScrollButton } from '@/components/ai-elements/Conversation'
import { CopyButton, Message, MessageContent } from '@/components/ai-elements/Message'
import { usePromptDraft } from '@/components/ai-elements/PromptDrafts'
import { isStoppedTurn, PromptInput } from '@/components/ai-elements/PromptInput'
import { TurnScrubber } from '@/components/ai-elements/TurnScrubber'
import { Button, Popover, PopoverContent, PopoverTrigger } from '@/components/ui'
import { useI18n } from '@/i18n'
import { api, type QueuedTurn, type Run, type RuntimeMode, type Thread } from '@/lib/api'
import { formatEffortName, formatModelName } from '@/lib/modelFormat'
import type { ExecutionPaneProps } from '@/types/workbench'
import { RunOutput } from './RunOutput'
import {
  applyFindHighlights, clampFindIndex, clearFindHighlights, collectThreadFindMatches, MAX_FIND_MATCHES,
  prefersReducedMotion, sameFindMatches, scrollToFindMatch, stepFindIndex, THREAD_FIND_QUERY_LIMIT,
  type ThreadFindMatch,
} from './threadFind'
import './thread.css'

export function ExecutionPane({
  detail,
  harnesses,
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
}: ExecutionPaneProps) {
  const { t } = useI18n()
  const { thread, interactions, allowed_actions } = detail
  const queue = detail.queue ?? []
  const agents = detail.runs?.filter(r => r.kind === 'agent' && (r.thread_id === undefined || r.thread_id === thread.thread_id)) ?? []
  const [visible, setVisible] = useState(4)
  const [activeTurnId, setActiveTurnId] = useState<string | undefined>()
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
  const conversationRef = useRef<HTMLElement>(null)
  const [findMatches, setFindMatches] = useState<ThreadFindMatch[]>([])
  const [findTruncated, setFindTruncated] = useState(false)
  const [findOpen, setFindOpen] = useState(false)
  const [findQuery, setFindQuery] = useState('')
  const [findIndex, setFindIndex] = useState(0)
  const findInputRef = useRef<HTMLInputElement>(null)
  const findReturnFocus = useRef<HTMLElement | null>(null)
  const findRequestRef = useRef(findRequest)

  useEffect(() => {
    const active = document.activeElement
    const idle = !active || active === document.body
    if (idle && !document.querySelector('[role="dialog"]')) {
      input.current?.focus({ preventScroll: true })
    }
  }, [thread.thread_id])

  const openFind = useCallback(() => {
    if (!findOpen) {
      const active = document.activeElement
      findReturnFocus.current = active instanceof HTMLElement && active !== document.body ? active : null
      setFindOpen(true)
      return
    }
    findInputRef.current?.focus()
    findInputRef.current?.select()
  }, [findOpen])

  const closeFind = useCallback(() => {
    setFindOpen(false)
    const target = findReturnFocus.current
    findReturnFocus.current = null
    if (target?.isConnected) target.focus()
    else input.current?.focus()
  }, [])

  useEffect(() => {
    if (!findOpen) return
    findInputRef.current?.focus()
    findInputRef.current?.select()
  }, [findOpen])

  useEffect(() => {
    if (findRequest === undefined || findRequest === findRequestRef.current) return
    findRequestRef.current = findRequest
    openFind()
  }, [findRequest, openFind])

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      const mod = event.ctrlKey || event.metaKey
      if (mod && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'f') {
        if (findShortcutEnabled === false) return
        if (document.querySelector('[role="dialog"]')) return
        event.preventDefault()
        openFind()
        return
      }
      if (event.key === 'Escape' && findOpen && !event.defaultPrevented) {
        const target = event.target as Element | null
        if (target?.closest?.('[role="dialog"], [role="listbox"], [data-radix-popper-content-wrapper]')) return
        closeFind()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [findShortcutEnabled, findOpen, openFind, closeFind])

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
        aria-label={attempt === undefined ? t('thread.editPrompt') : t('thread.reusePromptFromTurn', { attempt })}
        title={occupied ? t('thread.clearComposerFirst') : t('thread.editAndResend')}
        onClick={() => {
          composer.edit({ text })
          input.current?.focus()
        }}
      >
        <PencilLine size={13}/> {t('thread.reusePrompt')}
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
      await api.startRun(thread.thread_id, item.harness_id, item.instruction, item.resume_session, item.runtime_mode, {
        model: item.model || undefined,
        reasoning_effort: item.reasoning_effort || undefined,
      })
      await api.deleteQueuedTurn(thread.thread_id, item.queue_id)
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
    ...(onReview ? [{ id: 'diff', label: t('nav.changes'), description: t('composer.slash.diffDesc'), run: onReview }] : []),
    ...(onOpenFiles ? [{ id: 'files', label: t('nav.files'), description: t('composer.slash.filesDesc'), run: onOpenFiles }] : []),
    ...(onOpenChecks ? [{ id: 'checks', label: t('nav.checks'), description: t('composer.slash.checksDesc'), run: onOpenChecks }] : []),
    ...(onNewThread ? [{ id: 'new', label: t('nav.newThread'), description: t('composer.slash.newDesc'), run: onNewThread }] : []),
    ...(onManageAgents ? [{ id: 'agents', label: t('nav.agents'), description: t('composer.slash.agentsDesc'), run: onManageAgents }] : []),
    ...(onOpenSettings ? [{ id: 'settings', label: t('nav.settings'), description: t('composer.slash.settingsDesc'), run: onOpenSettings }] : []),
    ...(activeRun && run && allowed('cancel_run')
      ? [{ id: 'stop', label: t('composer.stop'), description: t('composer.slash.stopDesc'), run: () => { void submit('cancel_run', () => api.cancelRun(run.run_id)) } }]
      : []),
  ], [onReview, onOpenFiles, onOpenChecks, onNewThread, onManageAgents, onOpenSettings, activeRun, run, online, busy, allowed_actions, t])

  const hidden = Math.max(0, agents.length - visible)
  const visibleTurns = agents.slice(-visible)
  const turns = visibleTurns.map((turn, index) => ({
    turn,
    prompt: turn.instruction || (!hidden && index === 0 ? thread.goal : ''),
  }))
  const findNeedle = findQuery.trim()
  const findTotal = findMatches.length
  const findCurrent = clampFindIndex(findIndex, findTotal)
  const findActiveMatch = findOpen && findTotal > 0 ? findMatches[findCurrent] : undefined
  const findActiveTurnId = findActiveMatch?.turnId
  const findMatchedTurns = new Set(findMatches.map(match => match.turnId))
  const findLabel = t('find.position', {
    current: findTotal ? findCurrent + 1 : 0,
    total: findTruncated ? `${MAX_FIND_MATCHES}+` : findTotal,
  })
  const findNoResults = !!findNeedle && findTotal === 0
  const findAnnouncement = findNeedle ? (findTotal ? findLabel : t('find.noMatches')) : ''
  function stepFind(delta: number) {
    if (!findTotal) return
    setFindIndex(stepFindIndex(findCurrent, findTotal, delta))
  }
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

  useEffect(() => {
    if (!findOpen || !findNeedle) {
      setFindMatches(prev => (prev.length ? [] : prev))
      setFindTruncated(false)
      return
    }
    const section = conversationRef.current
    const root = section?.querySelector<HTMLElement>('.thread-body') ?? section
    if (!root) return
    const collect = () => {
      const { matches: next, truncated } = collectThreadFindMatches(root, findQuery)
      setFindMatches(prev => (sameFindMatches(prev, next) ? prev : next))
      setFindTruncated(prev => (prev === truncated ? prev : truncated))
    }
    collect()
    let timer = 0
    const observer = new MutationObserver(() => {
      window.clearTimeout(timer)
      timer = window.setTimeout(collect, 80)
    })
    observer.observe(root, { childList: true, characterData: true, subtree: true })
    return () => {
      observer.disconnect()
      window.clearTimeout(timer)
    }
  }, [findOpen, findNeedle, findQuery, detail, visible])

  useEffect(() => {
    if (!findOpen || !findTotal) {
      clearFindHighlights()
      return
    }
    applyFindHighlights(findMatches, findCurrent)
  }, [findOpen, findMatches, findCurrent, findTotal])

  useEffect(() => () => clearFindHighlights(), [])

  useEffect(() => {
    if (!findOpen) return
    scrollToFindMatch(findMatches[findCurrent])
  }, [findOpen, findMatches, findCurrent])

  return (
    <section ref={conversationRef} aria-label={t('nav.conversation')} className="execution">
      {findOpen && (
        <div className="thread-find" role="search" aria-label={t('find.label')}>
          <Search size={13} className="thread-find-icon" aria-hidden="true"/>
          <input
            ref={findInputRef}
            type="search"
            className="thread-find-input"
            value={findQuery}
            aria-label={t('find.inputLabel')}
            placeholder={t('find.placeholder')}
            maxLength={THREAD_FIND_QUERY_LIMIT}
            spellCheck={false}
            autoComplete="off"
            onChange={event => {
              setFindQuery(event.target.value)
              setFindIndex(0)
            }}
            onKeyDown={event => {
              if (event.nativeEvent.isComposing || event.keyCode === 229) return
              if (event.key === 'Enter') {
                event.preventDefault()
                event.stopPropagation()
                stepFind(event.shiftKey ? -1 : 1)
              } else if (event.key === 'Escape') {
                event.preventDefault()
                event.stopPropagation()
                closeFind()
              }
            }}
          />
          <span className="sr-only" aria-live="polite">{findAnnouncement}</span>
          <span
            className="thread-find-count"
            aria-hidden="true"
            data-empty={findNoResults ? 'true' : undefined}
          >
            {findLabel}
          </span>
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            disabled={!findTotal}
            aria-label={t('find.previous')}
            title={t('find.previous')}
            onClick={() => stepFind(-1)}
          >
            <ChevronUp size={13}/>
          </Button>
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            disabled={!findTotal}
            aria-label={t('find.next')}
            title={t('find.next')}
            onClick={() => stepFind(1)}
          >
            <ChevronDown size={13}/>
          </Button>
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            aria-label={t('find.close')}
            title={t('find.close')}
            onClick={closeFind}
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
          {hidden > 0 && (
            <Button size="sm" variant="ghost" className="self-center" onClick={() => setVisible(n => n + 4)}>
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
          {turns.map(({ turn, prompt }, index) => {
            const current = turn.run_id === run?.run_id
            const latest = index === visibleTurns.length - 1
            const harness = harnesses.find(h => h.id === turn.harness_id)
            const errorText = turn.error_message ?? ''
            const errorCode = (turn.error_code ?? '').toUpperCase()
            const authLike = !!(errorText && (
              ['AUTH_REQUIRED', 'HARNESS_UNAVAILABLE', 'RATE_LIMITED'].includes(errorCode)
              || /auth|login|sign in|api key|not found|path|unavailable|rate limit/i.test(errorText)
            ))
            const terminalLike = !!errorText && /git|worktree|merge|conflict|command/i.test(errorText)
            const stopped = isStoppedTurn(turn)
            const canRetryPrompt = !!errorText && !stopped && !!turn.instruction?.trim() && canStart && !composer.draft.text
            const showAgents = authLike && !!onManageAgents
            const showTerminal = terminalLike && desktop && !!onOpenTerminal
            const showRecovery = !!errorText && (current || latest) && (showAgents || canRetryPrompt || showTerminal)
            const findState = findOpen && findMatchedTurns.has(turn.run_id)
              ? (turn.run_id === findActiveTurnId ? 'active' : 'match')
              : undefined
            return (
              <article
                key={turn.run_id}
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
                      onPreviewFile={onPreviewFile}
                      onOpenExternal={onOpenExternal}
                    />
                    {turn.error_message && (
                      <p role={current ? 'alert' : undefined} className="mt-2 text-sm text-destructive" data-find-text="">
                        {turn.error_message}
                      </p>
                    )}
                    {showRecovery && (
                      <div className="mt-2 flex flex-wrap items-center gap-2">
                        {showAgents && onManageAgents && (
                          <Button size="xs" variant="secondary" onClick={onManageAgents}>
                            {t('error.openAgents')}
                          </Button>
                        )}
                        {canRetryPrompt && (
                          <Button
                            size="xs"
                            variant="secondary"
                            onClick={() => {
                              composer.edit({ text: turn.instruction })
                              input.current?.focus()
                            }}
                          >
                            {t('error.retryPrompt')}
                          </Button>
                        )}
                        {showTerminal && onOpenTerminal && (
                          <Button size="xs" variant="ghost" onClick={() => onOpenTerminal(thread.workspace_path)}>
                            <Terminal size={12}/> {t('error.openTerminal')}
                          </Button>
                        )}
                      </div>
                    )}
                    {stopped && draftAction(turn.instruction, turn.attempt)}
                  </MessageContent>
                </Message>
              </article>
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
        {pending && pending.length > 0 && (
          <div className="composer-dock">
            {pending.map(item => (
              <ApprovalCard
                key={item.interaction_id}
                item={item}
                boundary={thread.workspace_path}
                disabled={!allowed('decide_interaction')}
                decide={(decision, options) =>
                  submit('decide_interaction', () => api.decideInteraction(item, decision, options))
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
                      aria-label={t('composer.sendQueuedNow')}
                      title={t('composer.sendNow')}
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
                    aria-label={t('composer.editQueued')}
                    title={composer.draft.text.trim() ? t('composer.clearComposerToEdit') : t('composer.moveToComposerToEdit')}
                    disabled={busy || !!composer.draft.text.trim()}
                    onClick={() => editQueuedItem(item)}
                  >
                    <PencilLine size={11}/>
                  </Button>
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    aria-label={t('composer.removeQueued')}
                    title={t('composer.removeFromQueue')}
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
          harnessCommands={harnessCommands}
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
  const { t } = useI18n()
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
      {demo && <span className="text-subtle-foreground">{t('nav.demo')}</span>}
      {run.resource_state === 'draining' ? (
        <span className="text-muted-foreground">{t('thread.stopping')}</span>
      ) : waiting ? (
        <span className="text-warning">{t('status.needs_input')}</span>
      ) : done ? (
        <Check size={14} className="text-success" aria-label={t('thread.completed')}/>
      ) : (
        <span className="inline-flex items-center gap-1.5">
          {active && <LoaderCircle size={13} className="motion-safe:animate-spin"/>}
          {run.state === 'running'
            ? t('worklog.working')
            : run.state === 'queued'
              ? t('status.queued')
              : run.state === 'failed'
                ? t('status.failed')
                : run.state === 'interrupted'
                  ? t('status.interrupted')
                  : run.state === 'cancelled'
                    ? t('status.stopped')
                    : run.state.replaceAll('_', ' ')}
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
