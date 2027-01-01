import { useState } from 'react'
import {
  CheckCircle2, ChevronRight, FileDiff, FolderOpen, GitBranch, ListChecks, Play,
  RefreshCw, ShieldCheck, Square, TriangleAlert,
} from 'lucide-react'
import {
  Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle, DialogTrigger,
  Tabs, TabsContent, TabsList, TabsTrigger,
} from '@/components/ui'
import { api, type Check as CheckResult, type Project, type Run, type ThreadDetail } from '@/lib/api'
import { FilesPane } from '../files/FilesPane'
import { useControls } from '../shell/controls'
import { Diff } from './Diff'
import './review.css'

function evidence(raw: string) {
  try {
    const value = JSON.parse(raw)
    return typeof value?.summary === 'string' ? value.summary || 'No output.' : JSON.stringify(value, null, 2)
  } catch {
    return raw
  }
}

function CheckRow({ check, stale, active }: { check: CheckResult; stale: boolean; active?: Run }) {
  const { locked, submit } = useControls()
  const [requested, setRequested] = useState(false)
  const runId = active?.run_id
  const storageError = active?.error_code === 'CHECK_RESULT_UNAVAILABLE'
  const stopping = requested && !!runId && !storageError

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
            {check.status}
          </span>
          {stale && <span className="text-muted-foreground">· older</span>}
        </summary>
        <pre className="ah-log">{evidence(check.evidence_json)}</pre>
      </details>
      {runId && (
        <Button size="xs" variant="outline" aria-label={'Stop ' + check.check_name} disabled={locked || stopping} onClick={stop}>
          <Square size={10} fill="currentColor"/>{stopping ? 'Stopping…' : 'Stop'}
        </Button>
      )}
      {storageError && <p className="basis-full text-warning" role="alert">{active.error_message}</p>}
    </div>
  )
}

function ChecksAndShip({ detail, project }: { detail: ThreadDetail; project?: Project }) {
  const { snapshot, submit, locked, moved, sync } = useControls()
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
          <h3><ListChecks size={15}/> Checks</h3>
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
                      <Play size={11}/> Run
                    </Button>
                  ) : (
                    <Button
                      size="xs"
                      variant="outline"
                      disabled={locked || !project}
                      onClick={() => submit(async () => {
                        await api.approveProjectCommand(project!.project_id, commandText)
                        await api.startCheck(thread.thread_id, chk.name, latestRevision)
                      })}
                    >
                      <ShieldCheck size={12}/> Approve &amp; run
                    </Button>
                  )}
                </div>
              )
            })}
          </div>
        )}

        {!checks.length ? (
          <p className="text-xs text-muted-foreground">
            Run checks on demand to verify changes before shipping.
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
            <h3><GitBranch size={15}/> Ship</h3>
            {!moved && (
              <Button
                size="xs"
                variant="ghost"
                disabled={locked || !actions?.includes('sync_base')}
                onClick={sync}
                title={'Rebase worktree onto ' + targetBranch}
              >
                <RefreshCw size={12}/> Sync base
              </Button>
            )}
          </div>

          {moved && (
            <div className="ah-warning rounded-lg flex items-center gap-2 text-xs">
              <TriangleAlert size={14} className="shrink-0"/>
              <span className="flex-1">{targetBranch} has moved. Sync base before applying.</span>
              <Button size="xs" disabled={locked || !actions?.includes('sync_base')} onClick={sync}>Sync</Button>
            </div>
          )}

          {pendingDelivery && pendingDelivery.state !== 'planned' && (
            <div className="ah-warning rounded-lg grid gap-2 text-xs">
              <p>Delivery state is unconfirmed. Verify status before retrying.</p>
              <Button size="xs" disabled={locked || !actions?.includes('probe_delivery')}
                onClick={() => submit(() => api.probeDelivery(pendingDelivery.delivery_id))}>
                Verify status
              </Button>
            </div>
          )}

          {latestCommitted && (
            <div className="flex items-center gap-2 rounded-lg border px-3 py-2 text-xs">
              <CheckCircle2 size={14} className="text-success shrink-0"/>
              <span className="truncate">
                Last shipped via <strong>{latestCommitted.mode === 'branch' ? 'branch' : targetBranch}</strong>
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
              <GitBranch size={13}/> Create branch
            </Button>

            <Dialog>
              <DialogTrigger asChild>
                <Button variant="secondary" size="sm" className="w-full justify-center" disabled={!canDeliver}>
                  Apply to {targetBranch}
                </Button>
              </DialogTrigger>
              <DialogContent className="ah-dialog">
                <DialogTitle>Apply changes to {targetBranch}?</DialogTitle>
                <DialogDescription className="mt-2 text-sm text-muted-foreground">
                  This updates <code>{targetBranch}</code> directly with the current worktree state. Your repository must be clean on that branch.
                </DialogDescription>
                <div className="mt-5 flex justify-end gap-2">
                  <DialogClose asChild><Button variant="ghost">Cancel</Button></DialogClose>
                  <DialogClose asChild>
                    <Button variant="default" onClick={() => void submit(() => api.deliver(thread.thread_id, 'local_apply'))}>
                      Apply to {targetBranch}
                    </Button>
                  </DialogClose>
                </div>
              </DialogContent>
            </Dialog>
          </div>

          <p className="text-xs text-subtle-foreground">
            Branch target: <code>{branchName}</code>
          </p>
        </section>
      )}
    </div>
  )
}

export function Review({
  detail,
  project,
  seq,
  tab,
  onTab,
}: {
  detail: ThreadDetail
  project?: Project
  seq?: number
  tab: string
  onTab: (value: string) => void
}) {
  const supportsDiff = !!project && (project.vcs.kind === 'git' || project.vcs.kind === 'multi_repo')
  const hasProjectChecks = (project?.config?.checks?.length ?? 0) > 0
  const showChecks = supportsDiff || hasProjectChecks
  const isWorktree = detail.thread.env_mode === 'worktree'
  const activeTab = !supportsDiff && tab === 'diff' ? 'files' : tab

  return (
    <section aria-label="Workspace inspector" className="review-pane">
      <Tabs value={activeTab} onValueChange={onTab} className="flex flex-col min-h-0 h-full">
        <header className="review-header">
          <TabsList aria-label="Inspector tabs" className="review-tabs">
            {supportsDiff && <TabsTrigger value="diff"><FileDiff size={14}/> Changes</TabsTrigger>}
            <TabsTrigger value="files"><FolderOpen size={14}/> Files</TabsTrigger>
            {showChecks && <TabsTrigger value="checks"><ListChecks size={14}/> {isWorktree ? 'Checks & Ship' : 'Checks'}</TabsTrigger>}
          </TabsList>
        </header>
        {supportsDiff && (
          <TabsContent value="diff" forceMount hidden={activeTab !== 'diff'} className="review-panel">
            <Diff thread={detail.thread} project={project} seq={seq}/>
          </TabsContent>
        )}
        <TabsContent value="files" forceMount hidden={activeTab !== 'files'} className="review-panel">
          <FilesPane thread={detail.thread} seq={seq}/>
        </TabsContent>
        {showChecks && (
          <TabsContent value="checks" forceMount hidden={activeTab !== 'checks'} className="review-panel">
            <ChecksAndShip detail={detail} project={project}/>
          </TabsContent>
        )}
      </Tabs>
    </section>
  )
}
