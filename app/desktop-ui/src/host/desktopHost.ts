/**
 * Single typed host bridge for AgentHub Desktop.
 *
 * The desktop shell is a MyGo (pure Go) application. At document start MyGo
 * injects a runtime object as `window.mygo` (or `window.__mygo.runtime`) whose
 * `call(method, ...args)` and `on(event, listener)` methods speak the MyGo IPC
 * protocol. This module is the ONLY place the renderer touches that global:
 * every feature calls the typed helpers below, and plain Vite / browser preview
 * gets an honest in-memory fallback instead of crashing.
 *
 * Method names match the Go bindings in `desktop-shell/internal/host/bind.go`
 * (`Service.Method`, exported Go CamelCase), matching the generated client
 * (`desktop-shell` `MYGO_GENERATE`). The generated TypeScript types are
 * mirrored narrowly here so the renderer stays decoupled from generator output.
 */

// ── MyGo runtime surface (structural subset used by the renderer) ─────────

export interface MyGoWindowControls {
  minimize(): Promise<void>;
  toggleMaximize(): Promise<void>;
  isMaximized(): Promise<boolean>;
  close(): Promise<void>;
  focus(): Promise<void>;
}

export interface MyGoRuntime {
  call<T = unknown>(method: string, ...args: unknown[]): Promise<T>;
  on<T = unknown>(event: string, listener: (payload: T) => void): () => void;
  once<T = unknown>(event: string, listener: (payload: T) => void): () => void;
  readonly window?: MyGoWindowControls;
}

type MyGoGlobal = Window & {
  mygo?: MyGoRuntime;
  __mygo?: { runtime?: MyGoRuntime };
};

/** Returns the MyGo runtime injected by the desktop shell, or undefined in a plain browser. */
export function getMyGoRuntime(): MyGoRuntime | undefined {
  if (typeof window === 'undefined') return undefined;
  const w = window as MyGoGlobal;
  const runtime = w.__mygo?.runtime ?? w.mygo;
  return runtime && typeof runtime.call === 'function' ? runtime : undefined;
}

/** True when the page is served inside the MyGo desktop shell. */
export function isDesktopHostRuntime(): boolean {
  return getMyGoRuntime() !== undefined;
}

// ── Host ABI: method names and payload types ───────────────────────────────

/** Exact `Service.Method` names registered by desktop-shell/internal/host/bind.go. */
export const HOST_METHODS = {
  edgeGetHostReadiness: 'EdgeService.GetHostReadiness',
  edgeGetLocalEdgeDiagnostics: 'EdgeService.GetLocalEdgeDiagnostics',
  edgeGetLocalCLIDiscovery: 'EdgeService.GetLocalCLIDiscovery',
  edgeGetAuthToken: 'EdgeService.GetAuthToken',
  edgeStart: 'EdgeService.StartEdge',
  edgeStop: 'EdgeService.StopEdge',
  oidcStartCallbackServer: 'OidcService.StartOidcCallbackServer',
  oidcProxyHTTPPost: 'OidcService.ProxyHTTPPost',
  authStoreAccessToken: 'AuthStoreService.StoreHubAccessToken',
  authReadAccessToken: 'AuthStoreService.ReadHubAccessToken',
  authClearAccessToken: 'AuthStoreService.ClearHubAccessToken',
  authStoreRefreshToken: 'AuthStoreService.StoreHubRefreshToken',
  authReadRefreshToken: 'AuthStoreService.ReadHubRefreshToken',
  authClearRefreshToken: 'AuthStoreService.ClearHubRefreshToken',
  workspaceReadDirTree: 'WorkspaceService.ReadDirTree',
  workspaceReadFile: 'WorkspaceService.ReadFile',
  workspacePickFiles: 'WorkspaceService.PickFiles',
  workspaceAuthorizeDir: 'WorkspaceService.AuthorizeWorkspaceDir',
  shellOpenExternalURL: 'ShellService.OpenExternalURL',
  shellConfirmDialog: 'ShellService.ConfirmDialog',
  shellSetTrayLabels: 'ShellService.SetTrayLabels',
  shellMinimizeWindow: 'ShellService.MinimizeWindow',
  shellToggleMaximizeWindow: 'ShellService.ToggleMaximizeWindow',
  shellCloseWindow: 'ShellService.CloseWindow',
  shellFocusWindow: 'ShellService.FocusWindow',
  updaterCheckForUpdate: 'UpdaterService.CheckForUpdate',
  updaterInstallUpdate: 'UpdaterService.InstallUpdate',
} as const;

