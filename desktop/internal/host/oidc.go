package host

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// OIDC loopback callback constants. The port is fixed because it is the
// registered loopback redirect URI of TokenDance Account desktop clients.
const (
	DefaultOidcBindAddr = "127.0.0.1:53682"
	OidcCallbackPath    = "/callback"
	OidcCallbackTimeout = 5 * time.Minute
)

// DefaultHubProxyOrigins is the exact Hub origin allowlist the proxy may
// reach. The proxy forwards Hub authorization headers, so it is deliberately
// not a general-purpose web proxy.
var DefaultHubProxyOrigins = []string{
	"http://127.0.0.1:8080",
	"http://localhost:8080",
	"https://hub.example.invalid",
}

// AllowedRequestHeaders are the only request headers forwarded by the proxy.
// Everything else is dropped to prevent header injection / SSRF enrichment.
var AllowedRequestHeaders = map[string]bool{
	"authorization":    true,
	"content-type":     true,
	"accept":           true,
	"accept-language":  true,
	"user-agent":       true,
	"x-request-id":     true,
	"x-trace-id":       true,
	"x-correlation-id": true,
}

// OidcService owns the loopback OIDC callback server and the SSRF-guarded Hub
// HTTP POST proxy.
type OidcService struct {
	// BindAddr overrides the loopback bind address (tests use 127.0.0.1:<port>).
	BindAddr string
	// Emit receives oidc-callback / oidc-callback-error events.
	Emit EventSink
	// AllowedOrigins overrides the built-in allowlist (tests).
	AllowedOrigins []string
	// Getenv reads AGENTHUB_DESKTOP_HUB_ORIGIN (default os.Getenv).
	Getenv func(string) string
	// CallbackTimeout overrides the 5-minute timeout (tests).
	CallbackTimeout time.Duration
	// HTTPClient overrides the proxy client (tests); redirects are still
	// refused by DoProxyHTTPPost regardless of the client's policy.
	HTTPClient *http.Client

	// onCallback runs after a successful callback (bring window to front).
	onCallback func()

	beforeMu   sync.Mutex
	mu         sync.Mutex
	listener   net.Listener
	server     *http.Server
	done       chan struct{}
	generation uint64
}

// SetCallbackHook registers a function invoked after a successful OIDC
// callback (used by the desktop entrypoint to focus the main window).
func (s *OidcService) SetCallbackHook(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onCallback = fn
}

// NewOidcService creates an OidcService with production defaults.
func NewOidcService() *OidcService {
	return &OidcService{
		BindAddr: DefaultOidcBindAddr,
		Emit:     BroadcastEvent,
		Getenv:   os.Getenv,
	}
}

// CheckLoopbackReadiness probes whether the fixed loopback callback port can
// be bound right now.
func CheckLoopbackReadiness(bindAddr string) LoopbackReadiness {
	host, portStr, err := net.SplitHostPort(bindAddr)
	if err != nil {
		host = "127.0.0.1"
	}
	port := 0
	if _, scanErr := fmt.Sscanf(portStr, "%d", &port); scanErr != nil {
		port = 0
	}
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		msg := fmt.Sprintf("failed to bind loopback callback listener: %v", err)
		return LoopbackReadiness{
			Available:   false,
			BindHost:    host,
			Port:        nil,
			RedirectURI: nil,
			Error:       &msg,
		}
	}
	_ = ln.Close()
	uri := fmt.Sprintf("http://%s%s", bindAddr, OidcCallbackPath)
	return LoopbackReadiness{
		Available:   true,
		BindHost:    host,
		Port:        &port,
		RedirectURI: &uri,
		Error:       nil,
	}
}

