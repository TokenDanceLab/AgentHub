import { createConnectionSupervisor, type StreamHandlers, type TransportHealth } from '@/runtime/connection'
import type { StreamDeltaEvent } from '@/types/protocol'
import { api, getTransport } from './api'

export type { StreamDeltaEvent, StreamHandlers, TransportHealth }

export function subscribe(handlers: StreamHandlers) {
  return createConnectionSupervisor({
    getConfig: getTransport,
    probeHealth: async (signal) => {
      try {
        const res = await api.health(signal)
        return !!res.ok
      } catch {
        return false
      }
    },
    handlers,
  })
}
