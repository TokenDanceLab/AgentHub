import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getEdgeBaseUrl, isEmbeddedLocalEdgeTarget, isEmbeddedLocalEdgeUrl } from './config';

describe('Edge target configuration', () => {
  beforeEach(() => {
    window.history.replaceState({}, '', '/');
    window.localStorage.clear();
    vi.unstubAllEnvs();
  });

  afterEach(() => {
    vi.unstubAllEnvs();
    window.localStorage.clear();
    window.history.replaceState({}, '', '/');
  });

  it('identifies only the exact embedded daemon URL', () => {
    expect(isEmbeddedLocalEdgeUrl('http://127.0.0.1:3210')).toBe(true);
    expect(isEmbeddedLocalEdgeUrl('http://127.0.0.1:4321')).toBe(false);
    expect(isEmbeddedLocalEdgeUrl('http://localhost:3210')).toBe(false);
    expect(isEmbeddedLocalEdgeUrl('http://127.0.0.1:3210/prefix')).toBe(false);
    expect(isEmbeddedLocalEdgeTarget()).toBe(true);
  });

  it('treats query and localStorage overrides as custom targets', () => {
    window.localStorage.setItem('agenthub_edge_url', 'http://127.0.0.1:4321');
    expect(getEdgeBaseUrl()).toBe('http://127.0.0.1:4321');
    expect(isEmbeddedLocalEdgeTarget()).toBe(false);

    window.history.replaceState({}, '', '/?edge_url=http%3A%2F%2F127.0.0.1%3A54321');
    expect(getEdgeBaseUrl()).toBe('http://127.0.0.1:54321');
    expect(isEmbeddedLocalEdgeTarget()).toBe(false);
  });

  it('treats a VITE_DAEMON_URL override as a custom target', () => {
    vi.stubEnv('VITE_DAEMON_URL', 'http://127.0.0.1:4321');
    expect(getEdgeBaseUrl()).toBe('http://127.0.0.1:4321');
    expect(isEmbeddedLocalEdgeTarget()).toBe(false);
  });
});