export type HostMethod = (typeof HOST_METHODS)[keyof typeof HOST_METHODS];

export interface EdgeLogPaths {
  directory: string;
  stdout: string;
  stderr: string;
}

export interface EdgePreflight {
  sidecar_available: boolean;
  fallback_executable_available: boolean;
  auth_token_ready: boolean;
  status: 'ready' | 'blocked' | string;
  blocker: string | null;
}

export interface EdgeStatus {
  running: boolean;
  pid: number | null;
  port: number;
  health_url: string;
  last_error: string | null;
  log_paths: EdgeLogPaths;
}

export interface EdgeHostReadiness {
  running: boolean;
  pid: number | null;
  port: number;
  sidecar_name: 'agenthub-edge';
  target_id: 'local-edge';
  route: 'local-edge-api';
  bind_addr: string;
  health_url: string;
  store_backend: 'sqlite';
  store_db_policy: '<app-data>/agenthub-edge.sqlite';
  store_readiness_manifest_schema: 'agenthub-edge-sqlite-readiness-v1';
  expected_store_migration_version: 4;
  log_paths: EdgeLogPaths;
  sidecar_args: string[];
  preflight: EdgePreflight;
  direct_cli_spawn: false;
}

export interface LocalEdgeLogTail {
  stdout: string[];
  stderr: string[];
}

export interface LocalCliDiscoveryItem {
  id: string;
  name: string;
  installed: boolean;
  version: string | null;
  path: string;
  noSpend: boolean;
}

export interface LocalCliDiscoveryManifest {
  mode: string;
  readinessDoc: string;
  generatedAt: string | null;
  items: LocalCliDiscoveryItem[];
}

export interface PackagedLoginReadiness {
  loopback: {
    available: boolean;
    bind_host: string;
    port: number | null;
    redirect_uri: string | null;
    error: string | null;
  };
  credential_store: {
    available: boolean;
    service: string;
    error: string | null;
  };
  real_e2e: {
    status: string;
    reason: string;
  };
}

export interface LocalEdgeDiagnostics {
  readiness: EdgeHostReadiness;
  status: EdgeStatus;
  local_cli_discovery: LocalCliDiscoveryManifest;
  packaged_login: PackagedLoginReadiness;
  log_tail: LocalEdgeLogTail;
}

export interface ProxyHttpResponse {
  status: number;
  body: string;
  headers: Record<string, string>;
}

export interface TrayLabelsPayload {
  show: string;
  hide: string;
  start_edge: string;
  stop_edge: string;
  quit: string;
  tooltip: string;
}

export interface ConfirmDialogOptions {
  title: string;
  message: string;
  kind?: string;
  okLabel?: string;
  cancelLabel?: string;
}

export interface OidcCallbackPayload {
  code: string;
  state: string;
  iss: string;
}

export interface OidcCallbackErrorPayload {
  error: string;
  description?: string;
}

export interface EdgeHealthPayload {
  online: boolean;
  version: string | null;
  edge_id: string | null;
}

// ── Core call / event wrappers ─────────────────────────────────────────────

/**
 * Calls a bound Go host method. Rejects with a clear error when no MyGo
 * runtime is present (plain Vite/browser preview).
 */
export function callHost<T = unknown>(method: string, ...args: unknown[]): Promise<T> {
  const runtime = getMyGoRuntime();
  if (!runtime) {
    return Promise.reject(new Error(`desktop host unavailable: ${method}`));
  }
  return runtime.call<T>(method, ...args);
}

function callHostVoid(method: string, ...args: unknown[]): Promise<void> {
  return callHost<unknown>(method, ...args).then(() => undefined);
}

/**
 * Subscribes to a host event. Returns an unsubscribe function; a no-op when
 * no MyGo runtime is present.
 */
export function onHostEvent<T = unknown>(event: string, listener: (payload: T) => void): () => void {
  const runtime = getMyGoRuntime();
  if (!runtime) return () => {};
  return runtime.on<T>(event, listener);
}

