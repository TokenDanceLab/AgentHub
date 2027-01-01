import type { ReactNode } from 'react'
import { FileDiff, FolderOpen, LayoutList } from 'lucide-react'
import type { MessageKey } from '@/i18n'
import type { Harness, Project, ThreadDetail } from '@/lib/api'
import { FilesPane } from '../files/FilesPane'
import { Diff } from './Diff'
import { OverviewPane } from './OverviewPane'

export type TranslateFn = (key: MessageKey, vars?: Record<string, string | number>) => string

export type InspectorTabContext = {
  detail: ThreadDetail
  project?: Project
  harnesses?: Harness[]
  seq?: number
  supportsDiff: boolean
  hasProjectChecks: boolean
  isWorktree: boolean
  requestedFilePath?: string
  onPreviewFile?: (path: string) => void
  onDuplicateThread?: () => void
  openChecks?: boolean
  onTab?: (value: string) => void
}

export type InspectorTabDefinition = {
  id: string
  order: number
  label: (ctx: InspectorTabContext, t: TranslateFn) => string
  icon: ReactNode
  isVisible: (ctx: InspectorTabContext) => boolean
  render: (ctx: InspectorTabContext) => ReactNode
}

const registry = new Map<string, InspectorTabDefinition>()

export function registerInspectorTab(def: InspectorTabDefinition): () => void {
  registry.set(def.id, def)
  return () => {
    if (registry.get(def.id) === def) registry.delete(def.id)
  }
}

export function listInspectorTabs(ctx: InspectorTabContext): InspectorTabDefinition[] {
  return Array.from(registry.values())
    .filter(tab => tab.isVisible(ctx))
    .sort((a, b) => a.order - b.order)
}

registerInspectorTab({
  id: 'diff',
  order: 10,
  label: (_ctx, t) => t('nav.changes'),
  icon: <FileDiff size={14}/>,
  isVisible: ctx => ctx.supportsDiff,
  render: ctx => (
    <Diff
      detail={ctx.detail}
      project={ctx.project}
      seq={ctx.seq}
      onPreviewFile={ctx.onPreviewFile}
      openChecks={ctx.openChecks}
      onTab={ctx.onTab}
    />
  ),
})

registerInspectorTab({
  id: 'files',
  order: 20,
  label: (_ctx, t) => t('nav.files'),
  icon: <FolderOpen size={14}/>,
  isVisible: () => true,
  render: ctx => <FilesPane thread={ctx.detail.thread} project={ctx.project} seq={ctx.seq} requestedPath={ctx.requestedFilePath}/>,
})

registerInspectorTab({
  id: 'overview',
  order: 30,
  label: (_ctx, t) => t('nav.overview'),
  icon: <LayoutList size={14}/>,
  isVisible: () => true,
  render: ctx => (
    <OverviewPane
      detail={ctx.detail}
      project={ctx.project}
      harnesses={ctx.harnesses}
      onDuplicateThread={ctx.onDuplicateThread}
    />
  ),
})
