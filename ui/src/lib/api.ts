// Default active-environment client facade.
// Wire types live in @/types/protocol; instantiable multi-environment client lives in @/runtime/client.
import { ApiError, createEngineClient, type EngineClient, type TransportConfig } from '@/runtime/client'

export * from '@/types/protocol'
export { ApiError, createEngineClient, type EngineClient, type TransportConfig }

let transport: TransportConfig = { baseURL: '', bearerToken: null }

export function configureTransport(next: TransportConfig) {
  transport = { baseURL: next.baseURL.replace(/\/$/, ''), bearerToken: next.bearerToken }
}

export function getTransport(): Readonly<TransportConfig> {
  return transport
}

export const api: EngineClient = createEngineClient(getTransport)
