import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { ChevronDown, GitBranch, Laptop } from 'lucide-react'
import { HarnessIcon } from '@/components/HarnessIcon'
import { Button, Dialog, DialogContent, DialogFooter, DialogTitle, Textarea } from '@/components/ui'
import { useI18n } from '@/i18n'
import { api, type DelegateTaskResult, type Harness } from '@/lib/api'

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  parentThreadId: string
  harnesses: Harness[]
  enabledHarnessIds?: string[]
  harnessInstalled?: Record<string, boolean>
  initialHarnessId?: string
  isGitRepo: boolean
  onDelegated: (result: DelegateTaskResult) => void
  onError: (error: unknown) => void
}

function shortHarnessName(harness: Harness) {
  const name = harness.display_name?.trim() || harness.id
  return name.replace(/\s*\(ACP\)$/i, '')
}

export function delegationHarnessOptions(
  harnesses: Harness[],
  enabledHarnessIds?: string[],
  harnessInstalled?: Record<string, boolean>,
) {
  const filtered = harnesses.filter(harness => {
    if (enabledHarnessIds?.length && !enabledHarnessIds.includes(harness.id)) return false
    if (harnessInstalled?.[harness.id] === false) return false
    return true
  })
  return filtered.length ? filtered : harnesses
}

export function DelegateDialog({
  open,
  onOpenChange,
  parentThreadId,
  harnesses,
  enabledHarnessIds,
  harnessInstalled,
  initialHarnessId,
  isGitRepo,
  onDelegated,
  onError,
}: Props) {
  const { t } = useI18n()
  const agentId = useId()
  const taskId = useId()
  const workspaceLabelId = useId()
  const autoWakeupId = useId()
  const textareaRef = useRef<HTMLTextAreaElement>(null)
  const inFlight = useRef(false)
  const options = useMemo(
    () => delegationHarnessOptions(harnesses, enabledHarnessIds, harnessInstalled),
    [harnesses, enabledHarnessIds, harnessInstalled],
  )
  const preferredHarnessId = useMemo(() => (
    [initialHarnessId, ...options.map(option => option.id)]
      .find(id => !!id && options.some(option => option.id === id)) ?? options[0]?.id ?? ''
  ), [initialHarnessId, options])
  const [harnessId, setHarnessId] = useState(preferredHarnessId)
  const [task, setTask] = useState('')
  const [isolation, setIsolation] = useState<'shared' | 'worktree'>('shared')
  const [autoWakeup, setAutoWakeup] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open) return
    setHarnessId(preferredHarnessId)
    setTask('')
    setIsolation('shared')
    setAutoWakeup(false)
    setSubmitting(false)
    inFlight.current = false
  }, [open, preferredHarnessId])

  async function submit() {
    const trimmed = task.trim()
    if (!trimmed || !harnessId || inFlight.current) return
    inFlight.current = true
    setSubmitting(true)
    try {
      const result = await api.delegateTask(parentThreadId, {
        task: trimmed,
        harness_id: harnessId,
        ...(isGitRepo ? { isolation } : {}),
        auto_wakeup: autoWakeup || undefined,
      })
      setTask('')
      onDelegated(result)
    } catch (error) {
      onError(error)
    } finally {
      inFlight.current = false
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        aria-describedby={undefined}
        className="ah-dialog delegate-dialog"
        onOpenAutoFocus={event => {
          event.preventDefault()
          textareaRef.current?.focus()
        }}
      >
        <form
          className="delegate-form"
          onSubmit={event => {
            event.preventDefault()
            void submit()
          }}
        >
          <DialogTitle className="pr-6">{t('delegate.title')}</DialogTitle>
          <div className="delegate-fields">
            <div className="delegate-field">
              <label className="delegate-label" htmlFor={agentId}>{t('delegate.agent')}</label>
              {options.length > 0 ? (
                <div className="delegate-agent">
                  <HarnessIcon id={harnessId} size={16}/>
                  <select
                    id={agentId}
                    className="delegate-agent-select"
                    value={harnessId}
                    disabled={submitting}
                    onChange={event => setHarnessId(event.target.value)}
                  >
                    {options.map(harness => (
                      <option key={harness.id} value={harness.id}>{shortHarnessName(harness)}</option>
                    ))}
                  </select>
                  <ChevronDown size={13} className="delegate-agent-chevron" aria-hidden="true"/>
                </div>
              ) : (
                <span className="delegate-empty">{t('delegate.noAgents')}</span>
              )}
            </div>

            <div className="delegate-field">
              <label className="delegate-label" htmlFor={taskId}>{t('delegate.taskLabel')}</label>
              <Textarea
                ref={textareaRef}
                id={taskId}
                rows={3}
                className="delegate-task"
                value={task}
                placeholder={t('delegate.taskPlaceholder')}
                disabled={submitting}
                onChange={event => setTask(event.target.value)}
                onKeyDown={event => {
                  if (event.nativeEvent.isComposing || event.keyCode === 229) return
                  if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
                    event.preventDefault()
                    event.currentTarget.form?.requestSubmit()
                  }
                }}
              />
            </div>

            {isGitRepo && (
              <div className="delegate-field">
                <span className="delegate-label" id={workspaceLabelId}>{t('delegate.workspace')}</span>
                <div className="delegate-isolation" role="group" aria-labelledby={workspaceLabelId}>
                  <button
                    type="button"
                    className="delegate-isolation-option"
                    aria-pressed={isolation === 'shared'}
                    disabled={submitting}
                    onClick={() => setIsolation('shared')}
                  >
                    <Laptop size={13} aria-hidden="true"/>
                    <span>{t('delegate.shared')}</span>
                  </button>
                  <button
                    type="button"
                    className="delegate-isolation-option"
                    aria-pressed={isolation === 'worktree'}
                    disabled={submitting}
                    onClick={() => setIsolation('worktree')}
                  >
                    <GitBranch size={13} aria-hidden="true"/>
                    <span>{t('delegate.worktree')}</span>
                  </button>
                </div>
              </div>
            )}

            <label className="delegate-opt-in" htmlFor={autoWakeupId}>
              <input
                id={autoWakeupId}
                type="checkbox"
                checked={autoWakeup}
                disabled={submitting}
                onChange={event => setAutoWakeup(event.target.checked)}
              />
              <span>{t('delegate.autoWakeup')}</span>
            </label>
          </div>

          <DialogFooter>
            <Button type="submit" size="sm" disabled={!task.trim() || !harnessId || submitting}>
              {t('delegate.start')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
