import { useEffect, useState } from 'react'
import {
  ArrowUpRight, CircleCheck, CircleDashed, CornerDownRight, LoaderCircle, Merge, ShieldAlert, Square, TriangleAlert,
} from 'lucide-react'
import { HarnessIcon } from '@/components/HarnessIcon'
import { Button } from '@/components/ui'
import { useI18n, type MessageKey } from '@/i18n'
import { api, type ContextRef, type DelegationSummary, type DelegationWorkState } from '@/lib/api'

type StateMeta = {
  icon: typeof LoaderCircle
  tone: string
  spinning?: boolean
  labelKey: MessageKey
}

const STATE_META: Record<DelegationWorkState, StateMeta> = {
  working: { icon: LoaderCircle, tone: 'delegation-state-working', spinning: true, labelKey: 'delegation.state.working' },
  waiting_interaction: { icon: ShieldAlert, tone: 'delegation-state-waiting', labelKey: 'delegation.state.waiting_interaction' },
  result_available: { icon: CircleCheck, tone: 'delegation-state-done', labelKey: 'delegation.state.result_available' },
  failed: { icon: TriangleAlert, tone: 'delegation-state-failed', labelKey: 'delegation.state.failed' },
  cancelled: { icon: CircleDashed, tone: 'delegation-state-muted', labelKey: 'delegation.state.cancelled' },
  idle: { icon: CircleDashed, tone: 'delegation-state-muted', labelKey: 'delegation.state.idle' },
}

type Props = {
  threadId: string
  online: boolean
  refreshKey?: number
  refreshToken?: number
  fallbackHarnessId?: string
  onOpenChild: (threadId: string) => void
  onBringBack: (targetThreadId: string, ref: ContextRef) => void
  onChanged?: () => void
  onError: (error: unknown) => void
}

export function DelegatedTasksStrip({
  threadId,
  online,
  refreshKey,
  refreshToken,
  fallbackHarnessId,
  onOpenChild,
  onBringBack,
  onChanged,
  onError,
}: Props) {
  const { t } = useI18n()
  const [children, setChildren] = useState<DelegationSummary[]>([])
  const [epoch, setEpoch] = useState(0)
  const [pending, setPending] = useState<{ id: string; action: 'cancel' | 'merge' } | null>(null)

  useEffect(() => {
    if (!online) return
    const controller = new AbortController()
    api.listChildDelegations(threadId, controller.signal)
      .then(response => {
        if (!controller.signal.aborted) setChildren(response?.children ?? [])
      })
      .catch(() => {
        // Child list is optional chrome; stay silent when the endpoint is unavailable.
      })
    return () => controller.abort()
  }, [threadId, online, refreshKey, refreshToken, epoch])

  async function cancelChild(child: DelegationSummary) {
    if (pending) return
    setPending({ id: child.thread.thread_id, action: 'cancel' })
    try {
      await api.cancelThreadTree(child.thread.thread_id)
      setEpoch(value => value + 1)
      onChanged?.()
    } catch (error) {
      onError(error)
    } finally {
      setPending(null)
    }
  }

  async function bringBack(child: DelegationSummary) {
    if (pending) return
    setPending({ id: child.thread.thread_id, action: 'merge' })
    try {
      const result = await api.mergeBackThread(child.thread.thread_id)
      onBringBack(result.target_thread_id, result.context_ref)
    } catch (error) {
      onError(error)
    } finally {
      setPending(null)
    }
  }

  if (!children.length) return null

  return (
    <section className="delegation-strip" aria-label={t('delegation.label')}>
      <div className="delegation-strip-head">
        <CornerDownRight size={12} aria-hidden="true"/>
        <span>{t('delegation.label')}</span>
        <span className="delegation-strip-count">{children.length}</span>
      </div>
      <ul className="delegation-list">
        {children.map(child => {
          const meta = STATE_META[child.work_state] ?? STATE_META.idle
          const Icon = meta.icon
          const title = child.thread.title?.trim() || t('thread.untitled')
          const harnessId = child.latest_run?.harness_id || fallbackHarnessId || ''
          const summary = child.work_state === 'result_available' ? (child.summary ?? '').trim() : ''
          const stateLabel = t(meta.labelKey)
          const canCancel = child.work_state === 'working' || child.work_state === 'waiting_interaction'
          return (
            <li key={child.thread.thread_id} className="delegation-row" data-work-state={child.work_state}>
              <span
                className={`delegation-state ${meta.tone}`}
                role="img"
                aria-label={stateLabel}
                title={stateLabel}
              >
                <Icon size={13} className={meta.spinning ? 'motion-safe:animate-spin' : undefined} aria-hidden="true"/>
              </span>
              <HarnessIcon id={harnessId} size={14}/>
              <button
                type="button"
                className="delegation-title"
                title={title}
                onClick={() => onOpenChild(child.thread.thread_id)}
              >
                {title}
              </button>
              {summary && <span className="delegation-summary" title={summary}>{summary}</span>}
              <div className="delegation-actions">
                {canCancel && (
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    aria-label={t('delegation.cancelTask', { title })}
                    title={t('delegation.cancelTask', { title })}
                    disabled={!!pending}
                    onClick={() => void cancelChild(child)}
                  >
                    <Square size={11}/>
                  </Button>
                )}
                {child.work_state === 'result_available' && (
                  <Button
                    type="button"
                    size="xs"
                    variant="ghost"
                    className="delegation-bring-back"
                    title={t('delegation.bringBackTask', { title })}
                    disabled={!!pending}
                    onClick={() => void bringBack(child)}
                  >
                    <Merge size={12}/> {t('thread.mergeBack')}
                  </Button>
                )}
                <Button
                  type="button"
                  size="icon-xs"
                  variant="ghost"
                  aria-label={t('delegation.viewTask', { title })}
                  title={t('delegation.viewTask', { title })}
                  onClick={() => onOpenChild(child.thread.thread_id)}
                >
                  <ArrowUpRight size={13}/>
                </Button>
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
