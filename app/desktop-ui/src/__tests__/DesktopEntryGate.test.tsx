import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DesktopEntryGate } from '@/components/DesktopEntryGate';
import { HOST_METHODS, type LocalEdgeDiagnostics } from '@/host/desktopHost';
import { OidcError } from '@/api/hubAuth';

const authMocks = vi.hoisted(() => ({
  useAuth: vi.fn(),
}));

vi.mock('@/hooks/useAuth', () => ({
  useAuth: authMocks.useAuth,
}));

function diagnosticsWithError(lastError: string | null): LocalEdgeDiagnostics {
  return {
    readiness: {
      running: false,
      pid: null,
      port: 3210,
      sidecar_name: 'agenthub-edge',
      target_id: 'local-edge',
      route: 'local-edge-api',
      bind_addr: '127.0.0.1:3210',
      health_url: 'http://127.0.0.1:3210/v1/health',
      store_backend: 'sqlite',
      store_db_policy: '<app-data>/agenthub-edge.sqlite',
      store_readiness_manifest_schema: 'agenthub-edge-sqlite-readiness-v1',
      expected_store_migration_version: 4,
      log_paths: {
        directory: 'C:\\data\\edge-logs',
        stdout: 'C:\\data\\edge-logs\\stdout.log',
        stderr: 'C:\\data\\edge-logs\\stderr.log',
      },
      sidecar_args: [],
      preflight: {
        sidecar_available: true,
        fallback_executable_available: false,
        auth_token_ready: lastError === null,
        status: lastError === null ? 'ready' : 'blocked',
        blocker: lastError,
      },
      direct_cli_spawn: false,
    },
    status: {
      running: false,
      pid: null,
      port: 3210,
      health_url: 'http://127.0.0.1:3210/v1/health',
      last_error: lastError,
      log_paths: {
        directory: 'C:\\data\\edge-logs',
        stdout: 'C:\\data\\edge-logs\\stdout.log',
        stderr: 'C:\\data\\edge-logs\\stderr.log',
      },
    },
    local_cli_discovery: {
      mode: 'no-spend-discovery',
      readinessDoc: 'docs/developer-quickstart.md',
      generatedAt: null,
      items: [],
    },
    packaged_login: {
      loopback: {
        available: true,
        bind_host: '127.0.0.1',
        port: 53682,
        redirect_uri: 'http://127.0.0.1:53682/callback',
        error: null,
      },
      credential_store: {
        available: true,
        service: 'agenthub',
        error: null,
      },
      real_e2e: {
        status: 'proposal_only',
        reason: 'not in scope',
      },
    },
    log_tail: {
      stdout: [],
      stderr: [],
    },
  };
}

function installHost(call: ReturnType<typeof vi.fn>): void {
  Object.defineProperty(window, 'mygo', {
    configurable: true,
    value: {
      call,
      on: vi.fn(() => () => {}),
      once: vi.fn(() => () => {}),
    },
  });
}

function defaultProps(overrides: Partial<React.ComponentProps<typeof DesktopEntryGate>> = {}) {
  return {
    onLoginSuccess: vi.fn(),
    onConnectEdge: vi.fn(),
    onToggleTheme: vi.fn(),
    edgeOnline: true,
    edgeChecking: false,
    edgeError: null,
    onRetryEdge: vi.fn(async () => true),
    ...overrides,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  delete (window as Window & { mygo?: unknown }).mygo;
  authMocks.useAuth.mockReturnValue({
    user: null,
    loginWithAccount: vi.fn(async () => {}),
    tryAutoLogin: vi.fn(async () => false),
  });
});

