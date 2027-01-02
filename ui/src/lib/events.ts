import { createConnectionSupervisor, type StreamHandlers, type TransportHealth } from '@/runtime/connection'
import type { RefreshHint, StreamChangeEvent, StreamDeltaEvent, StreamResetEvent } from '@/types/protocol'
import { api, getTransport } from './api'

export type { RefreshHint, StreamChangeEvent, StreamDeltaEvent, StreamHandlers, StreamResetEvent, TransportHealth }

export type SubscribeOptions = {
  getInitialSeq?: () => number
}

export function subscribe(handlers: StreamHandlers, options?: SubscribeOptions) {
  return createConnectionSupervisor({
    getConfig: getTransport,
    getInitialSeq: options?.getInitialSeq,
    probeHealth: async (signal) => {
      try {
        const res = await api.health(signal)
        return res.ok ? res : false
      } catch {
        return false
      }
    },
    handlers,
  })
}
