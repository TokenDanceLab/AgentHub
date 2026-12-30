import type { Detail, Harness } from '@/lib/api'

export type DeltaEnvelope = {
  run: string
  text: string
  seq?: number
  eventType?: string
  id: number
}

export type ExecutionPaneProps = {
  detail: Detail
  harnesses: Harness[]
  defaultHarnessId: string
  online: boolean
  liveDelta: DeltaEnvelope | null
  onChanged: () => void
  onError: (error: unknown) => void
  changes?: { files: number; additions: number; deletions: number }
  onReview?: () => void
}
