import { enterEdgeWorkbench, installEdgeSession } from './edgeSession';
import { expect, test, type Page } from '@playwright/test';
import {
  assertE2ERequestScenario,
  classifyE2ERequest,
  createE2ERequestScenario,
  type E2ERequestPhase,
  type E2EObservedRequest,
} from '../../../shared/src/testing/e2eDataModeContract';
import { blockExternalFonts, isExternalFontUrl, type E2EFontGuard } from '../../../e2e/fontBlocker';

const DESKTOP_E2E_PORT = Number(process.env.AGENTHUB_DESKTOP_E2E_PORT ?? 5199);
const DESKTOP_E2E_APP_ORIGIN = `http://127.0.0.1:${DESKTOP_E2E_PORT}`;
const DESKTOP_WORKSPACE_VIEWPORT = { width: 1440, height: 810 };
const NARROW_REGRESSION_VIEWPORT = { width: 390, height: 820 };
const DESKTOP_CHAT_FLOW_SCENARIO = createE2ERequestScenario({
  name: 'desktop-chat-flow-ui',
  surface: 'desktop',
  dataSource: 'local-mock',
  appOrigin: DESKTOP_E2E_APP_ORIGIN,
  mockAdapterUsed: true,
});

interface BackendRequestLog {
  requests: E2EObservedRequest[];
  markWorkbenchRuntime: () => void;
}

test.describe('Desktop shared chat flow UI', () => {
  test.describe.configure({ timeout: 60_000 });

  test('keeps submitted user messages visible, distinct, and auto-followed', async ({ page }) => {
    collectPageDiagnostics(page);
    const backendRequests = await blockLiveBackends(page);
    // #2014: registered after blockLiveBackends, so the guard is matched
    // first and fulfills font requests before the request catch-all.
    const fontGuard = await blockExternalFonts(page, { recordPassthrough: true });
    await enterEdgeWorkbench(page);
    backendRequests.markWorkbenchRuntime();
    expect(page.viewportSize()).toEqual(DESKTOP_WORKSPACE_VIEWPORT);

    const transcript = page.getByRole('log');
    await expectTranscriptWithoutModeDebug(transcript);
    const firstMessage = `Playwright chat flow ${Date.now()}`;
    const repeatedMessage = `Repeated chat flow ${Date.now()}`;

    await installMessagePresenceProbe(page, firstMessage);
    await submitComposerMessage(page, firstMessage);

    await expect(transcript.locator('[data-slot="aui_user-message-root"]').filter({ hasText: firstMessage })).toHaveCount(1);
    await expect.poll(() => messagePresenceProbe(page)).toMatchObject({
      sawVisible: true,
      disappearedAfterVisible: false,
    });
    await expect.poll(() => transcriptScrollGap(page)).toBeLessThanOrEqual(4);

    await submitComposerMessage(page, repeatedMessage);
    await submitComposerMessage(page, repeatedMessage);

    await expect(transcript.locator('[data-slot="aui_user-message-root"]').filter({ hasText: repeatedMessage })).toHaveCount(2);
    await expect.poll(() => transcriptScrollGap(page)).toBeLessThanOrEqual(4);
    assertE2ERequestScenario(DESKTOP_CHAT_FLOW_SCENARIO, backendRequests.requests);
    assertNoExternalFontReachedBackend(fontGuard, backendRequests.requests);
  });

  test('does not create horizontal overflow at the 16:9 desktop workspace viewport', async ({ page }) => {
    collectPageDiagnostics(page);
    const backendRequests = await blockLiveBackends(page);
    // #2014: registered after blockLiveBackends, so the guard is matched
    // first and fulfills font requests before the request catch-all.
    const fontGuard = await blockExternalFonts(page, { recordPassthrough: true });

    await page.setViewportSize(DESKTOP_WORKSPACE_VIEWPORT);
    await enterEdgeWorkbench(page);
    backendRequests.markWorkbenchRuntime();
    await expect.poll(() => horizontalOverflow(page)).toBeLessThanOrEqual(1);
    assertE2ERequestScenario(DESKTOP_CHAT_FLOW_SCENARIO, backendRequests.requests);
    assertNoExternalFontReachedBackend(fontGuard, backendRequests.requests);
  });

  test('does not create horizontal overflow at the narrow regression viewport', async ({ page }) => {
    collectPageDiagnostics(page);
    const backendRequests = await blockLiveBackends(page);
    // #2014: registered after blockLiveBackends, so the guard is matched
    // first and fulfills font requests before the request catch-all.
    const fontGuard = await blockExternalFonts(page, { recordPassthrough: true });

    await page.setViewportSize(NARROW_REGRESSION_VIEWPORT);
    await enterEdgeWorkbench(page);
    backendRequests.markWorkbenchRuntime();
    await expect.poll(() => horizontalOverflow(page)).toBeLessThanOrEqual(1);
    assertE2ERequestScenario(DESKTOP_CHAT_FLOW_SCENARIO, backendRequests.requests);
    assertNoExternalFontReachedBackend(fontGuard, backendRequests.requests);
  });
});

