import { useId, useState } from 'react'
import {
  Check, CheckCircle2, ChevronDown, ChevronRight, Circle, Copy, FileDiff, Fingerprint, GitBranch,
  History, ListChecks, Play, RefreshCw, Square, TriangleAlert,
} from 'lucide-react'
import {
  Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle, DialogTrigger,
  Input, Tabs, TabsContent, TabsList, TabsTrigger,
} from '@/components/ui'
import { api, type Check as CheckResult, type Detail, type Mode, type Revision, type Run } from '@/lib/api'
import { useControls } from '../shell/controls'
import { Diff } from './Diff'
import './review.css'

function evidence(raw: string) {
  try {
    const value = JSON.parse(raw)
    return typeof value?.summary === 'string' ? value.summary || 'No output.' : JSON.stringify(value, null, 2)
  } catch { return raw }
}

function Gate({ ok, label }: { ok: boolean; label: string }) {
  return <li className="flex items-center gap-2">
    {ok ? <CheckCircle2 size={15} className="text-success" aria-label="Passed"/> :
      <Circle size={15} className="text-subtle-foreground" aria-label="Pending"/>}
    {label}
  </li>
}

export function canRun(detail: Detail, revision: Revision, name: string) {
  return revision.work_id === detail.work.work_id && detail.allowed_actions?.includes('start_check') &&
    !detail.checks?.some(c => c.revision_id === revision.revision_id && !c.stale &&
      c.check_name === name && ['queued', 'running'].includes(c.status))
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
    // Cancellation is asynchronous. Keep Stop disabled until the engine updates this run.
    const accepted = await submit(() => api.cancel(runId))
    if (!accepted) setRequested(false)
  }

  return <div className="review-check flex flex-wrap items-start gap-1.5">
    <details className="min-w-0 flex-1">
      <summary><ChevronRight size={14}/><code className="mr-auto">{check.check_name}</code>
        <span className={check.status === 'passed' ? 'text-diff-add-text' : check.status === 'failed' ? 'text-diff-del-text' : 'text-warning'}>{check.status}</span>
        {stale && <span className="text-warning">· stale</span>}
      </summary>
      <pre className="ah-log">{evidence(check.evidence_json)}</pre>
    </details>
    {runId && <Button size="sm" variant="outline" aria-label={'Stop ' + check.check_name}
      disabled={locked || stopping} onClick={stop}>
      <Square size={11} fill="currentColor"/>{stopping ? 'Stopping…' : 'Stop'}
    </Button>}
    {storageError && <p className="basis-full text-warning" role="alert">{active.error_message}</p>}
    <span role="status" className="sr-only">{check.check_name} {stopping ? 'stopping' : check.status}</span>
  </div>
}

function Deliver({ revision, target, approval }: {
  revision: Revision; target: string; approval?: { mode: Mode; decisionId: string }
}) {
  const { submit, notice } = useControls()
  if (!approval) return <Button variant="default" disabled>Deliver</Button>
  const { mode, decisionId } = approval
  const deliver = () => submit(() => api.deliver(revision, mode, decisionId))
  if (mode === 'branch') return <Button variant="default" onClick={deliver}>Deliver</Button>
  return <Dialog key={decisionId}>
    <DialogTrigger asChild><Button variant="default">Deliver</Button></DialogTrigger>
    <DialogContent className="w-[94vw] max-h-[90dvh] overflow-auto">
      <DialogTitle className="pr-6 break-all">Apply to {target}?</DialogTitle>
      <DialogDescription className="my-4">Local Apply updates the target branch directly with V{revision.seq}. Review your local changes first.</DialogDescription>
      <dl className="grid gap-1 mb-4 text-xs">
        <dt className="text-muted-foreground">Target base commit</dt>
        <dd className="mb-2 break-all"><code>{revision.base_commit}</code></dd>
        <dt className="text-muted-foreground">Revision fingerprint (AHG1)</dt>
        <dd className="break-all"><code>{revision.content_digest}</code></dd>
      </dl>
      {notice && <p role="alert">{notice}</p>}
      <div className="flex flex-wrap justify-end gap-2"><DialogClose asChild><Button>Cancel</Button></DialogClose>
        <Button variant="destructive" onClick={deliver}>Confirm Local Apply</Button></div>
    </DialogContent>
  </Dialog>
}

