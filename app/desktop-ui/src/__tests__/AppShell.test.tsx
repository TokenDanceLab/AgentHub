import { StrictMode } from 'react';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render } from '@testing-library/react';
import { AppShell } from '@/AppShell';

const { callHostMock, confirmDialogMock, languageChanged } = vi.hoisted(() => {
  const callHostMock = vi.fn().mockResolvedValue(undefined);
  const confirmDialogMock = vi.fn().mockResolvedValue(true);
  const languageChangedHandlers: Array<() => void> = [];
  const languageChanged = {
    handlers: languageChangedHandlers,
    on: vi.fn((_event: string, handler: () => void) => {
      languageChangedHandlers.push(handler);
    }),
    off: vi.fn(() => undefined),
  };
  return { callHostMock, confirmDialogMock, languageChanged };
});

// AppShell talks to the Go host through the single desktopHost bridge.
vi.mock('@/host/desktopHost', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/host/desktopHost')>();
  return {
    ...actual,
    desktopHost: {
      ...actual.desktopHost,
      setTrayLabels: (...args: unknown[]) => callHostMock(actual.HOST_METHODS.shellSetTrayLabels, ...args),
      checkForUpdate: () => callHostMock(actual.HOST_METHODS.updaterCheckForUpdate),
      installUpdate: () => callHostMock(actual.HOST_METHODS.updaterInstallUpdate),
      confirmDialog: (...args: unknown[]) => {
        callHostMock(actual.HOST_METHODS.shellConfirmDialog, ...args);
        return confirmDialogMock(...args);
      },
    },
  };
});

vi.mock('@/i18n', () => ({
  default: {
    on: languageChanged.on,
    off: languageChanged.off,
  },
}));

vi.mock('@/App', () => ({
  default: () => null,
}));

describe('AppShell', () => {
  const UPDATER_CHECK = 'UpdaterService.CheckForUpdate';
  const UPDATER_INSTALL = 'UpdaterService.InstallUpdate';

  beforeEach(() => {
    vi.clearAllMocks();
    confirmDialogMock.mockResolvedValue(true);
    callHostMock.mockResolvedValue(undefined);
    languageChanged.handlers.length = 0;
  });

  it('syncs tray labels on mount', () => {
    render(<AppShell />);
    expect(callHostMock).toHaveBeenCalledWith('ShellService.SetTrayLabels', expect.objectContaining({
      show: 'tray.showWindow',
      hide: 'tray.hideWindow',
      quit: 'tray.quit',
    }));
  });

  it('re-syncs tray labels when the language changes', () => {
    render(<AppShell />);
    const before = callHostMock.mock.calls.length;
    languageChanged.handlers.forEach((handler) => handler());
    expect(callHostMock.mock.calls.length).toBeGreaterThanOrEqual(before + 1);
  });

  it('offers and installs an available update', async () => {
    callHostMock.mockImplementation((method: string) =>
      Promise.resolve(method === UPDATER_CHECK ? '9.9.9' : undefined),
    );
    render(<AppShell />);
    await vi.waitFor(() => expect(confirmDialogMock).toHaveBeenCalledWith(
      expect.objectContaining({
        title: 'updater.title',
        // The test i18n helper echoes the key ('updater.available').
        message: 'updater.available',
        kind: 'info',
        okLabel: 'updater.install',
        cancelLabel: 'updater.later',
      }),
    ));
    await vi.waitFor(() => expect(callHostMock).toHaveBeenCalledWith(UPDATER_INSTALL));
  });

  it('prompts once under React StrictMode', async () => {
    callHostMock.mockImplementation((method: string) =>
      Promise.resolve(method === UPDATER_CHECK ? '9.9.9' : undefined),
    );
    render(
      <StrictMode>
        <AppShell />
      </StrictMode>,
    );
    await vi.waitFor(() => expect(confirmDialogMock).toHaveBeenCalledTimes(1));
    expect(callHostMock.mock.calls.filter(([method]) => method === UPDATER_CHECK)).toHaveLength(2);
  });

  it('does not prompt when no update is available', async () => {
    render(<AppShell />);
    await vi.waitFor(() => expect(callHostMock).toHaveBeenCalledWith(UPDATER_CHECK));
    await Promise.resolve();
    expect(confirmDialogMock).not.toHaveBeenCalled();
  });

  it('does not install when the user declines an update', async () => {
    confirmDialogMock.mockResolvedValue(false);
    callHostMock.mockImplementation((method: string) =>
      Promise.resolve(method === UPDATER_CHECK ? '9.9.9' : undefined),
    );
    render(<AppShell />);
    await vi.waitFor(() => expect(confirmDialogMock).toHaveBeenCalled());
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(callHostMock).not.toHaveBeenCalledWith(UPDATER_INSTALL);
  });

  it('subscribes and unsubscribes languageChanged events', () => {
    const { unmount } = render(<AppShell />);
    expect(languageChanged.on).toHaveBeenCalledTimes(1);
    unmount();
    expect(languageChanged.off).toHaveBeenCalledTimes(1);
  });
});
