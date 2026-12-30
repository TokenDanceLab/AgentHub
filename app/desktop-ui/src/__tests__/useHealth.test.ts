import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { useHealth, type HealthProbeResult } from '../hooks/useHealth';
import { HEALTH_POLL_MS } from '../config';

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function okResponse(edgeId = 'local'): Response {
  return {
    ok: true,
    json: () => Promise.resolve({ status: 'ok', version: 'v1', edgeId }),
  } as Response;
}

function installHost(listeners: Map<string, (payload: unknown) => void>): void {
  Object.defineProperty(window, 'mygo', {
    configurable: true,
    value: {
      call: vi.fn(),
      on: vi.fn((name: string, listener: (payload: unknown) => void) => {
        listeners.set(name, listener);
        return () => listeners.delete(name);
      }),
      once: vi.fn(() => () => {}),
    },
  });
}

describe('useHealth', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    window.history.replaceState({}, '', '/');
    window.localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.useRealTimers();
    window.localStorage.clear();
    window.history.replaceState({}, '', '/');
    delete (window as Window & { mygo?: unknown }).mygo;
  });

  it('starts in the checking state before the first poll resolves', () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => new Promise(() => {}));

    const { result } = renderHook(() => useHealth());

    expect(result.current.online).toBe(false);
    expect(result.current.checking).toBe(true);
    expect(result.current.health).toBeNull();
  });

  it('does not poll when disabled and reports the ignored check as stale', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(okResponse());
    const { result } = renderHook(() => useHealth({ enabled: false }));

    let outcome: HealthProbeResult | undefined;
    await act(async () => {
      outcome = await result.current.refetch();
    });

    expect(outcome).toBe('stale');
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(result.current.online).toBe(false);
    expect(result.current.checking).toBe(false);
    expect(result.current.health).toBeNull();
  });

  it('reports online and offline only for the applied probe result', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(okResponse())
      .mockRejectedValueOnce(new Error('connection refused'));
    const { result } = renderHook(() => useHealth());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(result.current.online).toBe(true);
    expect(result.current.checking).toBe(false);

    let outcome: HealthProbeResult | undefined;
    await act(async () => {
      outcome = await result.current.refetch();
    });

    expect(outcome).toBe('offline');
    expect(fetchSpy).toHaveBeenCalledTimes(2);
    expect(result.current.online).toBe(false);
    expect(result.current.checking).toBe(false);
    expect(result.current.lastError).toBe('connection refused');
  });

  it('polls repeatedly', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(okResponse());
    renderHook(() => useHealth());

    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    const afterFirst = fetchSpy.mock.calls.length;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(HEALTH_POLL_MS);
    });

    expect(fetchSpy).toHaveBeenCalledTimes(afterFirst + 1);
  });

  it('returns stale for an older probe and ignores host payloads until a valid target recheck applies', async () => {
    const older = deferred<Response>();
    const healthRecheck = deferred<Response>();
    const startErrorRecheck = deferred<Response>();
    const fetchSpy = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(okResponse('initial'))
      .mockImplementationOnce(() => older.promise)
      .mockImplementationOnce(() => healthRecheck.promise)
      .mockImplementationOnce(() => startErrorRecheck.promise);
    const listeners = new Map<string, (payload: unknown) => void>();
    installHost(listeners);

    const { result, unmount } = renderHook(() => useHealth());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(result.current.health?.edgeId).toBe('initial');

    let olderPromise!: Promise<HealthProbeResult>;
    act(() => {
      olderPromise = result.current.refetch();
      listeners.get('edge-health')?.({ online: false, version: null, edge_id: null });
      listeners.get('edge-start-error')?.('embedded instance failed');
    });
    expect(fetchSpy).toHaveBeenCalledTimes(4);

    await act(async () => {
      startErrorRecheck.resolve(okResponse('latest-recheck'));
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(result.current.online).toBe(true);
    expect(result.current.health?.edgeId).toBe('latest-recheck');

    let olderOutcome: HealthProbeResult | undefined;
    await act(async () => {
      older.reject(new Error('late failure'));
      olderOutcome = await olderPromise;
      healthRecheck.reject(new Error('superseded failure'));
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(olderOutcome).toBe('stale');
    expect(result.current.online).toBe(true);
    expect(result.current.health?.edgeId).toBe('latest-recheck');
    expect(result.current.lastError).toBeNull();

    unmount();
    expect(listeners.has('edge-health')).toBe(false);
    expect(listeners.has('edge-start-error')).toBe(false);
  });

  it('ignores host notifications for a custom target and uses only HTTP checks', async () => {
    window.localStorage.setItem('agenthub_edge_url', 'http://127.0.0.1:4321');
    const listeners = new Map<string, (payload: unknown) => void>();
    installHost(listeners);
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(okResponse('custom-edge'));
    const { result } = renderHook(() => useHealth());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    expect(result.current.online).toBe(true);
    expect(result.current.health?.edgeId).toBe('custom-edge');

    act(() => {
      listeners.get('edge-health')?.({ online: false, version: null, edge_id: null });
      listeners.get('edge-start-error')?.('embedded instance failed');
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    expect(result.current.online).toBe(true);
    expect(result.current.health?.edgeId).toBe('custom-edge');
    expect(result.current.lastError).toBeNull();

    fetchSpy.mockRejectedValueOnce(new Error('custom target unreachable'));
    let outcome: HealthProbeResult | undefined;
    await act(async () => {
      outcome = await result.current.refetch();
    });
    expect(outcome).toBe('offline');
    expect(result.current.online).toBe(false);
    expect(result.current.lastError).toBe('custom target unreachable');
  });

  it('returns stale without state writes when an in-flight probe finishes after unmount', async () => {
    const inFlight = deferred<Response>();
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(okResponse())
      .mockImplementationOnce(() => inFlight.promise);
    const { result, unmount } = renderHook(() => useHealth());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    let pending!: Promise<HealthProbeResult>;
    act(() => {
      pending = result.current.refetch();
    });
    unmount();
    inFlight.resolve(okResponse('late'));

    await expect(pending).resolves.toBe('stale');
  });
});
