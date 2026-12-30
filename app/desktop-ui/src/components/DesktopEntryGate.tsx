import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { DesignNavIcon } from '@agenthub/workbench';
import { useAuth } from '@/hooks/useAuth';
import type { HealthProbeResult } from '@/hooks/useHealth';
import { OidcError } from '@/api/hubAuth';
import { isEmbeddedLocalEdgeTarget } from '@/config';
import {
  desktopHost,
  isDesktopHostRuntime,
  type LocalEdgeDiagnostics,
} from '@/host/desktopHost';
import agentHubLogo from '@/assets/agenthub-product-icon-rounded.svg';
import accountLogo from '@/assets/tokendance-product-mark-transparent.svg';
import styles from './DesktopEntryGate.module.css';

interface DesktopEntryGateProps {
  onLoginSuccess: () => void;
  onConnectEdge: () => void;
  onToggleTheme: () => void;
  edgeOnline: boolean;
  edgeChecking?: boolean;
  onRetryEdge?: () => Promise<HealthProbeResult> | HealthProbeResult;
}

type LocalEdgeDiagnostic = 'offline' | 'startup-failed' | 'running-unhealthy';
type RecoveryOutcome = 'start-failed' | 'retry-failed' | 'still-offline' | null;

export function DesktopEntryGate({
  onLoginSuccess,
  onConnectEdge,
  onToggleTheme,
  edgeOnline,
  edgeChecking = false,
  onRetryEdge,
}: DesktopEntryGateProps) {
  const { t } = useTranslation();
  const { loginWithAccount, tryAutoLogin, user } = useAuth();
  const [loginPending, setLoginPending] = useState(false);
  const [loginError, setLoginError] = useState<string | null>(null);
  const [diagnostic, setDiagnostic] = useState<LocalEdgeDiagnostic>('offline');
  const [recoveryPending, setRecoveryPending] = useState(false);
  const [recoveryOutcome, setRecoveryOutcome] = useState<RecoveryOutcome>(null);
  const diagnosticsRequestRef = useRef(0);
  const autoLoginPromiseRef = useRef<Promise<boolean> | null>(null);
  const hostAvailable = isDesktopHostRuntime();
  const embeddedTarget = isEmbeddedLocalEdgeTarget();
  const canRecoverEmbedded = hostAvailable && embeddedTarget;

  // On mount, try auto-login — this handles the OIDC callback URL case
  // where the browser returns to /auth/account/callback?code=xxx&state=yyy&iss=...
  // Reuse one promise per mounted entry so React StrictMode's effect replay
  // cannot consume the callback twice or supersede the first exchange with a
  // newer auth generation.
  useEffect(() => {
    if (autoLoginPromiseRef.current) return;
    const autoLogin = tryAutoLogin();
    autoLoginPromiseRef.current = autoLogin;
    void autoLogin.catch((err: unknown) => {
      if (err instanceof OidcError) {
        setLoginError(t(`auth.error.oidc.${err.code}` as const, { detail: err.detail ?? '', defaultValue: 'Login failed' }));
      }
    });
  }, [tryAutoLogin, t]);

  const refreshDiagnostics = useCallback(async (): Promise<void> => {
    if (!isDesktopHostRuntime()) {
      setDiagnostic('offline');
      return;
    }

    const requestId = ++diagnosticsRequestRef.current;
    try {
      const next = await desktopHost.getLocalEdgeDiagnostics();
      if (requestId !== diagnosticsRequestRef.current) return;
      setDiagnostic(classifyLocalEdgeDiagnostics(next));
    } catch {
      if (requestId === diagnosticsRequestRef.current) setDiagnostic('offline');
    }
  }, []);

  useEffect(() => {
    if (edgeOnline || edgeChecking || !canRecoverEmbedded) return undefined;
    let cancelled = false;
    queueMicrotask(() => {
      if (!cancelled) void refreshDiagnostics();
    });
    return () => {
      cancelled = true;
      diagnosticsRequestRef.current += 1;
    };
  }, [canRecoverEmbedded, edgeChecking, edgeOnline, refreshDiagnostics]);

  // If user becomes authenticated (e.g. after OIDC callback), notify parent
  useEffect(() => {
    if (user) onLoginSuccess();
  }, [user, onLoginSuccess]);

  if (user) return null;

  async function handleAccountLogin() {
    setLoginError(null);
    setLoginPending(true);
    try {
      await loginWithAccount();
      // In Vite dev mode, loginWithAccount() does window.location.assign()
      // which unloads the page. The callback page reload will trigger the
      // tryAutoLogin → user check → onLoginSuccess path above.
      // In desktop host mode, we reach this point after the callback is processed.
    } catch (err: unknown) {
      setLoginPending(false);
      if (err instanceof OidcError) {
        setLoginError(t(`auth.error.oidc.${err.code}` as const, { detail: err.detail ?? '', defaultValue: 'Login failed' }));
      } else {
        const message = err instanceof Error ? err.message : '';
        setLoginError(message || t('auth.error.accountUnavailable'));
      }
    }
  }

  async function handleRecoverLocalEdge() {
    if (recoveryPending) return;
    setRecoveryOutcome(null);
    setRecoveryPending(true);

    let launchFailed = false;
    if (canRecoverEmbedded) {
      try {
        const readiness = await desktopHost.getEdgeHostReadiness();
        if (!readiness.running) {
          await desktopHost.startEdge();
        }
      } catch (err: unknown) {
        // The host may have auto-started between readiness and StartEdge.
        // Treat that race as recoverable and let the health probe decide.
        if (!isAlreadyRunningError(err)) launchFailed = true;
      }
    }

    let retryFailed = false;
    let retryResult: HealthProbeResult = 'stale';
    try {
      retryResult = (await onRetryEdge?.()) ?? 'stale';
    } catch {
      retryFailed = true;
    }

    if (retryResult === 'online' || edgeOnline) {
      setRecoveryPending(false);
      return;
    }
    if (!retryFailed && retryResult === 'stale') {
      setRecoveryPending(false);
      return;
    }

    if (canRecoverEmbedded) await refreshDiagnostics();
    setRecoveryOutcome(
      retryFailed ? 'retry-failed' : launchFailed ? 'start-failed' : 'still-offline',
    );
    setRecoveryPending(false);
  }

  const checkingLocalEdge = Boolean(edgeChecking) && !edgeOnline;
  const localButtonLabel = checkingLocalEdge
    ? t('desktopEntry.checkingEdge', { defaultValue: '正在检测 Daemon 连接…' })
    : edgeOnline
      ? t('desktopEntry.enterLocal', { defaultValue: '进入本地工作台' })
      : recoveryPending
        ? canRecoverEmbedded
          ? t('desktopEntry.startingEdge', { defaultValue: '正在启动本地 Daemon…' })
          : t('desktopEntry.checkingConnection', { defaultValue: '正在重新检测连接…' })
        : canRecoverEmbedded
          ? t('desktopEntry.startEdge', { defaultValue: '启动或重试本地 Daemon' })
          : t('desktopEntry.retryEdge', { defaultValue: '重新检测连接' });
  const localButtonDisabled = checkingLocalEdge || (!edgeOnline && recoveryPending);
  let offlineMessage: string;
  if (recoveryOutcome === 'retry-failed') {
    offlineMessage = t('desktopEntry.retryFailedGuidance', {
      defaultValue: '重新检测失败。请稍后重试。',
    });
  } else if (recoveryOutcome === 'start-failed') {
    offlineMessage = t('desktopEntry.startupFailedGuidance', {
      defaultValue: '本地 Daemon 自动启动失败。请检查本地配置后重试。',
    });
  } else if (!embeddedTarget) {
    offlineMessage = t('desktopEntry.customTargetGuidance', {
      defaultValue: '请确认目标 Daemon 已启动，再重新检测连接。',
    });
  } else if (!hostAvailable) {
    offlineMessage = t('desktopEntry.offlineGuidance', {
      defaultValue: '请先启动本地 Daemon，再重新检测连接。',
    });
  } else if (recoveryOutcome === 'still-offline') {
    offlineMessage = t('desktopEntry.retryStillOffline', {
      defaultValue: '仍未连接本地 Daemon。请检查本地配置后重试。',
    });
  } else if (diagnostic === 'running-unhealthy') {
    offlineMessage = t('desktopEntry.unhealthyGuidance', {
      defaultValue: '本地 Daemon 已启动，但检查未通过。请稍后重试。',
    });
  } else if (diagnostic === 'startup-failed') {
    offlineMessage = t('desktopEntry.startupFailedGuidance', {
      defaultValue: '本地 Daemon 自动启动失败。请检查本地配置后重试。',
    });
  } else {
    offlineMessage = t('desktopEntry.hostOfflineGuidance', {
      defaultValue: '本地 Daemon 暂不可用。Desktop 会自动启动；若仍未恢复，请重试。',
    });
  }

  return (
    <main aria-label="Desktop entry" className={styles.entry}>
      <section aria-labelledby="desktop-entry-title" className={styles.card}>
        <button
          aria-label={t('desktopEntry.toggleTheme', { defaultValue: '切换主题' })}
          className={styles.themeButton}
          onClick={onToggleTheme}
          title={t('desktopEntry.toggleTheme', { defaultValue: '切换主题' })}
          type="button"
        >
          <DesignNavIcon name="sun" size={16} />
        </button>
        <img alt="AgentHub" className={styles.mark} src={agentHubLogo} />
        <div className={styles.intro}>
          <h1 id="desktop-entry-title">
            {t('desktopEntry.title', { defaultValue: '在本地开始使用 AgentHub' })}
          </h1>
          <p className={styles.description}>
            {t('desktopEntry.description', {
              defaultValue: '无需登录即可在本机工作。与团队协作或同步会话时再登录。',
            })}
          </p>
        </div>
        <div className={styles.actions}>
          <button
            aria-busy={checkingLocalEdge || (!edgeOnline && recoveryPending)}
            className={styles.primaryButton}
            disabled={localButtonDisabled}
            onClick={edgeOnline ? onConnectEdge : () => { void handleRecoverLocalEdge(); }}
            title={edgeOnline
              ? t('desktopEntry.localHint', { defaultValue: '无需登录，直接在本机工作' })
              : canRecoverEmbedded
                ? t('desktopEntry.localOfflineHint', { defaultValue: 'Desktop 会自动启动内嵌本地 Daemon，也可在这里重试' })
                : embeddedTarget
                  ? t('desktopEntry.retryHint', { defaultValue: '请先启动本地 Daemon，再重新检测连接' })
                  : t('desktopEntry.customTargetGuidance', { defaultValue: '请确认目标 Daemon 已启动，再重新检测连接' })}
            type="button"
          >
            <DesignNavIcon name="laptop" size={16} />
            <span>{localButtonLabel}</span>
          </button>
          <button
            className={`${styles.secondaryButton} ${styles.accountButton}`}
            onClick={handleAccountLogin}
            disabled={loginPending}
            type="button"
          >
            <img
              alt=""
              aria-hidden="true"
              className={styles.identityLogo}
              data-testid="account-logo"
              src={accountLogo}
            />
            <span>
              {loginPending
                ? t('desktopEntry.redirecting', { defaultValue: '正在跳转登录…' })
                : t('desktopEntry.continueWithAccount', { defaultValue: '使用 OIDC 登录' })}
            </span>
          </button>
        </div>
        {!edgeOnline && !checkingLocalEdge ? (
          <p
            className={styles.offlineGuidance}
            role={recoveryOutcome ? 'alert' : 'status'}
          >
            {offlineMessage}
          </p>
        ) : null}
        {loginPending ? (
          <p className={styles.status} role="status">
            {t('desktopEntry.waitingForLogin', { defaultValue: '正在等待完成登录…' })}
          </p>
        ) : null}
        {loginError ? (
          <p className={styles.status} role="alert" style={{ color: 'var(--td-danger)' }}>{loginError}</p>
        ) : null}
      </section>
    </main>
  );
}

function classifyLocalEdgeDiagnostics(diagnostics: LocalEdgeDiagnostics): LocalEdgeDiagnostic {
  if (diagnostics.status.running) return 'running-unhealthy';
  if (
    diagnostics.status.last_error?.trim()
    || diagnostics.readiness.preflight.status === 'blocked'
    || diagnostics.readiness.preflight.blocker?.trim()
    || !diagnostics.readiness.preflight.auth_token_ready
  ) {
    return 'startup-failed';
  }
  return 'offline';
}

function isAlreadyRunningError(error: unknown): boolean {
  const message = error instanceof Error ? error.message : String(error ?? '');
  return /already running/i.test(message);
}
