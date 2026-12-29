// Desktop platform-port tests for the shared Hub auth state machine (#1537).
// These cover the desktop-host branches of desktopPorts.ts (local callback
// server, credential-store token flows, system-browser redirect) that the
// browser-dev fixtures in hubAuth.test.ts cannot reach. They drive the single
// `desktopHost` bridge by installing a fake MyGo runtime on `window.mygo`.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createDesktopHubAuthPorts } from './desktopPorts';
import type { BrowserOIDCPending } from '@shared/api/auth';
import { OidcError } from '@shared/api/auth';
import { HOST_METHODS, type MyGoRuntime } from '@/host/desktopHost';

// ── Fake MyGo runtime (host bridge) ──

const { invokeMock, listeners, windowOpenMock } = vi.hoisted(() => ({
  invokeMock: vi.fn(),
  listeners: new Map<string, Set<(payload: unknown) => void>>(),
  windowOpenMock: vi.fn(),
}));

// The renderer calls window.mygo.call(method, ...args) for every host method.
// The fake runtime records calls in invokeMock and dispatches window.mygo.on.
function installFakeMyGoRuntime(): void {
  listeners.clear();
  const runtime: MyGoRuntime = {
    call: ((method: string, ...args: unknown[]) => invokeMock(method, ...args)) as MyGoRuntime['call'],
    on: (event, listener) => {
      let set = listeners.get(event);
      if (!set) {
        set = new Set();
        listeners.set(event, set);
      }
      set.add(listener as (payload: unknown) => void);
      return () => {
        set?.delete(listener as (payload: unknown) => void);
      };
    },
    once: (event, listener) => {
      const off = runtime.on<unknown>(event, (payload) => {
        off();
        (listener as (value: unknown) => void)(payload);
      });
      return off;
    },
  };
  Object.defineProperty(window, 'mygo', {
    configurable: true,
    value: runtime,
  });
}

function uninstallFakeMyGoRuntime(): void {
  delete (window as Window & { mygo?: unknown }).mygo;
  listeners.clear();
}

// ── Helpers ───────────────────────────────────────

const PENDING_KEY = 'agenthub_oidc_pkce_pending';
const ACCOUNT_ISSUER = 'https://account.example';

const pending: BrowserOIDCPending = {
  state: 'server-state',
  codeVerifier: 'verifier-1',
  deviceId: 'device-1',
  redirectUri: 'http://127.0.0.1:53682/callback',
  issuer: ACCOUNT_ISSUER,
  createdAt: 1_700_000_000_000,
};

/** Emits a host event to every listener registered through window.mygo.on. */
function emitHostEvent(eventName: string, payload: unknown): void {
  const handlers = listeners.get(eventName);
  if (!handlers || handlers.size === 0) {
    throw new Error(`no listener registered for ${eventName}`);
  }
  handlers.forEach((handler) => handler(payload));
}

/** Captures the registered host-event listeners (window.mygo.on). */
function captureListeners(): Record<string, (payload: unknown) => void> {
  const captured: Record<string, (payload: unknown) => void> = {};
  const runtime = (window as Window & { mygo?: MyGoRuntime }).mygo;
  if (runtime) {
    const originalOn = runtime.on.bind(runtime);
    runtime.on = ((eventName: string, handler: (payload: unknown) => void) => {
      captured[eventName] = handler;
      return originalOn(eventName, handler);
    }) as MyGoRuntime['on'];
  }
  return captured;
}