/** True when a bound host method can be called from this page. */
export function canCallHost(): boolean {
  return isDesktopHostRuntime();
}

// ── Typed host service helpers ─────────────────────────────────────────────

export const desktopHost = {
  // Edge host
  getEdgeHostReadiness(): Promise<EdgeHostReadiness> {
    return callHost<EdgeHostReadiness>(HOST_METHODS.edgeGetHostReadiness);
  },
  getLocalEdgeDiagnostics(): Promise<LocalEdgeDiagnostics> {
    return callHost<LocalEdgeDiagnostics>(HOST_METHODS.edgeGetLocalEdgeDiagnostics);
  },
  getLocalCliDiscovery(): Promise<LocalCliDiscoveryManifest> {
    return callHost<LocalCliDiscoveryManifest>(HOST_METHODS.edgeGetLocalCLIDiscovery);
  },
  getEdgeAuthToken(): Promise<string> {
    return callHost<string>(HOST_METHODS.edgeGetAuthToken);
  },
  startEdge(): Promise<void> {
    return callHostVoid(HOST_METHODS.edgeStart);
  },
  stopEdge(): Promise<void> {
    return callHostVoid(HOST_METHODS.edgeStop);
  },

  // OIDC loopback + Hub proxy
  startOidcCallbackServer(): Promise<number> {
    return callHost<number>(HOST_METHODS.oidcStartCallbackServer);
  },
  proxyHttpPost(url: string, body: string, headers: Record<string, string>): Promise<ProxyHttpResponse> {
    return callHost<ProxyHttpResponse>(HOST_METHODS.oidcProxyHTTPPost, url, body, headers);
  },

  // Credential store
  storeHubAccessToken(token: string): Promise<void> {
    return callHostVoid(HOST_METHODS.authStoreAccessToken, token);
  },
  readHubAccessToken(): Promise<string | null> {
    return callHost<string | null>(HOST_METHODS.authReadAccessToken);
  },
  clearHubAccessToken(): Promise<void> {
    return callHostVoid(HOST_METHODS.authClearAccessToken);
  },
  storeHubRefreshToken(token: string): Promise<void> {
    return callHostVoid(HOST_METHODS.authStoreRefreshToken, token);
  },
  readHubRefreshToken(): Promise<string | null> {
    return callHost<string | null>(HOST_METHODS.authReadRefreshToken);
  },
  clearHubRefreshToken(): Promise<void> {
    return callHostVoid(HOST_METHODS.authClearRefreshToken);
  },

  // Workspace file access
  readFile(path: string): Promise<string> {
    return callHost<string>(HOST_METHODS.workspaceReadFile, path);
  },
  pickFiles(title: string): Promise<string[]> {
    return callHost<string[]>(HOST_METHODS.workspacePickFiles, title);
  },
  authorizeWorkspaceDir(path: string): Promise<string> {
    return callHost<string>(HOST_METHODS.workspaceAuthorizeDir, path);
  },

  // Shell / window
  openExternalURL(url: string): Promise<void> {
    return callHostVoid(HOST_METHODS.shellOpenExternalURL, url);
  },
  confirmDialog(options: ConfirmDialogOptions): Promise<boolean> {
    return callHost<boolean>(HOST_METHODS.shellConfirmDialog, {
      kind: 'info',
      ...options,
    });
  },
  setTrayLabels(labels: TrayLabelsPayload): Promise<void> {
    return callHostVoid(HOST_METHODS.shellSetTrayLabels, labels);
  },
  minimizeWindow(): Promise<void> {
    return callHostVoid(HOST_METHODS.shellMinimizeWindow);
  },
  toggleMaximizeWindow(): Promise<void> {
    return callHostVoid(HOST_METHODS.shellToggleMaximizeWindow);
  },
  closeWindow(): Promise<void> {
    return callHostVoid(HOST_METHODS.shellCloseWindow);
  },
  focusWindow(): Promise<void> {
    return callHostVoid(HOST_METHODS.shellFocusWindow);
  },

  // Updater
  checkForUpdate(): Promise<string | null> {
    return callHost<string | null>(HOST_METHODS.updaterCheckForUpdate);
  },
  installUpdate(): Promise<void> {
    return callHostVoid(HOST_METHODS.updaterInstallUpdate);
  },
} as const;
