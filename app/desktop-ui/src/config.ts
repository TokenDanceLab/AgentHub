// Centralized config — single source of truth for URLs and intervals.
// Change these when deploying or connecting to a different Edge / Hub.
//
// EDGE_URL and WS_URL can be overridden at runtime:
//   - VITE_DAEMON_URL env var (build-time)
//   - EDGE_URL query param (?edge_url=http://host:port) for port-forwarding
//   - localStorage key "agenthub_edge_url" (persisted across restarts)
// Priority: query param > localStorage > env var > default

import { version as packageVersion } from '../package.json';

const defaultEdgeHost = '127.0.0.1:3210';
const embeddedEdgeUrl = `http://${defaultEdgeHost}`;

function resolveEdgeUrl(): string {
  // 1. Query param (highest priority — for port-forwarding / temporary overrides)
  if (typeof window !== 'undefined') {
    const params = new URLSearchParams(window.location.search);
    const qp = params.get('edge_url');
    if (qp) return qp.replace(/\/+$/, '');
  }
  // 2. localStorage (persisted across restarts)
  try {
    if (typeof window !== 'undefined') {
      const stored = window.localStorage.getItem('agenthub_edge_url');
      if (stored) return stored.replace(/\/+$/, '');
    }
  } catch {
    /* localStorage unavailable */
  }
  // 3. Build-time env var
  const envUrl = import.meta.env.VITE_DAEMON_URL;
  if (envUrl) return envUrl.replace(/\/+$/, '');
  // 4. Default
  return `http://${defaultEdgeHost}`;
}

function resolveWsUrl(): string {
  // Derive WS URL from the resolved HTTP URL
  const edgeUrl = resolveEdgeUrl();
  try {
    const u = new URL(edgeUrl);
    u.protocol = u.protocol === 'https:' ? 'wss:' : 'ws:';
    u.pathname = '/v1/events';
    u.search = '';
    u.hash = '';
    return u.toString();
  } catch {
    return `ws://${defaultEdgeHost}/v1/events`;
  }
}

export function getEdgeBaseUrl(): string {
  return resolveEdgeUrl();
}

/** True when the resolved API target is the embedded Desktop daemon. */
export function isEmbeddedLocalEdgeTarget(): boolean {
  return isEmbeddedLocalEdgeUrl(resolveEdgeUrl());
}

export function isEmbeddedLocalEdgeUrl(value: string): boolean {
  try {
    return new URL(value).href === `${embeddedEdgeUrl}/`;
  } catch {
    return false;
  }
}

export function getEdgeWsUrl(): string {
  return resolveWsUrl();
}

export const EDGE_AUTH_TOKEN = import.meta.env.VITE_DAEMON_AUTH_TOKEN || '';

function envOrDev(key: string, devDefault: string): string {
  const val = (import.meta.env as Record<string, string | undefined>)[key];
  if (val) return val;
  return devDefault;
}

// Development defaults point at the local stack. Packaged builds must provide
// VITE_SERVER_URL / VITE_SERVER_WS_URL; the fallback is a fail-closed sentinel.
// Release builds must keep the packaged CSP and host proxy allowlist aligned
// with the same Hub origin.
export const HUB_URL = envOrDev(
  'VITE_SERVER_URL',
  import.meta.env.DEV ? 'http://127.0.0.1:8080' : 'https://hub.example.invalid',
);
export const HUB_WS_URL = envOrDev(
  'VITE_SERVER_WS_URL',
  import.meta.env.DEV ? 'ws://127.0.0.1:8080/client/ws' : 'wss://hub.example.invalid/client/ws',
);

export const HEALTH_POLL_MS = 30_000;
// Injected at build time from desktop/package.json by vite.config.ts; the
// package import keeps vitest, which does not run the Vite define pass, aligned.
declare const __APP_VERSION__: string | undefined;
export const APP_VERSION = typeof __APP_VERSION__ !== 'undefined' ? __APP_VERSION__ : packageVersion;
