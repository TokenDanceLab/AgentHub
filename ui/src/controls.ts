import { createContext, useContext } from 'react'
import type { Detail } from './api'

export function agentRun(detail: Detail) {
  const agents = detail.runs?.filter(run => run.kind === 'agent')
  return agents?.find(run => run.resource_state !== 'quiescent') ?? agents?.at(-1)
}

type Controls = {
  locked: (key: string) => boolean
  submit: (key: string, command: () => Promise<unknown>) => Promise<boolean>
  report: (error: unknown) => void
  moved: boolean
  online: boolean
  refresh: () => Promise<void>
}
export const ControlsContext = createContext<Controls | null>(null)
export const useControls = () => useContext(ControlsContext)!
