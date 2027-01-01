import { Fragment, useState, type ReactNode } from 'react'
import {
  CheckCircle2, ChevronRight, GitBranch, ListChecks, Play,
  RefreshCw, ShieldCheck, Square, TriangleAlert,
} from 'lucide-react'
import {
  Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle, DialogTrigger,
  Tabs, TabsContent, TabsList, TabsTrigger,
} from '@/components/ui'
import { useI18n } from '@/i18n'
import { api, type Check as CheckResult, type Harness, type Project, type Run, type ThreadDetail } from '@/lib/api'
import { useControls } from '../shell/controls'
import {
  listInspectorTabs, registerInspectorTab, type InspectorTabContext,
} from './inspectorRegistry'
import './review.css'

const SLOT = '\u0000'

function insertSlot(template: string, node: ReactNode) {
  return template.split(SLOT).map((part, i) => (
    <Fragment key={i}>{i > 0 && node}{part}</Fragment>
  ))
}

function evidence(raw: string, fallback: string) {
  try {
    const value = JSON.parse(raw)
    return typeof value?.summary === 'string' ? value.summary || fallback : JSON.stringify(value, null, 2)
  } catch {
    return raw
  }
}

function CheckRow({ check, stale, active }: { check: CheckResult; stale: boolean; active?: Run }) {
  const { locked, submit } = useControls()
  const { t } = useI18n()
  const [requested, setRequested] = useState(false)
  const runId = active?.run_id
  const storageError = active?.error_code === 'CHECK_RESULT_UNAVAILABLE'
  const stopping = requested && !!runId && !storageError
  const statusLabel = check.status === 'passed'
    ? t('review.checkPassed')
    : check.status === 'failed'
      ? t('review.checkFailed')
      : check.status === 'queued'
        ? t('review.checkQueued')
        : check.status === 'running'
          ? t('review.checkRunning')
          : check.status.replaceAll('_', ' ')

  async function stop() {
    if (!runId || locked || stopping) return
    setRequested(true)
    const accepted = await submit(() => api.cancelRun(runId))
    if (!accepted) setRequested(false)
  }

  return (
    <div className="review-check flex flex-wrap items-start gap-1.5">
      <details className="min-w-0 flex-1">
        <summary>
          <ChevronRight size={13}/>
          <code className="mr-auto">{check.check_name}</code>
          <span className={
            check.status === 'passed'
              ? 'text-diff-add-text'
              : check.status === 'failed'
                ? 'text-diff-del-text'
                : 'text-warning'
          }>
            {statusLabel}
          </span>
          {stale && <span className="text-muted-foreground">{t('review.older')}</span>}
        </summary>
        <pre className="ah-log">{evidence(check.evidence_json, t('review.noOutput'))}</pre>
      </details>
      {runId && (
        <Button size="xs" variant="outline" aria-label={t('review.stopCheck', { name: check.check_name })} disabled={locked || stopping} onClick={stop}>
          <Square size={10} fill="currentColor"/>{stopping ? t('thread.stopping') : t('composer.stop')}
        </Button>
      )}
      {storageError && <p className="basis-full text-warning" role="alert">{active.error_message}</p>}
    </div>
  )
}

