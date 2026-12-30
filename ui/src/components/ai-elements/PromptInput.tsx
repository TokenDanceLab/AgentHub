// Adapted from Vercel AI Elements prompt-input. Local changes and Apache-2.0 terms in LICENSE.
import { useId, type ComponentProps, type HTMLAttributes, type Ref } from 'react'
import { ArrowUp, Camera, Square } from 'lucide-react'
import { HarnessLabel } from '@/components/HarnessIcon'
import { Button, Textarea, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { cn } from '@/lib/utils'
import type { Harness, Run } from '@/lib/api'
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

export type PromptInputSelectTriggerProps = ComponentProps<
  typeof SelectTrigger
>

export const PromptInputSelectTrigger = ({
  className,
  ...props
}: PromptInputSelectTriggerProps) => (
  <SelectTrigger
    className={cn(
      'border-none bg-transparent font-medium text-muted-foreground shadow-none transition-colors',
      'hover:bg-surface-hover hover:text-foreground aria-expanded:bg-surface-hover aria-expanded:text-foreground',
      className
    )}
    {...props}
  />
)

type Props = {
  prompt: ReturnType<typeof usePromptDraft>
  inputRef: Ref<HTMLTextAreaElement>
  harnesses: Harness[]
  defaultHarnessId: string
  run?: Run
  history: Run[]
  canStart: boolean
  canCapture: boolean
  canCancel: boolean
  start: (harness: string, instruction: string, resume: boolean) => Promise<boolean>
  capture: () => void
  cancel: () => void
}

export function isStoppedTurn(run: Run) {
  return run.resource_state === 'quiescent' && ['failed', 'cancelled', 'interrupted'].includes(run.state)
}

export function PromptInput({ prompt, inputRef, harnesses, defaultHarnessId, run, history, canStart, canCapture, canCancel,
  start, capture, cancel }: Props) {
  const { draft, edit, send } = prompt
  const hintId = useId()
  const harness = [draft.selection, run?.harness_id, defaultHarnessId].map(id =>
    harnesses.find(h => h.id === id)).find(Boolean) ?? harnesses[0]
  const active = run && run.resource_state !== 'quiescent'
  const previous = harness && history.findLast(r => r.harness_id === harness.id)
  const resumable = !!harness?.capabilities.session_resume && !!previous?.harness_session_ref
  const resume = resumable && (draft.resume?.get(harness.id) ?? true)
  let hint = ''
  if (!harness && canCapture) hint = 'Edit the isolated worktree and select Capture.'
  if (previous && canStart) {
    if (!resume) hint = 'Your next message starts a new session.'
    else if (isStoppedTurn(previous)) hint = 'Keep “Resume session” checked to try again, or uncheck it to start fresh.'
  }
  const ready = canStart && !draft.sending && !!draft.text.trim()

  return <form className="composer" onSubmit={async event => {
    event.preventDefault()
    if (ready) await send(harness.id, () => start(harness.id, draft.text.trim(), resume))
  }}>
    <Textarea ref={inputRef} aria-label="Follow-up instruction" aria-describedby={hint ? hintId : undefined}
      rows={2} placeholder={active ? 'Agent is working…' : !harness ? 'No agent configured' :
      run ? 'Ask for a follow-up or describe a change…' : 'What would you like to work on?'}
      value={draft.text} disabled={!canStart} onChange={event => edit({ text: event.target.value })}
      onKeyDown={event => {
        if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing || event.keyCode === 229) return
        event.preventDefault()
        if (!event.repeat && ready) event.currentTarget.form?.requestSubmit()
      }}/>
    {hint && <p id={hintId} role="status" className="mt-1 px-1 text-xs text-muted-foreground">{hint}</p>}
    <div className="composer-footer">
      <PromptInputTools className="flex-1 flex-wrap">
        <Select disabled={!canStart} value={harness?.id ?? ''} onValueChange={selection => edit({ selection })}>
          <PromptInputSelectTrigger aria-label="Harness" className="max-w-full gap-2 px-2" size="sm">
            <SelectValue placeholder="Choose agent"/>
          </PromptInputSelectTrigger>
          <SelectContent side="top">
            {harnesses.map(h => <SelectItem key={h.id} value={h.id}><HarnessLabel harness={h}/></SelectItem>)}
          </SelectContent>
        </Select>
        {resumable && !active && <label className="resume-option">
          <input type="checkbox" checked={resume} disabled={!canStart} aria-describedby={hint ? hintId : undefined}
            onChange={e => edit({ resume: new Map(draft.resume).set(harness.id, e.target.checked) })}/> Resume session
        </label>}
      </PromptInputTools>
      <Button variant="ghost" size="sm" disabled={!canCapture} onClick={capture} aria-label="Capture" title="Capture worktree changes">
        <Camera size={15}/><span className="capture-label">Capture</span>
      </Button>
      {active ? <Button variant="secondary" className="stop-button" size="sm" disabled={!canCancel} onClick={cancel}>
        <Square size={11} fill="currentColor"/> Stop run
      </Button> : <Button type="submit" size="icon" className="send-button" disabled={!ready}
        aria-label={run ? 'Send follow-up' : 'Start run'} title="Enter to send · Shift+Enter for a new line">
        <ArrowUp size={18} strokeWidth={2.2}/>
      </Button>}
    </div>
  </form>
}
