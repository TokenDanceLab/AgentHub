import type { Detail, Harness, Interaction, InteractionDecision } from '@/lib/api'

export type ThemeMode = 'dark' | 'light'

export type DeltaEnvelope = {
  run: string
  text: string
  seq?: number
  eventType?: string
  id: number
}

/**
 * Frozen contract between W3 (AI Elements Execution & Approval Pane)
 * and W4 (App Shell, WorkRail & Review/Delivery Inspector).
 */
export type ExecutionPaneProps = {
  detail: Detail | null
  harnesses: Harness[]
  defaultHarnessId: string
  online: boolean
  liveDelta: DeltaEnvelope | null
  onChanged: () => void
  onError: (error: unknown) => void
  onOpenNewWork?: () => void
  onDecideInteraction?: (
    item: Interaction,
    decision: InteractionDecision,
    answer?: string,
  ) => Promise<void>
}