describe('desktopPorts (desktop host mode)', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    invokeMock.mockReset();
    invokeMock.mockResolvedValue(undefined);
    sessionStorage.clear();
    localStorage.clear();
    installFakeMyGoRuntime();
    windowOpenMock.mockImplementation(() => null);
    vi.spyOn(window, 'open').mockImplementation(windowOpenMock);
    window.history.replaceState({}, '', '/');
  });

  afterEach(() => {
    uninstallFakeMyGoRuntime();
  });

  it('keeps the PKCE verifier out of sessionStorage in desktop host mode', () => {
    const ports = createDesktopHubAuthPorts();
    ports.pendingStorage.save(pending);
    expect(sessionStorage.getItem(PENDING_KEY)).toBeNull();
  });

  it('starts the local callback server and resolves the callback on oidc-callback', async () => {
    invokeMock.mockResolvedValueOnce(53682);
    const captured = captureListeners();

    const ports = createDesktopHubAuthPorts();
    const { redirectUri, callback } = await ports.callbackChannel.start();

    expect(invokeMock).toHaveBeenCalledWith(HOST_METHODS.oidcStartCallbackServer);
    expect(redirectUri).toBe('http://127.0.0.1:53682/callback');

    const resultPromise = callback.catch((err: unknown) => err);
    captured['oidc-callback']!({
      code: 'code-1',
      state: 'server-state',
      iss: ACCOUNT_ISSUER,
    });
    await expect(resultPromise).resolves.toEqual({
      code: 'code-1',
      state: 'server-state',
      iss: ACCOUNT_ISSUER,
    });
  });

  it('rejects the callback with an OidcError on oidc-callback-error', async () => {
    invokeMock.mockResolvedValueOnce(53682);
    const captured = captureListeners();

    const ports = createDesktopHubAuthPorts();
    const { callback } = await ports.callbackChannel.start();

    const resultPromise = callback.catch((err: unknown) => err);
    captured['oidc-callback-error']!({
      error: 'access_denied',
      description: 'user declined',
    });
    const err = await resultPromise;
    expect(err).toBeInstanceOf(OidcError);
    expect(err).toMatchObject({
      code: 'callbackError',
      detail: 'access_denied — user declined',
    });
  });

  it('times out the callback after 5 minutes', async () => {
    vi.useFakeTimers();
    try {
      invokeMock.mockResolvedValueOnce(53682);
      captureListeners();

      const ports = createDesktopHubAuthPorts();
      const { callback } = await ports.callbackChannel.start();

      const resultPromise = callback.catch((err: unknown) => err);
      await vi.advanceTimersByTimeAsync(5 * 60_000 + 1);
      const err = await resultPromise;
      expect(err).toMatchObject({ code: 'timeout' });
    } finally {
      vi.useRealTimers();
    }
  });

  it('wraps callback-server startup failures as listenFailed', async () => {
    invokeMock.mockRejectedValueOnce(new Error('loopback refused'));

    const ports = createDesktopHubAuthPorts();
    const err = await ports.callbackChannel.start().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(OidcError);
    expect(err).toMatchObject({ code: 'listenFailed', detail: 'loopback refused' });
  });

  it('opens the system browser via the host and falls back to window.open', async () => {
    const ports = createDesktopHubAuthPorts();
    await ports.redirectOpener.open('https://id.example/authorize');
    expect(invokeMock).toHaveBeenCalledWith(HOST_METHODS.shellOpenExternalURL, 'https://id.example/authorize');

    invokeMock.mockRejectedValueOnce(new Error('no shell'));
    await ports.redirectOpener.open('https://id.example/authorize?retry=1');
    expect(windowOpenMock).toHaveBeenCalledWith('https://id.example/authorize?retry=1', '_blank');
  });

  it('completes the full desktop-host OIDC login flow via the shared state machine', async () => {
    invokeMock.mockImplementation(async (command: string) => {
      if (command === HOST_METHODS.oidcStartCallbackServer) return 53682;
      if (command === HOST_METHODS.authReadAccessToken || command === HOST_METHODS.authReadRefreshToken) return null;
      return undefined;
    });
    const captured = captureListeners();

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);

      if (url.endsWith('/client/auth/oidc/authorize')) {
        const body = JSON.parse(String(init?.body));
        expect(body).toMatchObject({
          code_challenge_method: 'S256',
          device_type: 'desktop',
          redirect_uri: 'http://127.0.0.1:53682/callback',
        });
        expect(body.device_id).toEqual(expect.any(String));
        return new Response(
          JSON.stringify({
            state: 'server-state',
            authorization_url: 'https://id.example/authorize?state=server-state',
            issuer: ACCOUNT_ISSUER,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }

      if (url.endsWith('/client/auth/oidc/callback')) {
        const body = JSON.parse(String(init?.body));
        expect(body).toMatchObject({
          code: 'code-1',
          state: 'server-state',
          iss: ACCOUNT_ISSUER,
          device_type: 'desktop',
          redirect_uri: 'http://127.0.0.1:53682/callback',
        });
        expect(body.code_verifier).toMatch(/^[A-Za-z0-9_-]{43}$/);
        return new Response(
          JSON.stringify({
            access_token: 'access-tauri',
            refresh_token: 'refresh-tauri',
            expires_in: 3600,
            user: {
              id: 'user-1',
              username: 'tauri-user',
              nickname: 'Tauri User',
              avatar_url: '',
            },
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }

      if (url.endsWith('/client/auth/me')) {
        return new Response(
          JSON.stringify({
            id: 'user-1',
            username: 'tauri-user',
            nickname: 'Tauri User',
            avatar_url: '',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }

      throw new Error(`Unexpected request: ${url}`);
    });
    vi.stubGlobal('fetch', fetchMock);

    const { createHubAuth } = await import('../hubAuth');
    const auth = createHubAuth();

    const loginPromise = auth.loginWithAccount();
    await vi.waitFor(() => expect(captured['oidc-callback']).toBeDefined());
    captured['oidc-callback']!({
      code: 'code-1',
      state: 'server-state',
      iss: ACCOUNT_ISSUER,
    });
    await expect(loginPromise).resolves.toBeUndefined();

    expect(auth.getState()).toMatchObject({
      token: 'access-tauri',
      refreshToken: 'refresh-tauri',
      isAuthenticated: true,
      tokenSource: 'account',
      user: { username: 'tauri-user' },
    });
    // Desktop host mode persists tokens via the OS credential store, never
    // sessionStorage, and the PKCE verifier never touches storage.
    expect(sessionStorage.getItem('agenthub_hub_token')).toBeNull();
    expect(sessionStorage.getItem('agenthub_hub_refresh_token')).toBeNull();
    expect(sessionStorage.getItem(PENDING_KEY)).toBeNull();
    expect(invokeMock).toHaveBeenCalledWith(HOST_METHODS.authStoreAccessToken, 'access-tauri');
    expect(invokeMock).toHaveBeenCalledWith(HOST_METHODS.authStoreRefreshToken, 'refresh-tauri');
    expect(invokeMock).toHaveBeenCalledWith(HOST_METHODS.shellOpenExternalURL, 'https://id.example/authorize?state=server-state');
  });

  it('restores a desktop credential-store session on tryAutoLogin', async () => {
    invokeMock.mockImplementation(async (command: string) => {
      if (command === HOST_METHODS.authReadAccessToken) return 'access-stored';
      if (command === HOST_METHODS.authReadRefreshToken) return null;
      return undefined;
    });

    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/client/auth/me')) {
        return new Response(
          JSON.stringify({
            id: 'user-1',
            username: 'stored-user',
            nickname: 'Stored User',
            avatar_url: '',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      throw new Error(`Unexpected request: ${url}`);
    });
    vi.stubGlobal('fetch', fetchMock);

    const { createHubAuth } = await import('../hubAuth');
    const auth = createHubAuth();

    await expect(auth.tryAutoLogin()).resolves.toBe(true);
    expect(auth.getState()).toMatchObject({
      token: 'access-stored',
      isAuthenticated: true,
      user: { username: 'stored-user' },
    });
  });
});