function Checks({ detail, revision, current }: { detail: Detail; revision: Revision; current: boolean }) {
  const { snapshot, submit, locked, moved, stale, sync } = useControls()
  const { work, allowed_actions: actions, deliveries } = detail
  const [draftMode, setDraftMode] = useState<Mode>('branch')
  const [comment, setComment] = useState('')
  const pending = deliveries?.find(d => d.state === 'uncertain' || d.state === 'planned' || d.state === 'committing')
  const here = deliveries?.filter(d => d.revision_id === revision.revision_id)
  const ready = current && !stale && !pending && !here?.some(d => d.state === 'committed')
  const checks = detail.checks?.filter(c => c.revision_id === revision.revision_id) ?? []
  const templates = snapshot?.check_templates ?? []
  const review = ready && detail.review?.revision_id === revision.revision_id ? detail.review : undefined
  const reruns = review?.rerun_checks ?? []
  const otherChecks = templates.filter(name => !reruns.includes(name))
  const passed = review?.checks_passed === true && !reruns.length
  const decision = detail.decisions?.find(d => d.stale === false && d.verdict === 'accept' &&
    d.revision_id === revision.revision_id && d.content_digest === revision.content_digest)
  const approval = decision?.decision_id && decision.target_digest &&
    (review?.approved_mode === 'branch' || review?.approved_mode === 'local_apply')
    ? { mode: review.approved_mode, decisionId: decision.decision_id } : undefined
  const modeLocked = !!decision || review?.approved_mode !== undefined || revision.state === 'approved'
  const mode = modeLocked ? approval?.mode : draftMode
  const targetKnown = revision.work_id === work.work_id && !!work.target_branch?.trim() &&
    !!work.base_commit && revision.base_commit === work.base_commit && !!revision.content_digest
  const target = mode === 'branch' ? 'agenthub/' + work.work_id : work.target_branch
  const clear = targetKnown && !moved && !detail.blockers?.length
  const enabled = !locked && passed && clear

  function checkButton(name: string) {
    const retry = checks.some(c => c.check_name === name && !c.stale && c.content_digest === revision.content_digest &&
      (c.status === 'cancelled' || c.status === 'failed'))
    return <Button key={name} size="sm" variant="outline" className="h-auto min-h-7 whitespace-normal"
      disabled={locked || !ready || !canRun(detail, revision, name)}
      onClick={() => submit(() => api.check(revision, name))}>
      <Play size={13}/>{reruns.includes(name) ? 'Rerun' : retry ? 'Retry' : 'Run'} {name}
    </Button>
  }

  function checkRow(check: CheckResult) {
    const outdated = check.stale || check.content_digest !== revision.content_digest || revision.state === 'stale' || (current && stale)
    // The engine reserves cancel_run for agent writers. Each check links to its own run.
    const active = review && !outdated && revision.state !== 'delivered' && revision.work_id === work.work_id &&
      check.status === 'running' && check.run_id ? detail.runs?.find(run =>
        run.run_id === check.run_id && run.work_id === work.work_id && run.kind === 'check' &&
        run.harness_id === 'check:' + check.check_name && run.state === 'running' && run.resource_state === 'active') : undefined
    return <CheckRow key={check.check_id} check={check} stale={outdated} active={active}/>
  }

  return <div className="review-checks">
    <section>
      <div className="review-section-title">
        <h3><ListChecks size={16}/>Checks</h3>
        {current && otherChecks.map(checkButton)}
      </div>
      {reruns.length > 0 && <div className="ah-warning">
        <p>These checks were interrupted. Rerun each one before approval or delivery.</p>
        <ul aria-label="Interrupted checks" className="flex gap-2 flex-wrap mt-2">
          {reruns.map(name => <li key={name}>{templates.includes(name) ? checkButton(name) :
            <span><code>{name}</code> · Template unavailable</span>}</li>)}
        </ul>
      </div>}
      {!checks.length && <p className="text-muted-foreground">{current ? 'No checks recorded.' : 'No historical checks in this snapshot.'}</p>}
      {checks.slice().reverse().map(checkRow)}
    </section>
    <section>
      <div className="review-section-title">
        <h3><GitBranch size={16}/>Delivery</h3>
        {ready && !moved && <Button size="sm" variant="ghost" disabled={locked || !actions?.includes('sync_base')} onClick={sync}
          title="Rebase onto the target branch. Commit pending edits first."><RefreshCw size={14}/>Sync Base</Button>}
      </div>
      {here?.map(d => <div key={d.delivery_id}>
        <strong className={d.state === 'committed' ? 'text-success' : ''}>{d.state === 'committed' ? 'Delivered' : d.state} · {d.mode === 'branch' ? 'Branch' : 'Local Apply'}</strong>
        {d.error_code && <p>{d.error_code}</p>}
        <pre className="ah-log">{evidence(d.receipt_json || d.target_spec_json)}</pre>
      </div>)}
      {current && pending && pending.state !== 'planned' && <div className="ah-warning">
        <p>{pending.state === 'committing' ? 'Awaiting delivery confirmation.' : 'Delivery uncertain.'} Verify the target before continuing.</p>
        <code>{pending.delivery_id}</code>
        <pre className="ah-log">{evidence(pending.target_spec_json)}</pre>
        <Button disabled={locked || !actions?.includes('probe_delivery')}
          onClick={() => submit(() => api.probe(pending.delivery_id))}>Verify delivery status</Button>
      </div>}
      {current && pending?.state === 'planned' && <p>Delivery in progress…</p>}
      {ready && <>
        <ul className="grid gap-1.5" aria-label="Delivery requirements">
          <Gate ok={clear} label="No known worktree or target blockers"/>
          <Gate ok={passed} label="Current checks passed"/>
          <Gate ok={!!approval} label="Revision approved"/>
        </ul>
        {detail.blockers?.map(reason => <p className="text-warning" key={reason}>{reason}</p>)}
        {!review ? <p className="ah-warning">Review unavailable for this revision. Refresh to check again.</p> :
          (!targetKnown || (modeLocked && !approval)) && <p className="ah-warning">Cannot verify the delivery target for this revision.</p>}
        <div className="review-target">
          <label>Delivery mode
            <select className="ah-field disabled:appearance-none" value={mode ?? ''} disabled={locked || modeLocked}
              onChange={e => setDraftMode(e.target.value as Mode)}>
              {!mode && <option value="">Unavailable</option>}
              <option value="branch">Branch</option><option value="local_apply">Local Apply</option>
            </select>
          </label>
          {mode && targetKnown && <p>Target <code>{target}</code></p>}
        </div>
        <div className="flex items-center justify-end gap-2">
          {modeLocked ? <Deliver revision={revision} target={target}
            approval={enabled && actions?.includes('deliver') ? approval : undefined}/> : <>
            <Input className="min-w-0 flex-1 bg-transparent" aria-label="Approval comment" placeholder="Optional approval comment"
              value={comment} onChange={e => setComment(e.target.value)}/>
            <Button variant="default" disabled={!enabled || !actions?.includes('record_decision')}
              onClick={() => submit(() => api.approve(revision, draftMode, comment.trim()))}>Approve</Button>
          </>}
        </div>
      </>}
    </section>
  </div>
}

