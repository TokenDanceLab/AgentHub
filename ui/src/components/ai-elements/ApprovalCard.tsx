import { useState } from 'react'
import { ShieldAlert, MessageCircleQuestion } from 'lucide-react'
import { Badge, Button, Input } from '@/components/ui'
import type { Interaction, InteractionDecision } from '@/lib/api'
import { cn } from '@/lib/utils'

function actionDetails(payload: string) {
  try {
    const data = JSON.parse(payload)
    const paths = Array.isArray(data?.paths) ? data.paths : [data?.path ?? data?.target_path]
    return [data?.command, ...paths].filter((v): v is string => typeof v === 'string' && !!v).join('\n')
  } catch { return '' }
}

type Props = {
  item: Interaction
  boundary: string
  disabled: boolean
  decide: (decision: InteractionDecision, answer?: string) => Promise<boolean>
}

export function ApprovalCard({ item, boundary, disabled, decide }: Props) {
  const [answer, setAnswer] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const question = item.kind === 'clarification'
  const high = item.tier === 'T2'
  const details = actionDetails(item.payload_json)
  const locked = disabled || submitted
  async function send(decision: InteractionDecision) {
    if (locked || (decision === 'approved_for_run' && item.tier !== 'T1')) return
    if (await decide(decision, question ? answer.trim() : undefined)) setSubmitted(true)
  }

  return <section aria-label={question ? 'Clarification' : 'Approval required'}
    className={cn('space-y-3 rounded-xl border p-4', high
      ? 'border-destructive-border bg-destructive-bg' : 'border-warning-border bg-warning-bg')}>
    <div className="flex flex-wrap items-center gap-2 font-semibold">
      {question ? <><MessageCircleQuestion size={16}/> Clarification requested</> :
        <><ShieldAlert size={16} className={high ? 'text-destructive' : 'text-warning'}/>
          Approval required
          <Badge variant={high ? 'destructive' : 'warning'}>
            {item.tier}{high ? ' · High risk' : item.tier === 'T1' ? ' · Write' : ''}
          </Badge></>}
    </div>
    <p className="whitespace-pre-wrap">{item.action_summary}</p>
    {details && details !== item.action_summary &&
      <pre className="rounded-md border bg-surface p-3 text-xs whitespace-pre-wrap">{details}</pre>}
    <div className="space-y-1 text-xs text-muted-foreground">
      <div>Worktree · <code>{boundary}</code></div>
      {item.scope_key && <div>Scope · <code>{item.scope_key}</code></div>}
    </div>
    {submitted ? <p role="status">Decision sent</p> : question ?
      <form className="flex gap-2" onSubmit={event => {
        event.preventDefault()
        if (answer.trim()) void send('answered')
      }}>
        <Input required aria-label="Answer" disabled={locked} value={answer}
          onChange={e => setAnswer(e.target.value)}/>
        <Button type="submit" variant="default" disabled={locked || !answer.trim()}>Answer</Button>
      </form> :
      <div className="flex flex-wrap gap-2" onKeyDown={event => {
        if (high && event.key === 'Enter') event.preventDefault()
        if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.repeat) return
        const key = event.key.toLowerCase()
        if (key === 'a' || key === 'd' || (key === 'r' && item.tier === 'T1')) {
          event.preventDefault()
          void send(key === 'a' ? 'approved_once' : key === 'r' ? 'approved_for_run' : 'rejected')
        }
      }}>
        <Button variant="default" disabled={locked} aria-keyshortcuts="Alt+A" title="Alt+A"
          onClick={() => void send('approved_once')}>Approve once</Button>
        {item.tier === 'T1' &&
          <Button disabled={locked} aria-keyshortcuts="Alt+R" title="Alt+R"
            onClick={() => void send('approved_for_run')}>Allow for this run</Button>}
        <Button variant="destructive" disabled={locked} aria-keyshortcuts="Alt+D" title="Alt+D"
          onClick={() => void send('rejected')}>Reject</Button>
      </div>}
  </section>
}