// StartOidcCallbackServer starts the single-use loopback callback server and
// returns the bound port immediately. When the callback arrives it emits
// oidc-callback (success) or oidc-callback-error and stops serving.
//
// If a previous server is still listening, it is shut down before the new one
// binds so a restarted login flow never races the old listener.
func (s *OidcService) StartOidcCallbackServer(ctx context.Context) (int, error) {
	bindAddr := s.BindAddr
	if bindAddr == "" {
		bindAddr = DefaultOidcBindAddr
	}
	emit := s.Emit
	if emit == nil {
		emit = BroadcastEvent
	}
	timeout := s.CallbackTimeout
	if timeout <= 0 {
		timeout = OidcCallbackTimeout
	}

	s.beforeMu.Lock()
	defer s.beforeMu.Unlock()

	s.mu.Lock()
	s.stopLocked()
	s.generation++
	gen := s.generation
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		s.mu.Unlock()
		return 0, fmt.Errorf("failed to bind callback server: %v", err)
	}
	done := make(chan struct{})
	server := &http.Server{
		Handler: s.callbackHandler(gen, bindAddr, emit, timeout),
	}
	s.listener = ln
	s.done = done
	s.server = server
	s.mu.Unlock()

	go func() {
		_ = server.Serve(ln)
		s.mu.Lock()
		if s.generation == gen {
			s.listener = nil
			s.server = nil
		}
		s.mu.Unlock()
		close(done)
	}()

	// Cancel this server if the caller's context is canceled (e.g. the page
	// navigated away before the callback arrived). Only the same generation
	// may be stopped, so a stale cancel never kills a newer server.
	go func() {
		select {
		case <-ctx.Done():
			s.stopGeneration(gen)
		case <-done:
		}
	}()

	port := 0
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		port = tcpAddr.Port
	}
	return port, nil
}

// Stop shuts down a running callback server.
func (s *OidcService) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

// stopGeneration stops the server only when it is still the given generation.
func (s *OidcService) stopGeneration(gen uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != gen {
		return
	}
	s.stopLocked()
}

func (s *OidcService) stopLocked() {
	if s.server != nil {
		_ = s.server.Close()
		s.server = nil
	}
	if s.listener != nil {
		_ = s.listener.Close()
		s.listener = nil
	}
}

// callbackHandler serves one OIDC redirect on the loopback port. It rejects
// non-GET methods, wrong Host headers (DNS rebinding), and paths other than
// /callback. Query values are HTML-escaped in every rendered page.
func (s *OidcService) callbackHandler(gen uint64, expectedHost string, emit EventSink, timeout time.Duration) http.Handler {
	var once sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writePlain(w, http.StatusBadRequest, "Bad Request")
			return
		}
		if r.Host != expectedHost {
			writePlain(w, http.StatusBadRequest, "Invalid Host")
			return
		}
		if r.URL.Path != OidcCallbackPath {
			writePlain(w, http.StatusNotFound, "Not Found")
			return
		}
		query := r.URL.RawQuery
		if query == "" {
			// Health/visitor probe: render the waiting page without consuming
			// the single-use callback.
			writeHTML(w, http.StatusOK, oidcWaitingPage)
			return
		}

		params, err := parseOidcQuery(query)
		if err != nil {
			writeHTML(w, http.StatusBadRequest, oidcInvalidCallbackPage)
		}

		errorVal := params["error"]
		errorDesc := params["error_description"]
		if errorVal != "" {
			page := fmt.Sprintf(
				`<!DOCTYPE html><html><head><meta charset="utf-8"><title>AgentHub Login Failed</title>`+
					`<style>body{font-family:-apple-system,system-ui,sans-serif;display:flex;justify-content:center;align-items:center;height:100vh;margin:0;background:#1a0a0a;color:#eee}`+
					`h1{color:#f87171}p{color:#999}code{background:#2a1a1a;padding:2px 8px;border-radius:4px}</style></head>`+
					`<body><div style="text-align:center"><h1>Login Failed</h1>`+
					`<p><code>%s</code>%s</p>`+
					`<p>You may close this window and return to AgentHub Desktop.</p></div></body></html>`,
				html.EscapeString(errorVal),
				formatErrorDesc(errorDesc),
			)
			writeHTML(w, http.StatusOK, page)
			once.Do(func() {
				emit(OidcCallbackErrorEvent.Name(), OidcCallbackErrorPayload{
					Error:       errorVal,
					Description: errorDesc,
				})
			})
			go s.stopGeneration(gen)
			return
		}

		code := params["code"]
		state := params["state"]
		iss := params["iss"]
		if code == "" || state == "" || iss == "" {
			writeHTML(w, http.StatusBadRequest, oidcInvalidCallbackPage)
			once.Do(func() {
				emit(OidcCallbackErrorEvent.Name(), OidcCallbackErrorPayload{
					Error:       "invalid_callback",
					Description: "Missing code, state, or issuer in callback URL",
				})
			})
			go s.stopGeneration(gen)
			return
		}

		writeHTML(w, http.StatusOK, oidcSuccessPage)
		once.Do(func() {
			emit(OidcCallbackEvent.Name(), OidcCallbackPayload{
				Code:  code,
				State: state,
				Iss:   iss,
			})
		})
		// Bring the window to the foreground after successful callback.
		if s.onCallback != nil {
			go s.onCallback()
		}
		go s.stopGeneration(gen)
	})
}

