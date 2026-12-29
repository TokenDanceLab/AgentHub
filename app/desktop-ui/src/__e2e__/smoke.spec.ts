import { enterEdgeWorkbench, installEdgeSession } from './edgeSession';
import { test, expect } from '@playwright/test';
import { classifyE2ERequest } from '../../../shared/src/testing/e2eDataModeContract';
import { assertFontGuardHermetic, blockExternalFonts, type E2EFontGuard } from '../../../e2e/fontBlocker';

test.describe('AgentHub Desktop smoke', () => {
  let fontGuard: E2EFontGuard | undefined;

  // #2014 hermetic guard: intercept external font CDN requests and record
  // everything else, so smoke proves “zero font hits / zero production host
  // hits” without the full data-mode contract machinery.
  test.beforeEach(async ({ page }) => {
    await installEdgeSession(page);
    fontGuard = await blockExternalFonts(page, { recordPassthrough: true });
  });

  test.afterEach(async ({ page: _page }, testInfo) => {
    if (!fontGuard) {
      throw new Error('font guard was not installed before the test');
    }
    assertFontGuardHermetic(fontGuard);
    const passthroughByBoundary: Record<string, number> = {};
    for (const request of fontGuard.passthroughRequests) {
      const boundary = classifyE2ERequest(request.url);
      passthroughByBoundary[boundary] = (passthroughByBoundary[boundary] ?? 0) + 1;
    }
    await testInfo.attach('font-guard-report.json', {
      body: Buffer.from(JSON.stringify({
        interceptedFontRequests: fontGuard.fontRequests,
        passthroughByBoundary,
      }, null, 2)),
      contentType: 'application/json',
    });
  });

  test('app loads without crash', async ({ page }) => {
    await page.goto('/');
    // Wait for React to hydrate by confirming #root has child content
    const root = page.locator('#root');
    await root.waitFor({ state: 'visible' });
    // Ensure at least one child element was rendered by React
    await expect(root.locator('> *').first()).toBeAttached();
  });

  test('local-first entry is visible without signing in', async ({ page }) => {
    await page.goto('/');
    await expect(page.getByRole('main', { name: 'Desktop entry' })).toBeVisible();
    // Desktop i18n follows navigator.language; Playwright defaults to en-US,
    // so entry buttons must match both locales (#2001, same rot as #1995).
    await expect(
      page.getByRole('button', { name: /^(进入本地工作台|Open local workspace)$/ })
    ).toBeEnabled();
    await expect(
      page.getByRole('button', { name: /^(使用 OIDC 登录|Continue with OIDC)$/ })
    ).toBeVisible();
    await expect(
      page.getByRole('button', { name: /^(使用 Demo 模式继续|Continue in Demo mode)$/ })
    ).toHaveCount(0);
  });

  test('Workspace shell is visible after connecting to Edge', async ({ page }) => {
    await enterEdgeWorkbench(page);
    await expect(page.getByRole('main', { name: 'Workspace' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Transcript' })).toBeVisible();
  });

  test('v4 composer is visible and has textarea after connecting to Edge', async ({ page }) => {
    await enterEdgeWorkbench(page);
    // The textarea exists but may be disabled when the backend is offline.
    // Verify it is present in the DOM and visible.
    const textarea = page.getByRole('textbox', { name: 'Message input' });
    await expect(textarea).toBeVisible();
    // Verify the textarea has the correct initial state
    await expect(textarea).toHaveValue('');
  });

  test('Agent navigation entry exists after connecting to Edge', async ({ page }) => {
    await enterEdgeWorkbench(page);
    await expect(page.getByRole('navigation', { name: 'Global rail' }).getByRole('button', { name: 'Agent' })).toBeVisible();
  });

  test('v4 sidebar navigation is rendered after connecting to Edge', async ({ page }) => {
    await enterEdgeWorkbench(page);
    // Verify shared workbench navigation is present.
    const navs = page.getByRole('navigation');
    await expect(navs.first()).toBeVisible();
    expect(await navs.count()).toBeGreaterThanOrEqual(1);
  });
});
