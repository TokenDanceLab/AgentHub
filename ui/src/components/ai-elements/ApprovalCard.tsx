import { useState } from 'react'
import { ShieldAlert, MessageCircleQuestion } from 'lucide-react'
import { Badge, Button, Input } from '@/components/ui'
import { useI18n } from '@/i18n'
import type { Interaction, InteractionDecision } from '@/lib/api'
import { cn } from '@/lib/utils'

function actionDetails(payload: string, boundary: string) {
  try {
    const data = JSON.parse(payload)
    const paths = Array.isArray(data?.paths) ? data.paths : [data?.path ?? data?.target_path]
    const files = paths
      .filter((path: unknown): path is string => typeof path === 'string' && !!path)
      .map((path: string) =>
        boundary && (path.startsWith(boundary + '/') || path.startsWith(boundary + '\\'))
          ? path.slice(boundary.length + 1) || path
          : path,
      )
    return [typeof data?.command === 'string' && data.command, ...files].filter(Boolean).join('\n')
  } catch {
    return ''
  }
}

type Props = {
  item: Interaction
  boundary: string
  disabled: boolean
  decide: (decision: InteractionDecision, answer?: string) => Promise<boolean>
}

export function ApprovalCard({ item, boundary, disabled, decide }: Props) {
  const { t } = useI18n()
  const [answer, setAnswer] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const question = item.kind === 'clarification'
  const high = item.tier === 'T2'
  const details = actionDetails(item.payload_json, boundary)
  const locked = disabled || submitted

  async function send(decision: InteractionDecision) {
    if (locked || (decision === 'approved_for_run' && item.tier !== 'T1')) return
    if (await decide(decision, question ? answer.trim() : undefined)) setSubmitted(true)
  }

  return (
    <section
      aria-label={question ? t('approval.questionLabel') : t('approval.permissionLabel')}
      className={cn('approval', high && 'high-risk')}
    >
      <div className="approval-heading">
        {question ? (
          <>
            <MessageCircleQuestion size={16}/> {t('approval.agentNeedsInput')}
          </>
        ) : (
          <>
            <ShieldAlert size={16} className={high ? 'text-destructive' : 'text-warning'}/>
            {t('approval.permissionLabel')}
            {high && <Badge variant="destructive">{t('approval.highRisk')}</Badge>}
          </>
        )}
      </div>
      <p className="approval-action">{item.action_summary}</p>
      {details && details !== item.action_summary && (
        <pre className="rounded-lg border bg-surface-dim p-3 text-xs whitespace-pre-wrap">{details}</pre>
      )}
      {boundary && (
        <div className="approval-scope">
          <span>{t('approval.workspace')}</span>
          <code className="truncate">{boundary}</code>
        </div>
      )}
      {submitted ? (
        <p role="status" className="text-xs text-muted-foreground">{t('approval.responseSent')}</p>
      ) : question ? (
        <form
          className="flex gap-2"
          onSubmit={event => {
            event.preventDefault()
            if (answer.trim()) void send('answered')
          }}
        >
          <Input
            required
            aria-label={t('approval.replyLabel')}
            placeholder={t('approval.replyPlaceholder')}
            disabled={locked}
            value={answer}
            onChange={e => setAnswer(e.target.value)}
          />
          <Button type="submit" variant="default" disabled={locked || !answer.trim()}>{t('approval.replyLabel')}</Button>
        </form>
      ) : (
        <div
          className="approval-actions"
          onKeyDown={event => {
            if (high && event.key === 'Enter') event.preventDefault()
            if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.repeat) return
            const key = event.key.toLowerCase()
            if (key === 'a' || key === 'd' || (key === 'r' && item.tier === 'T1')) {
              event.preventDefault()
              void send(key === 'a' ? 'approved_once' : key === 'r' ? 'approved_for_run' : 'rejected')
            }
          }}
        >
          <Button variant="default" size="sm" disabled={locked} aria-keyshortcuts="Alt+A" title="Alt+A"
            onClick={() => void send('approved_once')}>{t('approval.allowOnce')}</Button>
          {item.tier === 'T1' && (
            <Button variant="secondary" size="sm" disabled={locked} aria-keyshortcuts="Alt+R" title="Alt+R"
              onClick={() => void send('approved_for_run')}>{t('approval.allowForRun')}</Button>
          )}
          <Button variant="ghost" size="sm" className="text-destructive" disabled={locked} aria-keyshortcuts="Alt+D" title="Alt+D"
            onClick={() => void send('rejected')}>{t('approval.deny')}</Button>
        </div>
      )}
    </section>
  )
}