describe('DesktopEntryGate', () => {
  it('runs browser callback recovery once across the StrictMode effect replay', () => {
    const tryAutoLogin = vi.fn(async () => true);
    authMocks.useAuth.mockReturnValue({
      user: null,
      loginWithAccount: vi.fn(async () => {}),
      tryAutoLogin,
    });

    render(
      <StrictMode>
        <DesktopEntryGate {...defaultProps()} />
      </StrictMode>,
    );

    expect(tryAutoLogin).toHaveBeenCalledTimes(1);
  });

  it('makes local work the primary entry without invoking account login', () => {
    const props = defaultProps();
    render(<DesktopEntryGate {...props} />);

    const localButton = screen.getByRole('button', { name: '进入本地工作台' });
    const accountButton = screen.getByRole('button', { name: '使用 OIDC 登录' });
    expect(localButton).toBeEnabled();
    expect(accountButton).toBeEnabled();
    expect(localButton.compareDocumentPosition(accountButton) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    fireEvent.click(localButton);

    expect(props.onConnectEdge).toHaveBeenCalledTimes(1);
    expect(authMocks.useAuth.mock.results[0]?.value.loginWithAccount).not.toHaveBeenCalled();
  });

  it('shows a checking state instead of falsely declaring the daemon offline on first paint', async () => {
    const call = vi.fn(async (method: string) => {
      if (method === HOST_METHODS.edgeGetLocalEdgeDiagnostics) return diagnosticsWithError(null);
      return undefined;
    });
    installHost(call);
    const props = defaultProps({ edgeOnline: false, edgeChecking: true });
    const { rerender } = render(<DesktopEntryGate {...props} />);

    const checkingButton = screen.getByRole('button', { name: '正在检测本地 Daemon…' });
    expect(checkingButton).toBeDisabled();
    expect(checkingButton).toHaveAttribute('aria-busy', 'true');
    expect(call).not.toHaveBeenCalled();

    rerender(<DesktopEntryGate {...props} edgeChecking={false} />);

    await waitFor(() => {
      expect(call).toHaveBeenCalledWith(HOST_METHODS.edgeGetLocalEdgeDiagnostics);
    });
  });

  it('surfaces offline host diagnostics and recovers in place after a failed start', async () => {
    let startAttempts = 0;
    const call = vi.fn(async (method: string) => {
      if (method === HOST_METHODS.edgeGetLocalEdgeDiagnostics) {
        return diagnosticsWithError(startAttempts === 0 ? 'Failed to start Edge Server: port 3210 is busy' : null);
      }
      if (method === HOST_METHODS.edgeGetHostReadiness) {
        return { running: false };
      }
      if (method === HOST_METHODS.edgeStart) {
        startAttempts += 1;
        if (startAttempts === 1) throw new Error('Failed to start Edge Server: port 3210 is busy');
        return undefined;
      }
      return undefined;
    });
    installHost(call);
    const onRetryEdge = vi.fn()
      .mockResolvedValueOnce(false)
      .mockResolvedValueOnce(true);
    const props = defaultProps({ edgeOnline: false, onRetryEdge });
    const { rerender } = render(<DesktopEntryGate {...props} />);

    const recoveryButton = screen.getByRole('button', { name: '启动或重试本地 Daemon' });
    expect(recoveryButton).toBeEnabled();
    await waitFor(() => {
      expect(screen.getByRole('status')).toHaveTextContent('本地 Daemon 自动启动失败');
    });
    expect(screen.getByRole('status')).not.toHaveTextContent('3210');
    expect(screen.queryByText(/port 3210 is busy/)).not.toBeInTheDocument();

    fireEvent.click(recoveryButton);

    await waitFor(() => {
      expect(call).toHaveBeenCalledWith(HOST_METHODS.edgeStart);
      expect(onRetryEdge).toHaveBeenCalledTimes(1);
      expect(screen.getByRole('alert')).toHaveTextContent('自动启动失败');
    });
    expect(screen.getByRole('button', { name: '启动或重试本地 Daemon' })).toBeEnabled();

    fireEvent.click(screen.getByRole('button', { name: '启动或重试本地 Daemon' }));
    await waitFor(() => {
      expect(onRetryEdge).toHaveBeenCalledTimes(2);
    });

    rerender(<DesktopEntryGate {...props} edgeOnline />);
    const enterButton = screen.getByRole('button', { name: '进入本地工作台' });
    expect(enterButton).toBeEnabled();
    fireEvent.click(enterButton);
    expect(props.onConnectEdge).toHaveBeenCalledTimes(1);
  });

  it('keeps the normal OIDC login path and lets the user retry after a login error', async () => {
    const loginWithAccount = vi.fn()
      .mockRejectedValueOnce(new OidcError('tokenExchangeFailed', 'Token exchange failed'))
      .mockResolvedValueOnce(undefined);
    authMocks.useAuth.mockReturnValue({
      user: null,
      loginWithAccount,
      tryAutoLogin: vi.fn(async () => false),
    });
    const props = defaultProps({ edgeOnline: false });
    const { rerender } = render(<DesktopEntryGate {...props} />);

    const accountButton = screen.getByRole('button', { name: '使用 OIDC 登录' });
    expect(accountButton).toBeEnabled();
    fireEvent.click(accountButton);

    await waitFor(() => {
      expect(loginWithAccount).toHaveBeenCalledTimes(1);
      expect(screen.getByRole('alert')).toBeInTheDocument();
    });
    expect(screen.getByRole('button', { name: '使用 OIDC 登录' })).toBeEnabled();

    fireEvent.click(screen.getByRole('button', { name: '使用 OIDC 登录' }));
    await waitFor(() => {
      expect(loginWithAccount).toHaveBeenCalledTimes(2);
    });

    authMocks.useAuth.mockReturnValue({
      user: { id: 'user-1', username: 'collaborator' },
      loginWithAccount,
      tryAutoLogin: vi.fn(async () => false),
    });
    rerender(<DesktopEntryGate {...props} />);
    expect(props.onLoginSuccess).toHaveBeenCalled();
  });
});
