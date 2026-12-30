// Health polling hook. Periodically checks Edge availability.

import { useState, useEffect, useCallback, useRef } from 'react';
import { fetchHealth } from '@/api/edgeClient';
import { onHostEvent } from '@/host/desktopHost';
import type { HealthResponse } from '@shared/types';
import { HEALTH_POLL_MS, isEmbeddedLocalEdgeTarget } from '@/config';

export type HealthProbeResult = 'online' | 'offline' | 'stale';

interface HealthState {
  online: boolean;
  checking: boolean;
  health: HealthResponse | null;
  lastError: string | null;
  refetch: () => Promise<HealthProbeResult>;
}

interface UseHealthOptions {
  enabled?: boolean;
}

export function useHealth(options: UseHealthOptions = {}): HealthState {
  const enabled = options.enabled ?? true;
  const [online, setOnline] = useState(false);
  const [checking, setChecking] = useState(enabled);
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [lastError, setLastError] = useState<string | null>(null);
  const mountedRef = useRef(true);
  const requestSeqRef = useRef(0);
  const watchHostEvents = isEmbeddedLocalEdgeTarget();

  const poll = useCallback(async (): Promise<HealthProbeResult> => {
    if (!enabled) return 'stale';
    const requestId = ++requestSeqRef.current;
    try {
      const h = await fetchHealth();
      if (!mountedRef.current || requestId !== requestSeqRef.current) return 'stale';
      setHealth(h);
      setOnline(true);
      setChecking(false);
      setLastError(null);
      return 'online';
    } catch (error) {
      if (!mountedRef.current || requestId !== requestSeqRef.current) return 'stale';
      setOnline(false);
      setChecking(false);
      setHealth(null);
      setLastError(error instanceof Error ? error.message : 'Local Edge health check failed');
      return 'offline';
    }
  }, [enabled]);

  useEffect(() => {
    mountedRef.current = true;
    if (!enabled) {
      // State reset for the disabled branch happens via the render-time
      // adjustment below; the effect only manages polling lifecycle.
      return () => {
        mountedRef.current = false;
        requestSeqRef.current += 1;
      };
    }

    // Host notifications identify only the embedded daemon. For that target
    // they are a recheck signal; custom ?edge_url/localStorage/env targets
    // ignore them and rely on their own HTTP polling and manual retry.
    const recheckEmbeddedTarget = () => {
      if (!mountedRef.current) return;
      void poll();
    };
    const unlistenHealth = watchHostEvents
      ? onHostEvent('edge-health', recheckEmbeddedTarget)
      : () => {};
    const unlistenStartError = watchHostEvents
      ? onHostEvent('edge-start-error', recheckEmbeddedTarget)
      : () => {};

    let interval = setInterval(poll, HEALTH_POLL_MS);
    queueMicrotask(() => {
      void poll();
    });

    const onVisibility = () => {
      if (document.hidden) {
        clearInterval(interval);
      } else {
        clearInterval(interval);
        queueMicrotask(() => {
          void poll();
        });
        interval = setInterval(poll, HEALTH_POLL_MS);
      }
    };

    document.addEventListener('visibilitychange', onVisibility);

    return () => {
      mountedRef.current = false;
      requestSeqRef.current += 1;
      unlistenHealth();
      unlistenStartError();
      clearInterval(interval);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [poll, enabled, watchHostEvents]);

  // Adjust state during render when the enabled flag flips (sanctioned
  // "adjusting state when a prop changes" pattern) so a stale online/health
  // result cannot linger after polling is disabled.
  const [prevEnabled, setPrevEnabled] = useState(enabled);
  if (prevEnabled !== enabled) {
    setPrevEnabled(enabled);
    if (!enabled) {
      setOnline(false);
      setChecking(false);
      setHealth(null);
      setLastError(null);
    } else {
      setChecking(true);
    }
  }

  return { online, checking, health, lastError, refetch: poll };
}
