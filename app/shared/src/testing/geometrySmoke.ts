/**
 * Pure geometry helpers for layout smoke (#1284).
 * Used by unit tests and Playwright bounding-box assertions.
 */

export interface GeometryRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export const DESKTOP_WORKSPACE_VIEWPORT = { width: 1440, height: 810 } as const;

export function rectBottom(rect: GeometryRect): number {
  return rect.y + rect.height;
}

/**
 * Agents list signal is considered in-viewport when its top edge sits in
 * [0, viewportHeight] after settle (visual QA 1440×810 contract).
 */
export function isListSignalInViewport(
  box: GeometryRect | null | undefined,
  viewportHeight: number = DESKTOP_WORKSPACE_VIEWPORT.height,
): boolean {
  if (!box || box.width <= 0 || box.height <= 0) return false;
  return box.y >= 0 && box.y <= viewportHeight;
}

export function firstInViewportListSignal(
  boxes: ReadonlyArray<GeometryRect | null | undefined>,
  viewportHeight: number = DESKTOP_WORKSPACE_VIEWPORT.height,
): GeometryRect | null {
  for (const box of boxes) {
    if (box && isListSignalInViewport(box, viewportHeight)) {
      return box;
    }
  }
  return null;
}