function RevisionFingerprint({ digest, id }: { digest: string; id: string }) {
  const { report } = useControls()
  const [copied, setCopied] = useState(false)
  async function copy() {
    try {
      await navigator.clipboard.writeText(digest)
      setCopied(true)
    } catch {
      setCopied(false)
      report(new Error('Clipboard unavailable. Copy failed. Check clipboard permissions.'))
    }
  }
  return <div id={id} className="review-fingerprint">
    <span>AHG1</span>
    <code>{digest}</code>
    <Button size="sm" variant="ghost" onClick={copy} title="Copy fingerprint" aria-live="polite">
      {copied ? <><Check size={14}/>Copied</> : <><Copy size={14}/>Copy</>}
    </Button>
  </div>
}

export function Review({ detail, tab, onTab }: { detail: Detail; tab: string; onTab: (value: string) => void }) {
  const { stale, moved, submit, locked, sync } = useControls()
  const [selection, setSelection] = useState('')
  const [showFingerprint, setShowFingerprint] = useState(false)
  const fingerprintId = useId()
  const versions = detail.revisions ?? []
  const latest = versions.at(-1)
  const revision = versions.find(r => r.revision_id === selection) ?? latest
  const current = revision === latest
  const versionKey = revision && revision.revision_id + '/' + revision.content_digest
  const waiting = detail.interactions?.some(item => item.state === 'pending')
  return <section aria-label="Review" className="review-pane">
    <Tabs value={tab} onValueChange={onTab} className="flex flex-col min-h-0 h-full">
      <header className="review-header">
        <TabsList aria-label="Review tools" className="review-tabs">
          <TabsTrigger value="diff"><FileDiff size={15}/>Diff</TabsTrigger>
          <TabsTrigger value="checks"><ListChecks size={15}/>Checks &amp; Delivery</TabsTrigger>
        </TabsList>
        {revision && <div className="review-version">
          <div className="relative min-w-0">
            <select aria-label="Revision" title={revision.content_digest}
              value={revision.revision_id} onChange={e => setSelection(e.target.value === latest?.revision_id ? '' : e.target.value)}>
              {versions.slice().reverse().map(r => <option key={r.revision_id} value={r.revision_id}>
                V{r.seq} · {r.state.replaceAll('_', ' ')}
              </option>)}
            </select>
            <ChevronDown size={13} className="pointer-events-none absolute right-1 top-1/2 -translate-y-1/2"/>
          </div>
          <Button size="icon" variant="ghost" title="Revision fingerprint (AHG1)" aria-label="Revision fingerprint"
            aria-controls={showFingerprint ? fingerprintId : undefined} aria-expanded={showFingerprint}
            onClick={() => setShowFingerprint(!showFingerprint)}><Fingerprint size={16}/></Button>
        </div>}
      </header>
      {!revision ? <>
        <TabsContent value="diff" forceMount hidden={tab !== 'diff'} className="review-empty">
          <FileDiff/>
          <h3>{waiting ? 'Waiting for your decision' : 'No revision yet'}</h3>
          {waiting ? 'Review the request in Run. Changes will appear here when the agent finishes.' : 'Capture a revision to review changes and run checks.'}
        </TabsContent>
        <TabsContent value="checks" forceMount hidden={tab !== 'checks'} className="review-empty">
          <ListChecks/>
          <h3>No checks yet</h3>
          Checks and delivery become available after the first revision.
        </TabsContent>
      </> : <>
        {showFingerprint && <RevisionFingerprint key={revision.content_digest} id={fingerprintId} digest={revision.content_digest}/>}
        {!current ? <p className="ah-warning review-notice"><History size={15}/>Historical revision · read only</p> : moved ?
          <div className="ah-warning review-notice"><TriangleAlert size={15}/>
            <p>Target moved. Commit pending edits before rebasing onto {detail.work.target_branch}.</p>
            <Button size="sm" disabled={locked || !detail.allowed_actions?.includes('sync_base')} onClick={sync}>Sync Base</Button></div>
          : stale && <div className="ah-warning review-notice"><TriangleAlert size={15}/>
            <p>Stale revision. Capture changes and run checks again.</p>
            <Button size="sm" disabled={locked || !detail.allowed_actions?.includes('capture_revision')}
              onClick={() => submit(() => api.capture(detail.work.work_id))}>Capture again</Button></div>}
        <TabsContent key={'diff/' + versionKey} value="diff" forceMount hidden={tab !== 'diff'} className="review-panel">
          <Diff revision={revision}/>
        </TabsContent>
        <TabsContent key={'checks/' + versionKey} value="checks" forceMount hidden={tab !== 'checks'} className="review-panel">
          <Checks detail={detail} revision={revision} current={current}/>
        </TabsContent>
      </>}
    </Tabs>
  </section>
}