func formatErrorDesc(desc string) string {
	if desc == "" {
		return ""
	}
	return ": " + html.EscapeString(desc)
}

// parseOidcQuery manually parses the callback query string with the same
// semantics as the historical Rust `url_decode` helper.
func parseOidcQuery(raw string) (map[string]string, error) {
	params := map[string]string{}
	for _, pair := range strings.Split(raw, "&") {
		key, value, _ := strings.Cut(pair, "=")
		decoded, err := urlDecode(value)
		if err != nil {
			return nil, err
		}
		params[key] = decoded
	}
	return params, nil
}

func urlDecode(s string) (string, error) {
	decoded, err := url.QueryUnescape(s)
	if err != nil {
		return "", err
	}
	return decoded, nil
}

func writePlain(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func writeHTML(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

const oidcWaitingPage = `<!DOCTYPE html><html><head><meta charset="utf-8"><title>AgentHub Callback</title></head><body><p>Waiting for OIDC callback...</p></body></html>`

const oidcInvalidCallbackPage = `<!DOCTYPE html><html><head><meta charset="utf-8"><title>AgentHub Error</title>` +
	`<style>body{font-family:-apple-system,system-ui,sans-serif;display:flex;justify-content:center;align-items:center;height:100vh;margin:0;background:#1a0a0a;color:#eee}` +
	`h1{color:#f87171}p{color:#999}</style></head>` +
	`<body><div style="text-align:center"><h1>Invalid Callback</h1>` +
	`<p>The callback URL is missing code, state, or issuer. Please try logging in again.</p></div></body></html>`

const oidcSuccessPage = `<!DOCTYPE html><html><head><meta charset="utf-8"><title>AgentHub Login</title>` +
	`<style>body{font-family:-apple-system,system-ui,sans-serif;display:flex;justify-content:center;align-items:center;height:100vh;margin:0;background:#0f0f0f;color:#eee}` +
	`svg{width:64px;height:64px;margin-bottom:16px}` +
	`h1{color:#4ade80;margin:0 0 8px}p{color:#999;margin:0}</style></head>` +
	`<body><div style="text-align:center">` +
	`<svg viewBox="0 0 24 24" fill="none" stroke="#4ade80" stroke-width="2"><path d="M22 11.08V12a10 10 0 1 1-5.93-9.14"/><polyline points="22 4 12 14.01 9 11.01"/></svg>` +
	`<h1>Callback Received</h1>` +
	`<p>AgentHub is verifying the sign-in. You may close this window and return to the app.</p></div></body></html>`

// ── SSRF-guarded Hub proxy ──────────────────────────────────────────────

// normalizedHTTPOrigin parses raw and returns its normalized HTTP(S) origin.
// Rejects non-HTTP(S) schemes, URL credentials, fragments and opaque origins.
func normalizedHTTPOrigin(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid URL: expected an absolute HTTP(S) URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("SSRF guard: only HTTP(S) Hub origins are allowed")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("SSRF guard: URL credentials are not allowed")
	}
	if parsed.Fragment != "" || strings.Contains(raw, "#") {
		return "", fmt.Errorf("SSRF guard: URL fragments are not allowed")
	}
	host := strings.ToLower(parsed.Host)
	if host == "" {
		return "", fmt.Errorf("SSRF guard: URL must have a network origin")
	}
	// Normalize default ports away so origin comparison is exact.
	if scheme == "http" && strings.HasSuffix(host, ":80") {
		host = strings.TrimSuffix(host, ":80")
	}
	if scheme == "https" && strings.HasSuffix(host, ":443") {
		host = strings.TrimSuffix(host, ":443")
	}
	return scheme + "://" + host, nil
}

func (s *OidcService) allowedHubProxyOrigin(origin string) bool {
	allowed := s.AllowedOrigins
	if allowed == nil {
		allowed = DefaultHubProxyOrigins
	}
	for _, candidate := range allowed {
		if candidate == origin {
			return true
		}
	}
	getenv := s.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	if configuredRaw := strings.TrimSpace(getenv("AGENTHUB_DESKTOP_HUB_ORIGIN")); configuredRaw != "" {
		if configured, err := normalizedHTTPOrigin(configuredRaw); err == nil && configured == origin {
			return true
		}
	}
	return false
}

// validateProxyURL validates a proxy target URL against the exact Hub-origin
// allowlist and returns the parsed URL.
func (s *OidcService) validateProxyURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid URL: expected an absolute HTTP(S) Hub URL")
	}
	origin, err := normalizedHTTPOrigin(raw)
	if err != nil {
		return nil, err
	}
	if !s.allowedHubProxyOrigin(origin) {
		return nil, fmt.Errorf("SSRF guard: Hub proxy target origin %s is not allowlisted", origin)
	}
	return parsed, nil
}

