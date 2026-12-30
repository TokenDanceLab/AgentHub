// Adapted from Vercel AI Elements prompt-input. Local changes and Apache-2.0 terms in LICENSE.
import { useState, type ComponentProps, type HTMLAttributes } from 'react'
import { ArrowUp, Camera, Square } from 'lucide-react'
import { HarnessLabel } from '@/components/HarnessIcon'
import { Button, Textarea, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { cn } from '@/lib/utils'
import type { Harness, Run } from '@/lib/api'
import { usePromptDraft } from './PromptDrafts'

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

export function PromptInput({ workId, ...props }: Props & { workId: string }) {
  const draft = usePromptDraft(workId)
  return <PromptForm key={props.run?.run_id} {...props} {...draft}/>
}

function PromptForm({ harnesses, defaultHarnessId, run, history, canStart, canCapture, canCancel,
  start, capture, cancel, draft, edit, clearSent }: Props & ReturnType<typeof usePromptDraft>) {
  const [resume, setResume] = useState(true)
  const harness = [draft.selection, run?.harness_id, defaultHarnessId].map(id =>
    harnesses.find(h => h.id === id)).find(Boolean) ?? harnesses[0]
  const active = run && run.resource_state !== 'quiescent'
  const resumable = harness?.capabilities.session_resume && history.findLast(r => r.harness_id === harness.id)?.harness_session_ref
  const ready = !!harness && canStart && !active && !!draft.text.trim()

  return <form className="composer" onSubmit={async event => {
    event.preventDefault()
    if (ready && await start(harness.id, draft.text.trim(), !!resumable && resume)) clearSent()
  }}>
    <Textarea aria-label="Follow-up instruction" rows={2} placeholder={active ? 'Agent is working…' :
      run ? 'Ask for a follow-up or describe a change…' : 'What would you like to work on?'}
      value={draft.text} disabled={!canStart || !!active || !harness} onChange={event => edit({ text: event.target.value })}
      onKeyDown={event => {
        if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing || event.keyCode === 229) return
        event.preventDefault()
        if (!event.repeat && ready) event.currentTarget.form?.requestSubmit()
      }}/>
    <div className="composer-footer">
      <PromptInputTools className="flex-1 flex-wrap">
        <Select disabled={!canStart || !!active} value={harness?.id ?? ''} onValueChange={selection => edit({ selection })}>
          <PromptInputSelectTrigger aria-label="Harness" className="max-w-full gap-2 px-2" size="sm">
            <SelectValue placeholder="Choose agent"/>
          </PromptInputSelectTrigger>
          <SelectContent side="top">
            {harnesses.map(h => <SelectItem key={h.id} value={h.id}><HarnessLabel harness={h}/></SelectItem>)}
          </SelectContent>
        </Select>
        {resumable && !active && <label className="resume-option">
          <input type="checkbox" checked={resume} onChange={e => setResume(e.target.checked)}/> Resume session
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