async function expectTranscriptWithoutModeDebug(transcript: ReturnType<Page['getByRole']>): Promise<void> {
  await expect(transcript).not.toContainText('Data:');
  await expect(transcript).not.toContainText('Hub replay:');
  await expect(transcript).not.toContainText('Local Vite');
  await expect(transcript).not.toContainText('只读预览');
}

function collectPageDiagnostics(page: Page): void {
  page.on('console', (message) => {
    if (message.type() === 'error' || message.type() === 'warning') {
      const text = message.text();
      if (!isExpectedBrowserDiagnostic(text)) {
        console.log(`[browser:${message.type()}] ${text}`);
      }
    }
  });
  page.on('pageerror', (error) => {
    console.log(`[pageerror] ${error.message}`);
  });
  page.on('requestfailed', (request) => {
    console.log(`[requestfailed] ${request.method()} ${request.url()} ${request.failure()?.errorText ?? ''}`);
  });
}

function isExpectedBrowserDiagnostic(text: string): boolean {
  return (
    text.includes("The Content Security Policy directive 'frame-ancestors' is ignored") ||
    text.includes('the server responded with a status of 503')
  );
}

async function submitComposerMessage(page: Page, message: string): Promise<void> {
  const composer = page.getByRole('textbox', { name: 'Message input' });
  const sendButton = page.getByRole('button', { name: /^(Send message|发送消息)$/ });
  await composer.fill(message);
  await expect(sendButton).toBeEnabled();
  await sendButton.click();
  await expect(composer).toHaveValue('');
}

async function installMessagePresenceProbe(page: Page, message: string): Promise<void> {
  await page.evaluate((text) => {
    const log = document.querySelector('[role="log"]');
    const state = {
      sawVisible: false,
      disappearedAfterVisible: false,
    };
    const sample = () => {
      const visible = Array.from(document.querySelectorAll('[data-slot="aui_user-message-root"]'))
        .some((node) => node.textContent?.includes(text));
      if (visible) state.sawVisible = true;
      if (state.sawVisible && !visible) state.disappearedAfterVisible = true;
    };
    sample();
    const observer = new MutationObserver(sample);
    observer.observe(log ?? document.body, { childList: true, subtree: true, characterData: true });
    (window as unknown as { __agenthubMessagePresenceProbe?: unknown }).__agenthubMessagePresenceProbe = state;
  }, message);
}

async function messagePresenceProbe(page: Page): Promise<{
  sawVisible: boolean;
  disappearedAfterVisible: boolean;
}> {
  return page.evaluate(() => {
    const state = (window as unknown as {
      __agenthubMessagePresenceProbe?: {
        sawVisible: boolean;
        disappearedAfterVisible: boolean;
      };
    }).__agenthubMessagePresenceProbe;
    return state ?? { sawVisible: false, disappearedAfterVisible: false };
  });
}

async function transcriptScrollGap(page: Page): Promise<number> {
  return page.locator('[data-slot="aui_thread-viewport"]').evaluate((node) => {
    const element = node as HTMLElement;
    return Math.max(0, element.scrollHeight - element.scrollTop - element.clientHeight);
  });
}

async function horizontalOverflow(page: Page): Promise<number> {
  return page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
}

/**
 * #2014 hermetic evidence: font requests must never reach the request
 * boundary log nor pass the shared guard toward the network.
 */
function assertNoExternalFontReachedBackend(
  fontGuard: E2EFontGuard,
  backendRequests: E2EObservedRequest[],
): void {
  const fontHits = [...fontGuard.passthroughRequests, ...backendRequests].filter((request) =>
    isExternalFontUrl(request.url),
  );
  expect(fontHits, 'external font requests must be intercepted by the shared guard (#2014)').toHaveLength(0);
}

async function blockLiveBackends(page: Page): Promise<BackendRequestLog> {
  const backendRequests: E2EObservedRequest[] = [];
  let phase: E2ERequestPhase = 'entry-preflight';

  await page.route('**/*', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const boundary = classifyE2ERequest(request.url(), DESKTOP_CHAT_FLOW_SCENARIO);

    if (boundary === 'app') {
      await route.continue();
      return;
    }

    if (boundary === 'hub' || boundary === 'local-edge' || boundary === 'account-oidc' || boundary === 'gateway') {
      backendRequests.push({ method: request.method(), url: request.url(), phase });
      await route.fulfill({
        contentType: 'application/json',
        status: 503,
        body: JSON.stringify({
          error: 'blocked_by_chat_flow_ui_test',
          fixture_only: true,
        }),
      });
      return;
    }

    if (url.protocol === 'http:' || url.protocol === 'https:') {
      await route.abort('blockedbyclient');
      return;
    }

    await route.continue();
  });

  await installEdgeSession(page);
  return {
    requests: backendRequests,
    markWorkbenchRuntime: () => {
      phase = 'workbench-runtime';
    },
  };
}
