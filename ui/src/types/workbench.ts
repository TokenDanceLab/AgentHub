import type { FavoriteModel } from '@/components/ai-elements/ModelPicker'
import type { Harness, HarnessProbeResult, Project, RunItem, ThreadDetail } from '@/lib/api'

export type DeltaEnvelope = {
  run: string
  text: string
  seq?: number
  eventType?: string
  item?: RunItem
  id: number
}

export type LiveDiffSummary = {
  files: number
  additions: number
  deletions: number
}

export type ExecutionPaneProps = {
  detail: ThreadDetail
  project?: Project
  harnesses: Harness[]
  enabledHarnessIds?: string[]
  harnessInstalled?: Record<string, boolean>
  harnessStatus?: Record<string, HarnessProbeResult>
  probingHarnessId?: string
  favorites?: FavoriteModel[]
  defaultHarnessId: string
  online: boolean
  desktop: boolean
  liveDelta: DeltaEnvelope | null
  onChanged: () => void
  onError: (error: unknown) => void
  onToggleFavorite?: (harnessId: string, modelId: string, label?: string) => void
  onProbeHarness?: (harnessId: string) => void
  onManageAgents?: () => void
  onOpenSettings?: () => void
  onNewThread?: () => void
  onOpenChecks?: () => void
  onOpenFiles?: () => void
  onPreviewFile?: (path: string) => void
  changes?: LiveDiffSummary
  onReview?: () => void
  onOpenDirectory?: (path: string) => void
  onOpenTerminal?: (path: string) => void
}
