// Health polling hook. Periodically checks Edge availability.

import { useState, useEffect, useCallback, useRef } from 'react';
import { fetchHealth } from '@/api/edgeClient';
import { onHostEvent } from '@/host/desktopHost';
import type { HealthResponse } from '@shared/types';
import { HEALTH_POLL_MS } from '@/config';

interface HealthState {
  online: boolean;
  checking: boolean;
  health: HealthResponse | null;
  lastError: string | null;
  refetch: () => Promise<boolean>;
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

  const poll = useCallback(async (): Promise<boolean> => {
    if (!enabled) return false;
    const requestId = ++requestSeqRef.current;
    try {
      const h = await fetchHealth();
      if (!mountedRef.current || requestId !== requestSeqRef.current) return false;
      setHealth(h);
      setOnline(true);
      setChecking(false);
      setLastError(null);
      return true;
    } catch (error) {
      if (!mountedRef.current || requestId !== requestSeqRef.current) return false;
      setOnline(false);
      setChecking(false);
      setHealth(null);
      setLastError(error instanceof Error ? error.message : 'Local Edge health check failed');
      return false;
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

    const unlistenHealth = onHostEvent<{
      online: boolean;
      version: string | null;
      edge_id: string | null;
    }>('edge-health', (payload) => {
      if (!mountedRef.current) return;
      requestSeqRef.current += 1;
      setChecking(false);
      setOnline(payload.online);
      if (payload.online) {
        setHealth({
          status: 'ok',
          version: payload.version ?? '',
          edgeId: payload.edge_id ?? '',
        });
        setLastError(null);
      } else {
        setHealth(null);
        setLastError((current) => current ?? 'Local Edge health check failed');
      }
    });
    const unlistenStartError = onHostEvent<string>('edge-start-error', (message) => {
      if (!mountedRef.current) return;
      requestSeqRef.current += 1;
      setChecking(false);
      setOnline(false);
      setHealth(null);
      setLastError(message.trim() || 'Local Edge failed to start');
    });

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
  }, [poll, enabled]);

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