function ChecksAndShip({ detail, project }: { detail: ThreadDetail; project?: Project }) {
  const { snapshot, submit, locked, moved, sync } = useControls()
  const { t } = useI18n()
  const { thread, allowed_actions: actions, deliveries } = detail
  const isWorktree = thread.env_mode === 'worktree'
  const latestRevision = detail.revisions?.at(-1)
  const checks = detail.checks ?? []
  const projectChecks = project?.config?.checks ?? []
  const builtinTemplates = snapshot?.check_templates ?? []
  const pendingDelivery = deliveries?.find(d => d.state === 'uncertain' || d.state === 'planned' || d.state === 'committing')
  const latestCommitted = deliveries?.toReversed().find(d => d.state === 'committed')
  const canCheck = !locked && !!actions?.includes('start_check')
  const canDeliver = isWorktree && !locked && !pendingDelivery && !moved && !detail.blockers?.length && !!actions?.includes('deliver')
  const branchPrefix = project?.settings?.branch_prefix || snapshot?.environment?.settings.branch_prefix || 'agenthub/'
  const branchName = branchPrefix + thread.thread_id
  const targetBranch = thread.target_branch || project?.vcs.default_branch || 'main'

  function isCheckRunning(name: string) {
    return checks.some(c => !c.stale && c.check_name === name && ['queued', 'running'].includes(c.status))
  }

  return (
    <div className="review-checks">
      <section>
        <div className="review-section-title">
          <h3><ListChecks size={15}/> {t('nav.checks')}</h3>
          {builtinTemplates.map(name => (
            <Button
              key={name}
              size="xs"
              variant="outline"
              disabled={!canCheck || isCheckRunning(name)}
              onClick={() => submit(() => api.startCheck(thread.thread_id, name, latestRevision))}
            >
              <Play size={11}/> {name}
            </Button>
          ))}
        </div>

        {projectChecks.length > 0 && (
          <div className="grid gap-2">
            {projectChecks.map(chk => {
              const commandText = chk.command.join(' ')
              return (
                <div key={chk.name} className="flex items-center justify-between gap-2 rounded-lg border px-2.5 py-2">
                  <div className="min-w-0">
                    <div className="text-xs font-medium">{chk.name}</div>
                    <code className="block truncate text-xs text-muted-foreground">{commandText}</code>
                  </div>
                  {chk.approved ? (
                    <Button
                      size="xs"
                      variant="secondary"
                      disabled={!canCheck || isCheckRunning(chk.name)}
                      onClick={() => submit(() => api.startCheck(thread.thread_id, chk.name, latestRevision))}
                    >
                      <Play size={11}/> {t('review.run')}
                    </Button>
                  ) : (
                    <Button
                      size="xs"
                      variant="outline"
                      disabled={locked || !project}
                      onClick={() => submit(async () => {
                        await api.approveProjectCommand(project!.project_id, chk.command)
                        await api.startCheck(thread.thread_id, chk.name, latestRevision)
                      })}
                    >
                      <ShieldCheck size={12}/> {t('review.approveAndRun')}
                    </Button>
                  )}
                </div>
              )
            })}
          </div>
        )}

        {!checks.length ? (
          <p className="text-xs text-muted-foreground">
            {t('review.checksEmpty')}
          </p>
        ) : (
          checks.toReversed().map(check => {
            const active = check.status === 'running' && check.run_id
              ? detail.runs?.find(r => r.run_id === check.run_id && r.kind === 'check' && r.resource_state === 'active')
              : undefined
            return <CheckRow key={check.check_id} check={check} stale={check.stale} active={active}/>
          })
        )}
      </section>

      {isWorktree && (
        <section>
          <div className="review-section-title">
            <h3><GitBranch size={15}/> {t('review.ship')}</h3>
            {!moved && (
              <Button
                size="xs"
                variant="ghost"
                disabled={locked || !actions?.includes('sync_base')}
                onClick={sync}
                title={t('review.rebaseTooltip', { branch: targetBranch })}
              >
                <RefreshCw size={12}/> {t('review.syncBase')}
              </Button>
            )}
          </div>

          {moved && (
            <div className="ah-warning rounded-lg flex items-center gap-2 text-xs">
              <TriangleAlert size={14} className="shrink-0"/>
              <span className="flex-1">{t('review.branchMoved', { branch: targetBranch })}</span>
              <Button size="xs" disabled={locked || !actions?.includes('sync_base')} onClick={sync}>{t('review.sync')}</Button>
            </div>
          )}

          {pendingDelivery && pendingDelivery.state !== 'planned' && (
            <div className="ah-warning rounded-lg grid gap-2 text-xs">
              <p>{t('review.deliveryUnconfirmed')}</p>
              <Button size="xs" disabled={locked || !actions?.includes('probe_delivery')}
                onClick={() => submit(() => api.probeDelivery(pendingDelivery.delivery_id))}>
                {t('review.verifyStatus')}
              </Button>
            </div>
          )}

          {latestCommitted && (
            <div className="flex items-center gap-2 rounded-lg border px-3 py-2 text-xs">
              <CheckCircle2 size={14} className="text-success shrink-0"/>
              <span className="truncate">
                {insertSlot(
                  t('review.lastShippedVia', {
                    target: SLOT,
                  }),
                  <strong>{latestCommitted.mode === 'branch' ? t('review.branchMode') : targetBranch}</strong>,
                )}
              </span>
            </div>
          )}

          {detail.blockers?.map(reason => (
            <p className="text-xs text-warning" key={reason}>{reason}</p>
          ))}

          <div className="grid gap-2">
            <Button
              variant="default"
              size="sm"
              className="w-full justify-center"
              disabled={!canDeliver}
              onClick={() => submit(() => api.deliver(thread.thread_id, 'branch'))}
            >
              <GitBranch size={13}/> {t('review.createBranch')}
            </Button>

            <Dialog>
              <DialogTrigger asChild>
                <Button variant="secondary" size="sm" className="w-full justify-center" disabled={!canDeliver}>
                  {t('review.applyToBranch', { branch: targetBranch })}
                </Button>
              </DialogTrigger>
              <DialogContent className="ah-dialog">
                <DialogTitle>{t('review.applyDialogTitle', { branch: targetBranch })}</DialogTitle>
                <DialogDescription className="mt-2 text-sm text-muted-foreground">
                  {insertSlot(t('review.applyDialogBody', { branch: SLOT }), <code>{targetBranch}</code>)}
                </DialogDescription>
                <div className="mt-5 flex justify-end gap-2">
                  <DialogClose asChild><Button variant="ghost">{t('review.cancel')}</Button></DialogClose>
                  <DialogClose asChild>
                    <Button variant="default" onClick={() => void submit(() => api.deliver(thread.thread_id, 'local_apply'))}>
                      {t('review.applyToBranch', { branch: targetBranch })}
                    </Button>
                  </DialogClose>
                </div>
              </DialogContent>
            </Dialog>
          </div>

          <p className="text-xs text-subtle-foreground">
            {t('review.branchTarget')} <code>{branchName}</code>
          </p>
        </section>
      )}
    </div>
  )
}