// ProxyHTTPPost proxies an HTTP POST through the Go host (respecting proxy
// env vars where WebView2 fetch does not). The URL is validated against the
// exact Hub-origin allowlist before any network request; redirects are never
// followed; request headers are filtered against AllowedRequestHeaders.
func (s *OidcService) ProxyHTTPPost(urlStr string, body string, headers map[string]string) ProxyHTTPResponse {
	resp, err := s.DoProxyHTTPPost(context.Background(), urlStr, body, headers)
	if err != nil {
		return ProxyHTTPResponse{Status: 0, Body: err.Error(), Headers: map[string]string{}}
	}
	return resp
}

// DoProxyHTTPPost is the error-returning proxy used by both the bound method
// and tests. It preserves every SSRF guard of the historical Rust command.
func (s *OidcService) DoProxyHTTPPost(ctx context.Context, rawURL, body string, headers map[string]string) (ProxyHTTPResponse, error) {
	validated, err := s.validateProxyURL(rawURL)
	if err != nil {
		return ProxyHTTPResponse{}, err
	}

	client := s.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, validated.String(), strings.NewReader(body))
	if err != nil {
		return ProxyHTTPResponse{}, fmt.Errorf("request failed: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		lower := strings.ToLower(key)
		if !AllowedRequestHeaders[lower] {
			continue
		}
		req.Header.Set(key, value)
	}

	resp, err := client.Do(req)
	if err != nil {
		return ProxyHTTPResponse{}, fmt.Errorf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		location := resp.Header.Get("Location")
		if location == "" {
			location = "<none>"
		}
		return ProxyHTTPResponse{}, fmt.Errorf(
			"redirect refused by SSRF guard (status %d, location %s); re-validate the target URL",
			resp.StatusCode, location,
		)
	}

	responseHeaders := map[string]string{}
	for key, values := range resp.Header {
		if len(values) == 0 {
			continue
		}
		responseHeaders[strings.ToLower(key)] = values[0]
	}
	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return ProxyHTTPResponse{}, fmt.Errorf("failed to read response body: %v", err)
	}
	return ProxyHTTPResponse{
		Status:  resp.StatusCode,
		Body:    string(rawBody),
		Headers: responseHeaders,
	}, nil
}

// MarshalProxyHeaders is a small helper used by tests to build deterministic
// JSON header maps.
func MarshalProxyHeaders(h map[string]string) string {
	b, _ := json.Marshal(h)
	return string(b)
}
