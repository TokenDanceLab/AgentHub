import { describe, expect, it } from 'vitest';
import {
  WORKBENCH_DATA_MODE_STORAGE_KEY,
  getWorkbenchDataModeContract,
  isWorkbenchFixtureDataMode,
  isWorkbenchRealDataMode,
  isWorkbenchRouteRealDataMode,
  normalizeWorkbenchDataMode,
  readWorkbenchDataModeOverride,
  resolveAppWorkbenchDataMode,
  resolveWorkbenchDataMode,
  writeWorkbenchDataModeOverride,
} from './dataMode';

describe('normalizeWorkbenchDataMode', () => {
  it('normalizes explicit workbench data mode values', () => {
    expect(normalizeWorkbenchDataMode('demo')).toBe('fixture');
    expect(normalizeWorkbenchDataMode('fixture')).toBe('fixture');
    expect(normalizeWorkbenchDataMode('fixtures')).toBe('fixture');
    expect(normalizeWorkbenchDataMode('mock')).toBe('mock');
    expect(normalizeWorkbenchDataMode('observed')).toBe('observed');
    expect(normalizeWorkbenchDataMode('replay')).toBe('observed');
    expect(normalizeWorkbenchDataMode('auto')).toBe('auto');
    expect(normalizeWorkbenchDataMode('real')).toBe('approved-real');
    expect(normalizeWorkbenchDataMode('normal')).toBe('approved-real');
    expect(normalizeWorkbenchDataMode('approved-real')).toBe('approved-real');
    expect(normalizeWorkbenchDataMode(undefined)).toBe('auto');
    expect(normalizeWorkbenchDataMode('')).toBe('auto');
    expect(normalizeWorkbenchDataMode('unexpected')).toBe('auto');
  });

  it('persists a browser override that takes priority over env mode', () => {
    localStorage.removeItem(WORKBENCH_DATA_MODE_STORAGE_KEY);

    expect(readWorkbenchDataModeOverride()).toBeUndefined();
    expect(resolveWorkbenchDataMode('real')).toBe('approved-real');

    writeWorkbenchDataModeOverride('fixture');

    expect(localStorage.getItem(WORKBENCH_DATA_MODE_STORAGE_KEY)).toBe('fixture');
    expect(readWorkbenchDataModeOverride()).toBe('fixture');
    expect(resolveWorkbenchDataMode('real')).toBe('fixture');
  });

  it('classifies explicit fixture and real modes', () => {
    expect(isWorkbenchFixtureDataMode('mock')).toBe(true);
    expect(isWorkbenchFixtureDataMode('fixture')).toBe(true);
    expect(isWorkbenchFixtureDataMode('observed')).toBe(false);
    expect(isWorkbenchRealDataMode('observed')).toBe(true);
    expect(isWorkbenchRealDataMode('approved-real')).toBe(true);
    expect(isWorkbenchRealDataMode('auto')).toBe(false);
  });

  it('exposes a single shared contract for runtime and evidence boundaries', () => {
    expect(getWorkbenchDataModeContract('mock')).toMatchObject({
      mode: 'mock',
      allowsMockData: true,
      allowsFixtureData: false,
      allowsDemoRuntimeFallback: true,
      allowsLocalEdgeAutoFallback: false,
      allowsHubData: false,
      requiresLocalEdgeForDesktop: false,
      isRealDataMode: false,
    });

    expect(getWorkbenchDataModeContract('fixture')).toMatchObject({
      mode: 'fixture',
      allowsMockData: false,
      allowsFixtureData: true,
      allowsDemoRuntimeFallback: true,
      allowsLocalEdgeAutoFallback: false,
      allowsHubData: false,
      requiresLocalEdgeForDesktop: false,
      isRealDataMode: false,
    });

    expect(getWorkbenchDataModeContract('approved-real')).toMatchObject({
      mode: 'approved-real',
      allowsMockData: false,
      allowsFixtureData: false,
      allowsDemoRuntimeFallback: false,
      allowsLocalEdgeAutoFallback: false,
      allowsHubData: true,
      requiresLocalEdgeForDesktop: true,
      isRealDataMode: true,
    });
  });

  it('keeps transient runtime states out of canonical data-mode labels', () => {
    expect(normalizeWorkbenchDataMode('auto')).toBe('auto');
    expect(normalizeWorkbenchDataMode('demo+edge')).toBe('auto');
    expect(normalizeWorkbenchDataMode('mock (auto fallback)')).toBe('auto');
  });

  it('routes only explicit mock/fixture modes to mock data (fail-closed)', () => {
    expect(isWorkbenchRouteRealDataMode('mock')).toBe(false);
    expect(isWorkbenchRouteRealDataMode('fixture')).toBe(false);
    expect(isWorkbenchRouteRealDataMode('demo')).toBe(false);
    expect(isWorkbenchRouteRealDataMode('auto')).toBe(true);
    expect(isWorkbenchRouteRealDataMode('observed')).toBe(true);
    expect(isWorkbenchRouteRealDataMode('approved-real')).toBe(true);
    expect(isWorkbenchRouteRealDataMode(undefined)).toBe(true);
  });

  it('forces production builds to approved-real regardless of override or env', () => {
    expect(resolveAppWorkbenchDataMode({
      prod: true,
      envValue: 'mock',
      override: 'fixture',
    })).toBe('approved-real');
    expect(resolveAppWorkbenchDataMode({
      prod: true,
      envValue: undefined,
      override: undefined,
    })).toBe('approved-real');
  });

  it('keeps dev/test override and env behavior outside production', () => {
    expect(resolveAppWorkbenchDataMode({
      prod: false,
      envValue: 'fixture',
      override: undefined,
    })).toBe('fixture');
    expect(resolveAppWorkbenchDataMode({
      prod: false,
      envValue: 'approved-real',
      override: 'mock',
    })).toBe('mock');
    expect(resolveAppWorkbenchDataMode({
      prod: false,
      envValue: undefined,
      override: undefined,
    })).toBe('auto');
  });
});
