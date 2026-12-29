package host

// Shared data contracts between the Go host and the desktop renderer.
// JSON tags mirror the historical Tauri command payloads so the renderer
// platform adapters (app/desktop/src/platform/desktopPlatform.ts) keep working
// unchanged.

// EdgeLogPaths are the stdout/stderr log files of the local Edge process.
type EdgeLogPaths struct {
	Directory string `json:"directory"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
}

// EdgePreflight reports whether the host can start Local Edge.
type EdgePreflight struct {
	SidecarAvailable            bool    `json:"sidecar_available"`
	FallbackExecutableAvailable bool    `json:"fallback_executable_available"`
	AuthTokenReady              bool    `json:"auth_token_ready"`
	Status                      string  `json:"status"`
	Blocker                     *string `json:"blocker"`
}

// EdgeStatus is the live process status of Local Edge.
type EdgeStatus struct {
	Running   bool         `json:"running"`
	PID       *int         `json:"pid"`
	Port      int          `json:"port"`
	HealthURL string       `json:"health_url"`
	LastError *string      `json:"last_error"`
	LogPaths  EdgeLogPaths `json:"log_paths"`
}

// EdgeHostReadiness is the preflight/readiness snapshot for Local Edge.
type EdgeHostReadiness struct {
	Running                       bool          `json:"running"`
	PID                           *int          `json:"pid"`
	Port                          int           `json:"port"`
	SidecarName                   string        `json:"sidecar_name"`
	TargetID                      string        `json:"target_id"`
	Route                         string        `json:"route"`
	BindAddr                      string        `json:"bind_addr"`
	HealthURL                     string        `json:"health_url"`
	StoreBackend                  string        `json:"store_backend"`
	StoreDBPolicy                 string        `json:"store_db_policy"`
	StoreReadinessManifestSchema  string        `json:"store_readiness_manifest_schema"`
	ExpectedStoreMigrationVersion int           `json:"expected_store_migration_version"`
	LogPaths                      EdgeLogPaths  `json:"log_paths"`
	SidecarArgs                   []string      `json:"sidecar_args"`
	Preflight                     EdgePreflight `json:"preflight"`
	DirectCLISpawn                bool          `json:"direct_cli_spawn"`
}

// LocalEdgeLogTail is the tail of the Local Edge stdout/stderr logs.
type LocalEdgeLogTail struct {
	Stdout []string `json:"stdout"`
	Stderr []string `json:"stderr"`
}

// LoopbackReadiness reports whether the fixed OIDC loopback port can be bound.
type LoopbackReadiness struct {
	Available   bool    `json:"available"`
	BindHost    string  `json:"bind_host"`
	Port        *int    `json:"port"`
	RedirectURI *string `json:"redirect_uri"`
	Error       *string `json:"error"`
}

// CredentialStoreReadiness reports whether the OS credential store is usable.
type CredentialStoreReadiness struct {
	Available bool    `json:"available"`
	Service   string  `json:"service"`
	Error     *string `json:"error"`
}

// PackagedLoginRealE2EGate is the honest evidence gate for packaged login E2E.
type PackagedLoginRealE2EGate struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// PackagedLoginReadiness aggregates loopback + credential store readiness.
type PackagedLoginReadiness struct {
	Loopback        LoopbackReadiness        `json:"loopback"`
	CredentialStore CredentialStoreReadiness `json:"credential_store"`
	RealE2E         PackagedLoginRealE2EGate `json:"real_e2e"`
}

// LocalCliDiscoveryItem is one no-spend CLI probe result.
type LocalCliDiscoveryItem struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Installed bool    `json:"installed"`
	Version   *string `json:"version"`
	Path      string  `json:"path"`
	NoSpend   bool    `json:"noSpend"`
}

// LocalCliDiscoveryManifest is the no-spend CLI discovery report.
type LocalCliDiscoveryManifest struct {
	Mode         string                  `json:"mode"`
	ReadinessDoc string                  `json:"readinessDoc"`
	GeneratedAt  *string                 `json:"generatedAt"`
	Items        []LocalCliDiscoveryItem `json:"items"`
}

// LocalEdgeDiagnostics is the composite diagnostics payload.
type LocalEdgeDiagnostics struct {
	Readiness         EdgeHostReadiness         `json:"readiness"`
	Status            EdgeStatus                `json:"status"`
	LocalCLIDiscovery LocalCliDiscoveryManifest `json:"local_cli_discovery"`
	PackagedLogin     PackagedLoginReadiness    `json:"packaged_login"`
	LogTail           LocalEdgeLogTail          `json:"log_tail"`
}

// EdgeHealthPayload is emitted periodically on the edge-health event.
type EdgeHealthPayload struct {
	Online  bool    `json:"online"`
	Version *string `json:"version"`
	EdgeID  *string `json:"edge_id"`
}

// OidcCallbackPayload is emitted on the oidc-callback event.
type OidcCallbackPayload struct {
	Code  string `json:"code"`
	State string `json:"state"`
	Iss   string `json:"iss"`
}

// OidcCallbackErrorPayload is emitted on the oidc-callback-error event.
type OidcCallbackErrorPayload struct {
	Error       string `json:"error"`
	Description string `json:"description"`
}

// ProxyHTTPResponse is the result of a proxied Hub HTTP POST.
type ProxyHTTPResponse struct {
	Status  int               `json:"status"`
	Body    string            `json:"body"`
	Headers map[string]string `json:"headers"`
}

// FileEntry is one node of the workspace directory tree.
type FileEntry struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"`
	IsDir    bool        `json:"is_dir"`
	Children []FileEntry `json:"children,omitempty"`
}

// TrayLabels are the localised tray menu labels supplied by the renderer.
type TrayLabels struct {
	Show      string `json:"show"`
	Hide      string `json:"hide"`
	StartEdge string `json:"start_edge"`
	StopEdge  string `json:"stop_edge"`
	Quit      string `json:"quit"`
	Tooltip   string `json:"tooltip"`
}

// DefaultTrayLabels returns the English fallback labels.
func DefaultTrayLabels() TrayLabels {
	return TrayLabels{
		Show:      "Show Window",
		Hide:      "Hide Window",
		StartEdge: "Start Edge",
		StopEdge:  "Stop Edge",
		Quit:      "Quit",
		Tooltip:   "AgentHub Desktop",
	}
}

// withDefaults fills any empty label with its default.
func (l TrayLabels) withDefaults() TrayLabels {
	d := DefaultTrayLabels()
	if l.Show == "" {
		l.Show = d.Show
	}
	if l.Hide == "" {
		l.Hide = d.Hide
	}
	if l.StartEdge == "" {
		l.StartEdge = d.StartEdge
	}
	if l.StopEdge == "" {
		l.StopEdge = d.StopEdge
	}
	if l.Quit == "" {
		l.Quit = d.Quit
	}
	if l.Tooltip == "" {
		l.Tooltip = d.Tooltip
	}
	return l
}

// ConfirmDialogOptions configures a native confirmation dialog.
type ConfirmDialogOptions struct {
	Title       string `json:"title"`
	Message     string `json:"message"`
	Kind        string `json:"kind"`
	OKLabel     string `json:"okLabel"`
	CancelLabel string `json:"cancelLabel"`
}
