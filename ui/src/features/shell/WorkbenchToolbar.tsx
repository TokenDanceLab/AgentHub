import type { ReactNode } from 'react'
import {
  Folder, FolderGit2, FolderOpen, Folders, GitBranch, Minus, PanelRight, Search,
  Sparkles, Square, Terminal, X,
} from 'lucide-react'
import { Button } from '@/components/ui'
import { useI18n } from '@/i18n'
import type { Project, ThreadDetail } from '@/lib/api'
import { desktopWindow } from '@/lib/host'
import { projectName } from '@/features/projects/ProjectsRail'
import type { LiveDiffSummary } from '@/types/workbench'

export function WorkbenchToolbar({
  railToggle,
  onSearch,
  settingsOpen,
  activeProject,
  detail,
  demo,
  desktop,
  canExitDemo,
  locked,
  workspacePath,
  supportsDiff,
  reviewVisible,
  changes,
  onLeaveDemo,
  onOpenDirectory,
  onOpenTerminal,
  onToggleReview,
}: {
  railToggle: ReactNode
  onSearch: () => void
  settingsOpen: boolean
  activeProject?: Project
  detail?: ThreadDetail
  demo: boolean
  desktop: boolean
  canExitDemo: boolean
  locked: boolean
  workspacePath: string
  supportsDiff: boolean
  reviewVisible: boolean
  changes?: LiveDiffSummary
  onLeaveDemo: () => void
  onOpenDirectory: (path: string) => void
  onOpenTerminal: (path: string) => void
  onToggleReview: () => void
}) {
  const { t } = useI18n()
  const CrumbIcon = activeProject?.is_scratch
    ? Sparkles
    : activeProject?.vcs.kind === 'git'
      ? FolderGit2
      : activeProject?.vcs.kind === 'multi_repo'
        ? Folders
        : Folder

  return (
    <header className="ah-toolbar app-drag">
      <div className="compact-nav">
        {railToggle}
        <Button size="icon-xs" variant="ghost" aria-label={t('nav.search')} onClick={onSearch}>
          <Search size={15}/>
        </Button>
      </div>

      {!settingsOpen && activeProject && (
        <div className="work-crumb" title={activeProject.workspace_root}>
          <CrumbIcon size={14}/>
          <span className="truncate">{projectName(activeProject)}</span>
          <span className="crumb-sep">/</span>
        </div>
      )}

      <h1 className="truncate">
        {settingsOpen ? t('nav.settings') : detail ? detail.thread.title : activeProject ? t('nav.newThread') : 'AgentHub'}
      </h1>

      {!settingsOpen && detail?.thread.env_mode === 'worktree' && detail.thread.target_branch && (
        <span className="branch-pill" title={detail.thread.branch_name || detail.thread.target_branch}>
          <GitBranch size={11}/>
          <span>{detail.thread.target_branch}</span>
        </span>
      )}

      {demo && <span className="demo-tag">{t('nav.demo')}</span>}
      {desktop && canExitDemo && (
        <Button size="xs" variant="ghost" className="app-no-drag" disabled={locked} onClick={onLeaveDemo}>
          {t('nav.exitDemo')}
        </Button>
      )}

      <div className="flex-1"/>

      {!settingsOpen && desktop && workspacePath && (
        <div className="toolbar-actions app-no-drag">
          <Button size="icon-xs" variant="ghost" title={t('nav.openFolder')} aria-label={t('nav.openFolder')}
            onClick={() => onOpenDirectory(workspacePath)}>
            <FolderOpen size={14}/>
          </Button>
          <Button size="icon-xs" variant="ghost" title={t('nav.openTerminal')} aria-label={t('nav.openTerminal')}
            onClick={() => onOpenTerminal(workspacePath)}>
            <Terminal size={14}/>
          </Button>
        </div>
      )}

      {!settingsOpen && detail && (
        <button
          type="button"
          aria-pressed={reviewVisible}
          aria-label={supportsDiff ? 'Toggle changes inspector' : 'Toggle files inspector'}
          aria-controls="changes"
          className="changes-toggle"
          onClick={onToggleReview}
        >
          <PanelRight size={14}/>
          <span>{supportsDiff ? t('nav.changes') : t('nav.files')}</span>
          {supportsDiff && !!changes?.files && (
            <span className="diff-pill-counts">
              <span className="text-diff-add-text">+{changes.additions}</span>
              <span className="text-diff-del-text">−{changes.deletions}</span>
            </span>
          )}
        </button>
      )}

      {desktop && (
        <div className="ah-window app-no-drag">
          <Button size="icon-xs" variant="ghost" aria-label="Minimize" onClick={desktopWindow.minimize}>
            <Minus size={14}/>
          </Button>
          <Button size="icon-xs" variant="ghost" aria-label="Maximize" onClick={desktopWindow.toggleMaximize}>
            <Square size={11}/>
          </Button>
          <Button size="icon-xs" variant="ghost" aria-label="Close window" onClick={desktopWindow.close}>
            <X size={14}/>
          </Button>
        </div>
      )}
    </header>
  )
}