registerInspectorTab({
  id: 'checks',
  order: 30,
  label: (ctx, t) => ctx.isWorktree ? t('nav.checksAndShip') : t('nav.checks'),
  icon: <ListChecks size={14}/>,
  isVisible: ctx => ctx.supportsDiff || ctx.hasProjectChecks,
  render: ctx => <ChecksAndShip detail={ctx.detail} project={ctx.project}/>,
})

export function Review({
  detail,
  project,
  harnesses,
  seq,
  tab,
  onTab,
  requestedFilePath,
  onPreviewFile,
  onDuplicateThread,
}: {
  detail: ThreadDetail
  project?: Project
  harnesses?: Harness[]
  seq?: number
  tab: string
  onTab: (value: string) => void
  requestedFilePath?: string
  onPreviewFile?: (path: string) => void
  onDuplicateThread?: () => void
}) {
  const { t } = useI18n()
  const supportsDiff = !!project && (project.vcs.kind === 'git' || project.vcs.kind === 'multi_repo')
  const hasProjectChecks = (project?.config?.checks?.length ?? 0) > 0
  const isWorktree = detail.thread.env_mode === 'worktree'
  const ctx: InspectorTabContext = {
    detail,
    project,
    harnesses,
    seq,
    supportsDiff,
    hasProjectChecks,
    isWorktree,
    requestedFilePath,
    onPreviewFile,
    onDuplicateThread,
  }
  const tabs = listInspectorTabs(ctx)
  const activeTab = tabs.some(item => item.id === tab) ? tab : (tabs[0]?.id ?? '')

  return (
    <section aria-label={t('review.inspectorLabel')} className="review-pane">
      <Tabs value={activeTab} onValueChange={onTab} className="flex flex-col min-h-0 h-full">
        <header className="review-header">
          <TabsList aria-label={t('review.inspectorTabs')} className="review-tabs">
            {tabs.map(item => (
              <TabsTrigger key={item.id} value={item.id}>{item.icon} {item.label(ctx, t)}</TabsTrigger>
            ))}
          </TabsList>
        </header>
        {tabs.map(item => (
          <TabsContent key={item.id} value={item.id} forceMount hidden={activeTab !== item.id} className="review-panel">
            {item.render(ctx)}
          </TabsContent>
        ))}
      </Tabs>
    </section>
  )
}
