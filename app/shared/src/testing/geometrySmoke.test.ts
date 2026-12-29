import { describe, expect, it } from 'vitest';
import {
  DESKTOP_WORKSPACE_VIEWPORT,
  firstInViewportListSignal,
  isListSignalInViewport,
} from './geometrySmoke';

describe('geometrySmoke helpers (#1284)', () => {
  it('accepts agent rows whose top edge is inside the 810 viewport', () => {
    expect(
      isListSignalInViewport(
        { x: 80, y: 220, width: 280, height: 64 },
        DESKTOP_WORKSPACE_VIEWPORT.height,
      ),
    ).toBe(true);
    expect(
      isListSignalInViewport(
        { x: 80, y: 0, width: 280, height: 40 },
        DESKTOP_WORKSPACE_VIEWPORT.height,
      ),
    ).toBe(true);
    expect(
      isListSignalInViewport(
        { x: 80, y: 810, width: 280, height: 40 },
        DESKTOP_WORKSPACE_VIEWPORT.height,
      ),
    ).toBe(true);
  });

  it('rejects rows scrolled fully below the viewport', () => {
    expect(
      isListSignalInViewport(
        { x: 80, y: 900, width: 280, height: 64 },
        DESKTOP_WORKSPACE_VIEWPORT.height,
      ),
    ).toBe(false);
    expect(isListSignalInViewport(null)).toBe(false);
    expect(isListSignalInViewport({ x: 0, y: 10, width: 0, height: 10 })).toBe(false);
  });

  it('picks the first in-viewport list signal', () => {
    const hit = firstInViewportListSignal([
      { x: 0, y: 950, width: 100, height: 40 },
      { x: 0, y: 240, width: 100, height: 40 },
      { x: 0, y: 300, width: 100, height: 40 },
    ]);
    expect(hit).toEqual({ x: 0, y: 240, width: 100, height: 40 });
  });
});
