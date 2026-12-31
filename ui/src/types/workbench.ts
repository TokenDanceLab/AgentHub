import type { Harness, Project, ThreadDetail } from '@/lib/api'

export type DeltaEnvelope = {
  run: string
  text: string
  seq?: number
  eventType?: string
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
  defaultHarnessId: string
  online: boolean
  desktop: boolean
  liveDelta: DeltaEnvelope | null
  onChanged: () => void
  onError: (error: unknown) => void
  changes?: LiveDiffSummary
  onReview?: () => void
  onOpenDirectory?: (path: string) => void
  onOpenTerminal?: (path: string) => void
}
