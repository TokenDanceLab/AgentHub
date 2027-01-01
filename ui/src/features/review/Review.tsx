import {
  Tabs, TabsContent, TabsList, TabsTrigger,
} from '@/components/ui'
import { useI18n } from '@/i18n'
import type { Harness, Project, ThreadDetail } from '@/lib/api'
import {
  listInspectorTabs, type InspectorTabContext,
} from './inspectorRegistry'
import './review.css'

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
  const openChecks = tab === 'checks' && supportsDiff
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
    openChecks,
    onTab,
  }
  const tabs = listInspectorTabs(ctx)
  const activeTab = tabs.some(item => item.id === tab)
    ? tab
    : openChecks
      ? 'diff'
      : (tabs[0]?.id ?? '')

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
