import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  HOST_METHODS,
  callHost,
  canCallHost,
  desktopHost,
  getMyGoRuntime,
  isDesktopHostRuntime,
  onHostEvent,
  type MyGoRuntime,
} from './desktopHost';

function installRuntime(runtime: MyGoRuntime): void {
  Object.defineProperty(window, 'mygo', {
    configurable: true,
    value: runtime,
  });
}

function uninstallRuntime(): void {
  delete (window as Window & { mygo?: unknown }).mygo;
  delete (window as Window & { __mygo?: unknown }).__mygo;
}

describe('desktopHost bridge', () => {
  beforeEach(() => {
    uninstallRuntime();
  });

  afterEach(() => {
    uninstallRuntime();
  });

  it('reports no MyGo runtime in plain browser mode', async () => {
    expect(isDesktopHostRuntime()).toBe(false);
    expect(canCallHost()).toBe(false);
    expect(getMyGoRuntime()).toBeUndefined();
    await expect(callHost('EdgeService.GetHostReadiness')).rejects.toThrow(
      'desktop host unavailable: EdgeService.GetHostReadiness',
    );
    // Subscribing without a host is a safe no-op returning an unsubscribe.
    const off = onHostEvent('oidc-callback', () => {});
    expect(() => off()).not.toThrow();
  });

  it('detects the runtime installed on window.mygo or window.__mygo.runtime', () => {
    const runtime = { call: vi.fn(), on: vi.fn(), once: vi.fn() } as unknown as MyGoRuntime;
    installRuntime(runtime);
    expect(isDesktopHostRuntime()).toBe(true);
    expect(getMyGoRuntime()).toBe(runtime);

    uninstallRuntime();
    Object.defineProperty(window, '__mygo', { configurable: true, value: { runtime } });
    expect(isDesktopHostRuntime()).toBe(true);
    expect(getMyGoRuntime()).toBe(runtime);
  });

  it('forwards typed host helpers to Service.Method with positional args', async () => {
    const call = vi.fn(async () => 'aght_token');
    installRuntime({ call, on: vi.fn(() => () => {}), once: vi.fn(() => () => {}) } as unknown as MyGoRuntime);

    await expect(desktopHost.getEdgeAuthToken()).resolves.toBe('aght_token');
    expect(call).toHaveBeenCalledWith(HOST_METHODS.edgeGetAuthToken);

    await desktopHost.proxyHttpPost('https://hub.example.invalid/x', '{"a":1}', { Authorization: 'Bearer t' });
    expect(call).toHaveBeenLastCalledWith(
      HOST_METHODS.oidcProxyHTTPPost,
      'https://hub.example.invalid/x',
      '{"a":1}',
      { Authorization: 'Bearer t' },
    );

    await desktopHost.readFile('/tmp/notes.md');
    expect(call).toHaveBeenLastCalledWith(HOST_METHODS.workspaceReadFile, '/tmp/notes.md');

    await desktopHost.storeHubAccessToken('access-1');
    expect(call).toHaveBeenLastCalledWith(HOST_METHODS.authStoreAccessToken, 'access-1');

    await desktopHost.openExternalURL('https://example.com');
    expect(call).toHaveBeenLastCalledWith(HOST_METHODS.shellOpenExternalURL, 'https://example.com');

    await desktopHost.setTrayLabels({
      show: 'Show',
      hide: 'Hide',
      start_edge: 'Start',
      stop_edge: 'Stop',
      quit: 'Quit',
      tooltip: 'AgentHub',
    });
    expect(call).toHaveBeenLastCalledWith(HOST_METHODS.shellSetTrayLabels, expect.objectContaining({ show: 'Show' }));
  });

  it('fills the confirm dialog kind default', async () => {
    const call = vi.fn(async () => true);
    installRuntime({ call, on: vi.fn(() => () => {}), once: vi.fn(() => () => {}) } as unknown as MyGoRuntime);

    await expect(
      desktopHost.confirmDialog({ title: 'Update', message: 'Install?', okLabel: 'Yes', cancelLabel: 'No' }),
    ).resolves.toBe(true);
    expect(call).toHaveBeenCalledWith(HOST_METHODS.shellConfirmDialog, {
      title: 'Update',
      message: 'Install?',
      okLabel: 'Yes',
      cancelLabel: 'No',
      kind: 'info',
    });
  });

  it('subscribes to host events and returns a working unsubscribe', () => {
    const listeners = new Map<string, (payload: unknown) => void>();
    const offSpy = vi.fn();
    const runtime: MyGoRuntime = {
      call: vi.fn(),
      on: vi.fn((name: string, listener: (payload: unknown) => void) => {
        listeners.set(name, listener);
        return () => {
          offSpy();
          listeners.delete(name);
        };
      }),
      once: vi.fn(() => () => {}),
    };
    installRuntime(runtime);

    const received: unknown[] = [];
    const off = onHostEvent<{ code: string }>('oidc-callback', (payload) => received.push(payload));
    expect(runtime.on).toHaveBeenCalledWith('oidc-callback', expect.any(Function));
    listeners.get('oidc-callback')?.({ code: 'abc' });
    expect(received).toEqual([{ code: 'abc' }]);
    off();
    expect(offSpy).toHaveBeenCalledTimes(1);
    expect(listeners.has('oidc-callback')).toBe(false);
  });
});
