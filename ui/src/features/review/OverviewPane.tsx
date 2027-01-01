import { useId, useState } from 'react'
import { ChevronRight, CopyPlus, Download, Folder, FolderGit2, Folders, GitBranch, Laptop, LayoutList, LoaderCircle } from 'lucide-react'
import { HarnessIcon, ModelIcon } from '@/components/HarnessIcon'
import { CopyButton } from '@/components/ai-elements/Message'
import { Button } from '@/components/ui'
import { useI18n } from '@/i18n'
import { api, type Harness, type Project, type ThreadDetail } from '@/lib/api'
import { formatEffortName, formatModelName } from '@/lib/modelFormat'
import './overview.css'

export function OverviewPane({
  detail,
  project,
  harnesses,
  onDuplicateThread,
}: {
  detail: ThreadDetail
  project?: Project
  harnesses?: Harness[]
  onDuplicateThread?: () => void
}) {
  const { t } = useI18n()
  const id = useId()
  const [exporting, setExporting] = useState(false)
  const [exportError, setExportError] = useState('')
  const { thread } = detail
  const agentRuns = detail.runs?.filter(run => run.kind === 'agent') ?? []
  const queued = detail.queue?.length ?? 0
  const latestRun = agentRuns.find(run => run.resource_state !== 'quiescent') ?? agentRuns.at(-1)
  const model = latestRun?.model || thread.model || ''
  const modelLabel = model ? formatModelName(model) : ''
  const harnessId = latestRun?.harness_id || ''
  const harness = harnessId ? harnesses?.find(item => item.id === harnessId) : undefined
  const harnessLabel = (harness?.display_name || harnessId).replace(/ \(ACP\)$/, '')
  const effort = latestRun?.reasoning_effort || thread.reasoning_effort || ''
  const effortLabel = effort && effort !== 'default' ? formatEffortName(effort) : ''
  const isWorktree = thread.env_mode === 'worktree'
  const targetBranch = thread.target_branch || project?.vcs.default_branch || ''
  const defaultBranch = project?.settings?.default_branch || project?.vcs.default_branch || ''
  const childRepos = project?.vcs.kind === 'multi_repo' ? (project.vcs.repositories ?? []) : []
  const autonomy = thread.runtime_mode || 'auto_edit'
  const sessionId = detail.active_session_ref?.trim()
    || agentRuns.toReversed().find(run => run.harness_session_ref?.trim())?.harness_session_ref?.trim()
    || ''

  async function exportMarkdown() {
    if (exporting) return
    setExporting(true)
    setExportError('')
    try {
      const markdown = await api.exportThread(thread.thread_id, 'md')
      const url = URL.createObjectURL(new Blob([markdown], { type: 'text/markdown;charset=utf-8' }))
      try {
        const link = document.createElement('a')
        link.href = url
        link.download = `${thread.thread_id.replace(/[^a-zA-Z0-9._-]+/g, '-') || 'thread'}.md`
        link.rel = 'noopener'
        document.body.appendChild(link)
        link.click()
        link.remove()
      } finally {
        URL.revokeObjectURL(url)
      }
    } catch {
      setExportError(t('overview.exportFailed'))
    } finally {
      setExporting(false)
    }
  }

  return (
    <div className="overview-pane">
      <section className="overview-card" aria-labelledby={`${id}-session`}>
        <header className="overview-card-header">
          <LayoutList size={13} aria-hidden/>
          <h3 id={`${id}-session`}>{t('overview.session')}</h3>
        </header>
        <dl className="overview-rows">
          <div className="overview-row">
            <dt>{t('overview.turns')}</dt>
            <dd className="overview-num">{agentRuns.length}</dd>
          </div>
          {queued > 0 && (
            <div className="overview-row">
              <dt>{t('overview.queued')}</dt>
              <dd className="overview-num overview-queued">{queued}</dd>
            </div>
          )}
          <div className="overview-row">
            <dt>{t('overview.agent')}</dt>
            <dd className="overview-agent">
              {modelLabel ? (
                <>
                  <ModelIcon modelId={model} modelName={modelLabel} harnessId={harness?.id ?? harnessId} size={15}/>
                  <span className="overview-agent-name" title={modelLabel}>{modelLabel}</span>
                  {effortLabel && <span className="overview-agent-effort">{effortLabel}</span>}
                </>
              ) : harnessLabel ? (
                <>
                  <HarnessIcon id={harness?.id ?? harnessId} size={15}/>
                  <span className="overview-agent-name" title={harnessLabel}>{harnessLabel}</span>
                  {effortLabel && <span className="overview-agent-effort">{effortLabel}</span>}
                </>
              ) : (
                <span className="overview-empty">—</span>
              )}
            </dd>
          </div>
          <div className="overview-row">
            <dt>{t('overview.autonomy')}</dt>
            <dd>{t(`composer.autonomy.${autonomy}`)}</dd>
          </div>
        </dl>
        <details className="overview-more">
          <summary>
            <ChevronRight size={13} aria-hidden/>
            {t('overview.moreInfo')}
          </summary>
          <dl className="overview-rows">
            <div className="overview-row">
              <dt>{t('overview.threadId')}</dt>
              <dd className="overview-id-row">
                <code className="overview-id" title={thread.thread_id}>{thread.thread_id}</code>
                <CopyButton value={thread.thread_id} label={t('overview.copyThreadId')} size="icon-xs"/>
              </dd>
            </div>
            {sessionId && (
              <div className="overview-row">
                <dt>{t('overview.sessionId')}</dt>
                <dd className="overview-id-row">
                  <code className="overview-id" title={sessionId}>{sessionId}</code>
                  <CopyButton value={sessionId} label={t('overview.copySessionId')} size="icon-xs"/>
                </dd>
              </div>
            )}
          </dl>
        </details>
        <div className="overview-actions">
          <Button type="button" size="xs" variant="secondary" disabled={exporting} onClick={() => void exportMarkdown()}>
            {exporting
              ? <LoaderCircle size={12} className="motion-safe:animate-spin" aria-hidden="true"/>
              : <Download size={12} aria-hidden="true"/>}
            {t('overview.exportMarkdown')}
          </Button>
          <Button type="button" size="xs" variant="ghost" disabled={!onDuplicateThread} onClick={() => onDuplicateThread?.()}>
            <CopyPlus size={12} aria-hidden="true"/>
            {t('overview.duplicateThread')}
          </Button>
        </div>
        {exportError && <p className="overview-action-error" role="alert">{exportError}</p>}
      </section>

      <section className="overview-card" aria-labelledby={`${id}-workspace`}>
        <header className="overview-card-header">
          <FolderGit2 size={13} aria-hidden/>
          <h3 id={`${id}-workspace`}>{t('overview.workspace')}</h3>
        </header>
        <dl className="overview-rows">
          <div className="overview-row">
            <dt>{t('overview.mode')}</dt>
            <dd className="overview-mode">
              {isWorktree ? <GitBranch size={13} aria-hidden/> : <Laptop size={13} aria-hidden/>}
              <span>{isWorktree ? t('thread.isolatedWorktree') : t('thread.localWorkspace')}</span>
              {isWorktree && targetBranch && (
                <span className="overview-pill" title={t('thread.baseBranch', { branch: targetBranch })}>
                  <GitBranch size={11} aria-hidden/>
                  <span className="overview-pill-text">{targetBranch}</span>
                </span>
              )}
            </dd>
          </div>
        </dl>
        <div className="overview-path-row">
          <code className="overview-path" title={thread.workspace_path}>{thread.workspace_path}</code>
          <CopyButton value={thread.workspace_path} label={t('thread.copyWorkspacePath')}/>
        </div>
        {project?.vcs.kind === 'git' && (
          <div className="overview-vcs">
            <GitBranch size={12} aria-hidden/>
            {defaultBranch
              ? <span className="overview-pill"><span className="overview-pill-text">{defaultBranch}</span></span>
              : <span className="overview-vcs-label">Git</span>}
          </div>
        )}
        {project?.vcs.kind === 'none' && (
          <div className="overview-vcs">
            <Folder size={12} aria-hidden/>
            <span className="overview-vcs-label">{t('settings.project.plainFolder')}</span>
          </div>
        )}
      </section>

      {childRepos.length > 0 && (
        <section className="overview-card" aria-labelledby={`${id}-repositories`}>
          <header className="overview-card-header">
            <Folders size={13} aria-hidden/>
            <h3 id={`${id}-repositories`}>{t('overview.repositories')}</h3>
            <span className="overview-card-count">{childRepos.length}</span>
          </header>
          <ul className="overview-repos">
            {childRepos.map(repo => (
              <li key={repo.rel_path} className="overview-repo">
                <span className="overview-repo-name" title={repo.rel_path}>{repo.name}</span>
                <span className="overview-repo-branch" title={repo.default_branch || repo.rel_path}>
                  <GitBranch size={11} aria-hidden/>
                  <span>{repo.default_branch || repo.rel_path}</span>
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}
