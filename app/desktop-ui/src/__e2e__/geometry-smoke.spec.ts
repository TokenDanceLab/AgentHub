import { enterEdgeWorkbench, installEdgeSession } from './edgeSession';
import { expect, test, type Page } from '@playwright/test';
import {
  DESKTOP_WORKSPACE_VIEWPORT,
  isListSignalInViewport,
  rectBottom,
  type GeometryRect,
} from '../../../shared/src/testing/geometrySmoke';
import { assertFontGuardHermetic, blockExternalFonts } from '../../../e2e/fontBlocker';

/**
 * Desktop geometry smoke (#1284) — stubbed Edge workbench layout contract.
 */
test.describe('Desktop geometry smoke (#1284)', () => {
  test.describe.configure({ timeout: 60_000 });

  test('keeps the conversation sidebar in viewport', async ({ page }) => {
    collectPageDiagnostics(page);
    await blockLiveBackends(page);
    // #2014: blockLiveBackends continues every non-listed host, so external
    // font CDN requests need the shared guard; record passthrough for the
    // hermetic assertion below.
    const fontGuard = await blockExternalFonts(page, { recordPassthrough: true });
    await installEdgeSession(page);
    await enterEdgeWorkbench(page);

    expect(page.viewportSize()).toEqual(DESKTOP_WORKSPACE_VIEWPORT);
    await expect(page.getByTestId('agenthub-workbench')).toBeVisible();
    await expect(page.getByTestId('agenthub-workbench')).toHaveAttribute('data-page', 'chat');

    const sidebar = page
      .getByRole('complementary', { name: /conversation sidebar|会话|对话/i })
      .or(page.locator('aside[aria-label]').filter({ has: page.locator('input[type="search"]') }))
      .first();
    await expect(sidebar).toBeVisible({ timeout: 15_000 });

    const status = page.getByRole('region', { name: /main chain status|主链状态/i });
    await expect(status).toBeVisible();

    const sidebarBox = await toGeometryRect(sidebar);
    expect(sidebarBox, 'sidebar bounding box').not.toBeNull();
    if (sidebarBox === null) {
      throw new Error('sidebar bounding box was null after assertion');
    }

    expect(
      isListSignalInViewport(sidebarBox, DESKTOP_WORKSPACE_VIEWPORT.height),
      'conversation sidebar must stay inside the workspace viewport',
    ).toBe(true);

    // The sidebar and workspace share the row directly above the status bar.
    const statusBox = await status.boundingBox();
    const workspaceBox = await page.getByRole('main').boundingBox();
    if (!statusBox || !workspaceBox) throw new Error('missing workbench geometry');
    expect(Math.abs(rectBottom(sidebarBox) - statusBox.y)).toBeLessThanOrEqual(1);
    expect(Math.abs(rectBottom(workspaceBox) - statusBox.y)).toBeLessThanOrEqual(1);

    // #2014: fonts must be intercepted by the guard. id/gateway hosts are not
    // covered by blockLiveBackends' list and would reach the network, so they
    // are forbidden here; hub hosts are already 503'd downstream.
    assertFontGuardHermetic(fontGuard, {
      forbiddenBoundaries: new Set(['account-oidc', 'gateway']),
    });
  });
});

async function toGeometryRect(
  locator: ReturnType<Page['locator']> | ReturnType<Page['getByTestId']> | ReturnType<Page['getByRole']>,
): Promise<GeometryRect | null> {
  const box = await locator.boundingBox();
  if (!box) return null;
  return {
    x: box.x,
    y: box.y,
    width: box.width,
    height: box.height,
  };
}

async function blockLiveBackends(page: Page): Promise<void> {
  await page.route('**/*', async (route) => {
    const url = route.request().url();
    if (
      url.includes('localhost:8080') ||
      url.includes('127.0.0.1:8080') ||
      url.includes('localhost:3210') ||
      url.includes('127.0.0.1:3210') ||
      url.includes('hub.example.invalid') ||
      url.includes('api.hub.example.invalid') ||
      url.includes('hub.example.invalid')
    ) {
      return route.fulfill({
        status: 503,
        contentType: 'application/json',
        body: JSON.stringify({ code: 'blocked_by_geometry_smoke' }),
      });
    }
    return route.continue();
  });
}

function collectPageDiagnostics(page: Page): void {
  page.on('console', (message) => {
    if (message.type() === 'error' || message.type() === 'warning') {
      const text = message.text();
      if (
        text.includes("The Content Security Policy directive 'frame-ancestors' is ignored") ||
        text.includes('WebSocket connection') ||
        text.includes('Failed to load resource')
      ) {
        return;
      }
      console.log(`[browser:${message.type()}] ${text}`);
    }
  });
  page.on('pageerror', (error) => {
    console.log(`[pageerror] ${error.message}`);
  });
}
