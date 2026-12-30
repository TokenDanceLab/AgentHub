import type { ExecutionPaneProps } from '@/types/workbench'

// W0 contract stub; replaced exclusively by W3 (ah-m25-ai-elements).
export function ExecutionPane({ detail }: ExecutionPaneProps) {
  return (
    <section aria-label="Agent Execution" className="flex h-full flex-col items-center justify-center p-6 text-xs text-muted-foreground">
      {detail ? `Work: ${detail.work.title}` : 'Select or create a work item to begin.'}
    </section>
  )
}
