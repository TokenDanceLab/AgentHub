import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { renderHook, act } from '@testing-library/react';
import { useHealth } from '../hooks/useHealth';
import { HEALTH_POLL_MS } from '../config';

describe('useHealth', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.useRealTimers();
    delete (window as Window & { mygo?: unknown }).mygo;
  });

  it('starts in the checking state before the first poll resolves', () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(
      () => new Promise(() => {}), // never resolves
    );

    const { result } = renderHook(() => useHealth());
    expect(result.current.online).toBe(false);
    expect(result.current.checking).toBe(true);
    expect(result.current.health).toBeNull();
  });

  it('does not poll when disabled', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ status: 'ok', version: 'v1', edgeId: 'local' }),
    } as Response);

    const { result } = renderHook(() => useHealth({ enabled: false }));

    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
      result.current.refetch();
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(fetchSpy).not.toHaveBeenCalled();
    expect(result.current.online).toBe(false);
    expect(result.current.checking).toBe(false);
    expect(result.current.health).toBeNull();
  });

  it('transitions to online on successful health check', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ status: 'ok', version: 'v1', edgeId: 'local' }),
    } as Response);

    const { result } = renderHook(() => useHealth());

    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(result.current.online).toBe(true);
    expect(result.current.checking).toBe(false);
    expect(result.current.health?.status).toBe('ok');
  });

  it('polls repeatedly', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ status: 'ok', version: 'v1', edgeId: 'local' }),
    } as Response);

    renderHook(() => useHealth());

    // Let the initial poll + any immediate interval callback fire.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    const afterFirst = fetchSpy.mock.calls.length;

    // Advance by one poll interval.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(HEALTH_POLL_MS);
    });

    expect(fetchSpy).toHaveBeenCalledTimes(afterFirst + 1);
  });

  it('goes offline on failed health check', async () => {
    // Start online.
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ status: 'ok', version: 'v1', edgeId: 'local' }),
    } as Response);

    const { result } = renderHook(() => useHealth());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(result.current.online).toBe(true);

    // Now make it fail.
    fetchSpy.mockRejectedValue(new Error('connection refused'));

    await act(async () => {
      await vi.advanceTimersByTimeAsync(HEALTH_POLL_MS);
    });

    expect(result.current.online).toBe(false);
    expect(result.current.checking).toBe(false);
    expect(result.current.health).toBeNull();
    expect(result.current.lastError).toBe('connection refused');
  });

  it('returns the probe result from refetch so entry recovery can decide whether to retry', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch')
      .mockRejectedValueOnce(new Error('connection refused'))
      .mockResolvedValueOnce({
        ok: true,
        json: () => Promise.resolve({ status: 'ok', version: 'v1', edgeId: 'local' }),
      } as Response);

    const { result } = renderHook(() => useHealth());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(result.current.online).toBe(false);

    let recovered = true;
    await act(async () => {
      recovered = await result.current.refetch();
    });

    expect(recovered).toBe(true);
    expect(result.current.online).toBe(true);
    expect(fetchSpy).toHaveBeenCalledTimes(2);
  });

  it('surfaces host start failures and recovers from host health events', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => new Promise(() => {}));
    const listeners = new Map<string, (payload: unknown) => void>();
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

    const { result, unmount } = renderHook(() => useHealth());

    act(() => {
      listeners.get('edge-start-error')?.('Failed to start Edge Server: check the SQLite store and loopback port');
    });
    expect(result.current.online).toBe(false);
    expect(result.current.checking).toBe(false);
    expect(result.current.lastError).toContain('Failed to start Edge Server');

    act(() => {
      listeners.get('edge-health')?.({ online: true, version: '0.7.1', edge_id: 'local-edge' });
    });
    expect(result.current.online).toBe(true);
    expect(result.current.health).toMatchObject({
      status: 'ok',
      version: '0.7.1',
      edgeId: 'local-edge',
    });
    expect(result.current.lastError).toBeNull();

    unmount();
    expect(listeners.has('edge-start-error')).toBe(false);
    expect(listeners.has('edge-health')).toBe(false);
  });

  it('ignores an older poll failure after a host health event reports online', async () => {
    let rejectProbe: ((reason?: unknown) => void) | undefined;
    vi.spyOn(globalThis, 'fetch').mockImplementation(
      () => new Promise((_resolve, reject) => {
        rejectProbe = reject;
      }),
    );
    const listeners = new Map<string, (payload: unknown) => void>();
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

    const { result } = renderHook(() => useHealth());
    await act(async () => {
      await Promise.resolve();
    });
    expect(rejectProbe).toBeTypeOf('function');

    act(() => {
      listeners.get('edge-health')?.({ online: true, version: '0.7.1', edge_id: 'edge-new' });
    });
    await act(async () => {
      rejectProbe?.(new Error('late connection failure'));
      await Promise.resolve();
    });

    expect(result.current.online).toBe(true);
    expect(result.current.checking).toBe(false);
    expect(result.current.health?.edgeId).toBe('edge-new');
    expect(result.current.lastError).toBeNull();
  });

  it('ignores an older poll success after a host start-error event reports offline', async () => {
    let resolveProbe: ((value: Response) => void) | undefined;
    vi.spyOn(globalThis, 'fetch').mockImplementation(
      () => new Promise((resolve) => {
        resolveProbe = resolve;
      }),
    );
    const listeners = new Map<string, (payload: unknown) => void>();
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

    const { result } = renderHook(() => useHealth());
    await act(async () => {
      await Promise.resolve();
    });
    expect(resolveProbe).toBeTypeOf('function');

    act(() => {
      listeners.get('edge-start-error')?.('Local Edge failed to start');
    });
    await act(async () => {
      resolveProbe?.({
        ok: true,
        json: () => Promise.resolve({ status: 'ok', version: 'v1', edgeId: 'stale' }),
      } as Response);
      await Promise.resolve();
    });

    expect(result.current.online).toBe(false);
    expect(result.current.checking).toBe(false);
    expect(result.current.health).toBeNull();
    expect(result.current.lastError).toBe('Local Edge failed to start');
  });
});
