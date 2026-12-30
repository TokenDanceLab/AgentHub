import { useState } from 'react'
import { ArrowUp, Camera, Square } from 'lucide-react'
import { Button, Textarea } from '@/components/ui'
import type { Harness, Run } from '@/lib/api'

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

export function PromptInput({ harnesses, defaultHarnessId, run, history, canStart, canCapture, canCancel,
  start, capture, cancel }: Props) {
  const [draft, setDraft] = useState('')
  const [selection, setSelection] = useState('')
  const [resume, setResume] = useState(true)
  const harness = [selection, run?.harness_id, defaultHarnessId].map(id =>
    harnesses.find(h => h.id === id)).find(Boolean) ?? harnesses[0]
  const active = run && run.resource_state !== 'quiescent'
  const resumable = harness?.capabilities.session_resume && history.findLast(r => r.harness_id === harness.id)?.harness_session_ref
  const ready = !!harness && canStart && !active && !!draft.trim()

  return <form className="m-4 mt-0 rounded-xl border border-border-strong bg-surface-elevated p-2 shadow-xs focus-within:border-primary"
    onSubmit={async event => {
      event.preventDefault()
      if (ready && await start(harness.id, draft.trim(), !!resumable && resume)) setDraft('')
    }}>
    <Textarea aria-label="Follow-up instruction" rows={2} placeholder={active ? 'Run in progress…' : 'Describe the next change…'}
      className="max-h-48 min-h-16 resize-none border-0 bg-transparent text-[13px] [field-sizing:content]"
      value={draft} disabled={!canStart || !!active || !harness} onChange={event => setDraft(event.target.value)}
      onKeyDown={event => {
        if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing || event.keyCode === 229) return
        event.preventDefault()
        if (!event.repeat && ready) event.currentTarget.form?.requestSubmit()
      }}/>
    <div className="flex flex-wrap items-center gap-2">
      <select aria-label="Harness" className="h-8 max-w-[45%] rounded-full border bg-surface px-2 text-xs"
        disabled={!canStart || !!active} value={harness?.id ?? ''} onChange={e => setSelection(e.target.value)}>
        {harnesses.map(h => <option key={h.id} value={h.id}>{h.display_name || h.id}</option>)}
      </select>
      {resumable && !active && <label className="flex items-center gap-1 text-xs text-muted-foreground">
        <input type="checkbox" checked={resume} onChange={e => setResume(e.target.checked)}/> Resume session
      </label>}
      <Button variant="ghost" className="ml-auto" disabled={!canCapture} onClick={capture}>
        <Camera size={14}/> Capture
      </Button>
      {active ? <Button variant="destructive" disabled={!canCancel} onClick={cancel}>
        <Square size={12} fill="currentColor"/> Stop run
      </Button> : <Button type="submit" variant="default" disabled={!ready}
        aria-label={run ? 'Send follow-up' : 'Start run'} title="Enter to send · Shift+Enter for a new line">
        <ArrowUp size={16}/>
      </Button>}
    </div>
  </form>
}
