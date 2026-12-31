// Adapted from Vercel AI Elements prompt-input. Local changes and Apache-2.0 terms in LICENSE.
import { useEffect, useId, type ComponentProps, type HTMLAttributes, type ReactNode, type Ref } from 'react'
import { ArrowUp, CornerDownRight, RotateCcw, Shield, Square } from 'lucide-react'
import { ModelPicker, type FavoriteModel } from '@/components/ai-elements/ModelPicker'
import { Button, Textarea, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { cn } from '@/lib/utils'
import type { Harness, HarnessProbeResult, Run, RuntimeMode } from '@/lib/api'
import type { usePromptDraft } from './PromptDrafts'

export type PromptInputToolsProps = HTMLAttributes<HTMLDivElement>

export const PromptInputTools = ({
  className,
  ...props
}: PromptInputToolsProps) => (
  <div
    className={cn('flex min-w-0 items-center gap-1', className)}
    {...props}
  />
)

export type PromptInputSelectTriggerProps = ComponentProps<typeof SelectTrigger>

export const PromptInputSelectTrigger = ({
  className,
  ...props
}: PromptInputSelectTriggerProps) => (
  <SelectTrigger
    className={cn(
      'border-none bg-transparent font-medium text-muted-foreground shadow-none transition-colors',
      'hover:bg-surface-hover hover:text-foreground aria-expanded:bg-surface-hover aria-expanded:text-foreground',
      className,
    )}
    {...props}
  />
)

const runtimeLabels: Record<RuntimeMode, string> = {
  supervised: 'Supervised',
  auto_edit: 'Auto-edit',
  full_access: 'Full access',
}

type Props = {
  prompt: ReturnType<typeof usePromptDraft>
  inputRef: Ref<HTMLTextAreaElement>
  harnesses: Harness[]
  enabledHarnessIds?: string[]
  harnessInstalled?: Record<string, boolean>
  harnessStatus?: Record<string, HarnessProbeResult>
  probingHarnessId?: string
  favorites?: FavoriteModel[]
  defaultHarnessId: string
  defaultModel?: string
  defaultEffort?: string
  runtimeMode: RuntimeMode
  onRuntimeModeChange?: (mode: RuntimeMode) => void
  onModelChange?: (next: { harnessId: string; model: string; reasoningEffort: string }) => void
  onToggleFavorite?: (harnessId: string, modelId: string, label?: string) => void
  onProbeHarness?: (harnessId: string) => void
  onManageAgents?: () => void
  run?: Run
  history: Run[]
  canStart: boolean
  canCancel: boolean
  canQueue?: boolean
  online?: boolean
  placeholder?: string
  extraTools?: ReactNode
  start: (
    harness: string,
    instruction: string,
    resume: boolean,
    runtimeMode: RuntimeMode,
    options?: { model?: string; reasoningEffort?: string },
  ) => Promise<boolean>
  enqueue?: (
    harness: string,
    instruction: string,
    resume: boolean,
    runtimeMode: RuntimeMode,
    options?: { model?: string; reasoningEffort?: string },
  ) => Promise<boolean>
  cancel: () => void
}

export function isStoppedTurn(run: Run) {
  return run.resource_state === 'quiescent' && ['failed', 'cancelled', 'interrupted'].includes(run.state)
}

export function PromptInput({
  prompt,
  inputRef,
  harnesses,
  enabledHarnessIds,
  harnessInstalled,
  harnessStatus,
  probingHarnessId,
  favorites = [],
  defaultHarnessId,
  defaultModel = '',
  defaultEffort = '',
  runtimeMode,
  onRuntimeModeChange,
  onModelChange,
  onToggleFavorite,
  onProbeHarness,
  onManageAgents,
  run,
  history,
  canStart,
  canCancel,
  canQueue = false,
  online = true,
  placeholder,
  extraTools,
  start,
  enqueue,
  cancel,
}: Props) {
  const { draft, edit, send } = prompt
  const hintId = useId()
  const harness = [draft.selection, run?.harness_id, defaultHarnessId]
    .map(id => harnesses.find(h => h.id === id))
    .find(Boolean) ?? harnesses[0]
  const selectedModel = draft.model ?? run?.model ?? defaultModel
  const selectedEffort = draft.reasoningEffort ?? run?.reasoning_effort ?? defaultEffort
  const active = run && run.resource_state !== 'quiescent'
  const previous = harness && history.findLast(r => r.harness_id === harness.id)
  const resumable = !!harness?.capabilities.session_resume && !!previous?.harness_session_ref
  const resume = resumable && (draft.resume?.get(harness.id) ?? true)

  let hint = ''
  if (previous && canStart) {
    if (!resume) hint = 'Next message starts a fresh session.'
    else if (isStoppedTurn(previous)) hint = 'Resume session to continue where it stopped, or uncheck to start fresh.'
  }

  const readyToStart = canStart && !!harness && !draft.sending && !!draft.text.trim()
  const readyToQueue = !!(active && canQueue && enqueue && harness && !draft.sending && draft.text.trim())
  const canEditText = online && !!harnesses.length && (canStart || (active && canQueue))
  const ready = readyToStart || readyToQueue

  useEffect(() => {
    if ((!canStart && !canQueue) || !favorites.length) return
    function onKeyDown(e: KeyboardEvent) {
      if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return
      const digit = Number(e.key)
      if (!Number.isInteger(digit) || digit < 1 || digit > 9) return
      const fav = favorites[digit - 1]
      if (!fav || !harnesses.some(h => h.id === fav.harnessId)) return
      e.preventDefault()
      const probe = harnessStatus?.[fav.harnessId]
      const nextEffort = fav.harnessId === harness?.id ? selectedEffort : (probe?.current_thought_level ?? '')
      edit({ selection: fav.harnessId, model: fav.modelId, reasoningEffort: nextEffort })
      onModelChange?.({ harnessId: fav.harnessId, model: fav.modelId, reasoningEffort: nextEffort })
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [canStart, canQueue, favorites, harnesses, harnessStatus, harness?.id, selectedEffort, edit, onModelChange])

  return (
    <form
      className="composer"
      onSubmit={async event => {
        event.preventDefault()
        if (!harness || !draft.text.trim() || draft.sending) return
        const text = draft.text.trim()
        const opts = {
          model: selectedModel || undefined,
          reasoningEffort: selectedEffort || undefined,
        }
        if (readyToStart) {
          await send(harness.id, () => start(harness.id, text, resume, runtimeMode, opts))
        } else if (readyToQueue && enqueue) {
          await send(harness.id, () => enqueue(harness.id, text, resume, runtimeMode, opts))
        }
      }}
    >
      <Textarea
        ref={inputRef}
        aria-label="Message"
        aria-describedby={hint ? hintId : undefined}
        rows={2}
        placeholder={
          placeholder ??
          (active
            ? canQueue
              ? 'Type a follow-up to queue while the agent works…'
              : 'Agent is working…'
            : !harness
              ? 'No agent configured'
              : run
                ? 'Ask for a follow-up or describe the next step…'
                : 'Describe what to build, fix, or explore…')
        }
        value={draft.text}
        disabled={!canEditText}
        onChange={event => edit({ text: event.target.value })}
        onKeyDown={event => {
          if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing || event.keyCode === 229) return
          event.preventDefault()
          if (!event.repeat && ready) event.currentTarget.form?.requestSubmit()
        }}
      />
      {hint && <p id={hintId} role="status" className="mt-1 px-1.5 text-xs text-muted-foreground">{hint}</p>}
      <div className="composer-footer">
        <PromptInputTools className="flex-1 flex-wrap gap-1.5">
          <ModelPicker
            harnesses={harnesses}
            enabledHarnessIds={enabledHarnessIds}
            harnessInstalled={harnessInstalled}
            harnessStatus={harnessStatus}
            probingHarnessId={probingHarnessId}
            selectedHarnessId={harness?.id ?? ''}
            selectedModel={selectedModel}
            selectedEffort={selectedEffort}
            favorites={favorites}
            disabled={!canEditText || !harnesses.length}
            onSelect={next => {
              edit({
                selection: next.harnessId,
                model: next.model,
                reasoningEffort: next.reasoningEffort,
              })
              onModelChange?.(next)
            }}
            onToggleFavorite={(hId, mId, label) => onToggleFavorite?.(hId, mId, label)}
            onProbeHarness={onProbeHarness}
            onManageAgents={onManageAgents}
          />

          {extraTools}

          {onRuntimeModeChange && (
            <Select
              disabled={!canEditText}
              value={runtimeMode}
              onValueChange={value => onRuntimeModeChange(value as RuntimeMode)}
            >
              <PromptInputSelectTrigger aria-label="Autonomy" className="gap-1.5 px-2 text-xs" size="sm">
                <Shield size={13} className="shrink-0 text-subtle-foreground"/>
                <SelectValue>{runtimeLabels[runtimeMode]}</SelectValue>
              </PromptInputSelectTrigger>
              <SelectContent side="top">
                <SelectItem value="supervised">Supervised · ask before writes</SelectItem>
                <SelectItem value="auto_edit">Auto-edit · ask on high risk</SelectItem>
                <SelectItem value="full_access">Full access · autonomous</SelectItem>
              </SelectContent>
            </Select>
          )}

          {resumable && !active && (
            <button
              type="button"
              role="switch"
              aria-checked={resume}
              aria-describedby={hint ? hintId : undefined}
              disabled={!canStart}
              title={resume ? 'Continuing previous agent session (click to start fresh)' : 'Starting fresh session (click to resume)'}
              className="resume-pill"
              onClick={() => edit({ resume: new Map(draft.resume).set(harness.id, !resume) })}
            >
              <RotateCcw size={12}/>
              <span>{resume ? 'Resume' : 'Fresh'}</span>
            </button>
          )}
        </PromptInputTools>

        {active ? (
          <div className="flex items-center gap-1.5">
            {readyToQueue && (
              <Button
                type="submit"
                size="sm"
                variant="secondary"
                className="queue-submit-button"
                aria-label="Queue follow-up"
                title="Queue for next turn (Enter)"
              >
                <CornerDownRight size={12}/> Queue
              </Button>
            )}
            <Button variant="secondary" className="stop-button" size="sm" disabled={!canCancel} onClick={cancel}>
              <Square size={10} fill="currentColor"/> Stop
            </Button>
          </div>
        ) : (
          <Button
            type="submit"
            size="icon"
            className="send-button"
            disabled={!readyToStart}
            aria-label={run ? 'Send message' : 'Start thread'}
            title="Send (Enter)"
          >
            <ArrowUp size={17} strokeWidth={2.3}/>
          </Button>
        )}
      </div>
    </form>
  )
}
