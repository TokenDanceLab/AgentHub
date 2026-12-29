import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  clearStoredHubAccessToken,
  clearStoredHubRefreshToken,
  loadStoredHubAccessToken,
  loadStoredHubRefreshToken,
  saveStoredHubAccessToken,
  saveStoredHubRefreshToken,
} from './hubTokenStorage';

describe('hubTokenStorage', () => {
  beforeEach(async () => {
    delete (window as Window & { mygo?: unknown }).mygo;
    localStorage.clear();
    sessionStorage.clear();
    await clearStoredHubAccessToken();
    await clearStoredHubRefreshToken();
  });

  it('stores Hub access tokens in sessionStorage only in browser fallback', async () => {
    await saveStoredHubAccessToken('access_secret');

    expect(await loadStoredHubAccessToken()).toBe('access_secret');
    expect(sessionStorage.getItem('agenthub_hub_token')).toBe('access_secret');
    expect(localStorage.getItem('agenthub_hub_token')).toBeNull();

    await clearStoredHubAccessToken();

    expect(await loadStoredHubAccessToken()).toBeNull();
    expect(sessionStorage.getItem('agenthub_hub_token')).toBeNull();
    expect(localStorage.getItem('agenthub_hub_token')).toBeNull();
  });

  it('keeps refresh tokens out of localStorage in browser fallback', async () => {
    await saveStoredHubRefreshToken('refresh_secret');

    expect(await loadStoredHubRefreshToken()).toBe('refresh_secret');
    expect(localStorage.getItem('agenthub_hub_refresh')).toBeNull();

    await clearStoredHubRefreshToken();

    expect(await loadStoredHubRefreshToken()).toBeNull();
    expect(localStorage.getItem('agenthub_hub_refresh')).toBeNull();
  });

  it('clears legacy localStorage Hub token keys when loading', async () => {
    localStorage.setItem('agenthub_hub_token', 'legacy-access');
    localStorage.setItem('agenthub_hub_refresh_token', 'legacy-refresh');

    expect(await loadStoredHubAccessToken()).toBeNull();
    expect(await loadStoredHubRefreshToken()).toBeNull();

    expect(localStorage.getItem('agenthub_hub_token')).toBeNull();
    expect(localStorage.getItem('agenthub_hub_refresh_token')).toBeNull();
  });

  it('uses the desktop host credential store when the MyGo runtime is present', async () => {
    const stored = new Map<string, string>();
    const call = vi.fn(async (method: string, ...args: unknown[]) => {
      const [key] = [args[0] as string];
      switch (method) {
        case 'AuthStoreService.StoreHubAccessToken':
          stored.set('access', key);
          return undefined;
        case 'AuthStoreService.ReadHubAccessToken':
          return stored.get('access') ?? null;
        case 'AuthStoreService.ClearHubAccessToken':
          stored.delete('access');
          return undefined;
        case 'AuthStoreService.StoreHubRefreshToken':
          stored.set('refresh', key);
          return undefined;
        case 'AuthStoreService.ReadHubRefreshToken':
          return stored.get('refresh') ?? null;
        case 'AuthStoreService.ClearHubRefreshToken':
          stored.delete('refresh');
          return undefined;
        default:
          return undefined;
      }
    });
    Object.defineProperty(window, 'mygo', {
      configurable: true,
      value: { call, on: vi.fn(() => () => {}), once: vi.fn(() => () => {}) },
    });

    await saveStoredHubRefreshToken('refresh-host');
    expect(await loadStoredHubRefreshToken()).toBe('refresh-host');
    expect(call).toHaveBeenCalledWith('AuthStoreService.StoreHubRefreshToken', 'refresh-host');
    await clearStoredHubRefreshToken();
    expect(await loadStoredHubRefreshToken()).toBeNull();

    await saveStoredHubAccessToken('access-host');
    expect(await loadStoredHubAccessToken()).toBe('access-host');
    expect(call).toHaveBeenCalledWith('AuthStoreService.StoreHubAccessToken', 'access-host');
    await clearStoredHubAccessToken();
    expect(await loadStoredHubAccessToken()).toBeNull();

    // In desktop host mode tokens never fall back to browser storage.
    expect(sessionStorage.getItem('agenthub_hub_token')).toBeNull();
    expect(sessionStorage.getItem('agenthub_hub_refresh_token')).toBeNull();
  });
});
