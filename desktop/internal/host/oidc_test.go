package host

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// ── SSRF guard: validateProxyURL ────────────────────────────────────────

func newTestOidc(t *testing.T, allowed []string) *OidcService {
	t.Helper()
	return &OidcService{
		AllowedOrigins: allowed,
		Getenv:         func(string) string { return "" },
		Emit:           func(string, any) {},
	}
}

func TestProxyURLAllowsCanonicalHubOrigin(t *testing.T) {
	s := newTestOidc(t, nil)
	parsed, err := s.validateProxyURL("https://hub.example.invalid/client/auth/me")
	if err != nil {
		t.Fatalf("expected canonical hub origin allowed: %v", err)
	}
	if got := parsed.Scheme + "://" + parsed.Host; got != "https://hub.example.invalid" {
		t.Fatalf("origin = %q", got)
	}
	if parsed.Path != "/client/auth/me" {
		t.Fatalf("path = %q", parsed.Path)
	}
}

func TestProxyURLAllowsLoopbackHub(t *testing.T) {
	s := newTestOidc(t, nil)
	parsed, err := s.validateProxyURL("http://127.0.0.1:8080/client/auth/me")
	if err != nil {
		t.Fatalf("expected loopback hub allowed: %v", err)
	}
	origin, err := normalizedHTTPOrigin(parsed.String())
	if err != nil || origin != "http://127.0.0.1:8080" {
		t.Fatalf("origin = %q err=%v", origin, err)
	}
}

func TestProxyURLAllowedOriginList(t *testing.T) {
	s := newTestOidc(t, nil)
	for _, raw := range []string{
		"http://localhost:8080/x",
		"http://127.0.0.1:8080/x",
		"https://hub.example.invalid/x",
	} {
		if _, err := s.validateProxyURL(raw); err != nil {
			t.Errorf("expected %s allowed: %v", raw, err)
		}
	}
}

func TestProxyURLBlocksUnlistedOrigins(t *testing.T) {
	s := newTestOidc(t, nil)
	cases := []string{
		"https://collector.example/upload",
		"https://api.example.invalid/v1/chat",
		"http://127.0.0.1:3210/v1/health", // local Edge port
		"http://169.254.169.254/latest/meta-data/",
		"https://10.0.0.1/admin",
		"https://192.168.1.1/admin",
		"https://172.16.0.1/admin",
		"https://[fd00::1]/admin",
		"https://0.0.0.0/",
		"http://127.0.0.1:8080.evil.example/x",           // prefix trick
		"http://" + "localhost:8080" + "@evil.example/x", // userinfo trick
	}
	for _, target := range cases {
		_, err := s.validateProxyURL(target)
		if err == nil {
			t.Errorf("expected %s blocked", target)
			continue
		}
		if !strings.Contains(err.Error(), "not allowlisted") && !strings.Contains(err.Error(), "credentials") && !strings.Contains(err.Error(), "invalid URL") {
			t.Errorf("%s: unexpected error %v", target, err)
		}
	}
}

func TestProxyURLBlocksUserinfo(t *testing.T) {
	s := newTestOidc(t, nil)
	_, err := s.validateProxyURL("https://foo@10.0.0.1/admin")
	if err == nil || !strings.Contains(err.Error(), "credentials") {
		t.Fatalf("expected credentials error, got %v", err)
	}
	_, err = s.validateProxyURL("https://" + "user" + ":" + "pass" + "@hub.example.invalid/x")
	if err == nil || !strings.Contains(err.Error(), "credentials") {
		t.Fatalf("expected credentials error for user:pass, got %v", err)
	}
}

func TestProxyURLBlocksNonHTTPSchemes(t *testing.T) {
	s := newTestOidc(t, nil)
	for _, target := range []string{
		"file:///etc/passwd",
		"ftp://127.0.0.1:8080/",
		"gopher://127.0.0.1:8080/",
		"javascript:alert(1)",
		"data:text/plain,hi",
	} {
		if _, err := s.validateProxyURL(target); err == nil {
			t.Errorf("expected %s blocked", target)
		}
	}
}

func TestProxyURLBlocksFragments(t *testing.T) {
	s := newTestOidc(t, nil)
	_, err := s.validateProxyURL("https://hub.example.invalid/client#fragment")
	if err == nil || !strings.Contains(err.Error(), "fragments") {
		t.Fatalf("expected fragments error, got %v", err)
	}
}

func TestProxyURLRejectsMissingScheme(t *testing.T) {
	s := newTestOidc(t, nil)
	_, err := s.validateProxyURL("127.0.0.1:8080/")
	if err == nil || !strings.Contains(err.Error(), "invalid URL") {
		t.Fatalf("expected invalid URL, got %v", err)
	}
	_, err = s.validateProxyURL("not a url at all")
	if err == nil || !strings.Contains(err.Error(), "invalid URL") {
		t.Fatalf("expected invalid URL, got %v", err)
	}
}

func TestProxyURLEnvOverrideAllowsConfiguredOriginOnly(t *testing.T) {
	s := &OidcService{
		AllowedOrigins: []string{},
		Getenv: func(key string) string {
			if key == "AGENTHUB_DESKTOP_HUB_ORIGIN" {
				return "https://hub.override.example"
			}
			return ""
		},
	}
	if _, err := s.validateProxyURL("https://hub.override.example/x"); err != nil {
		t.Fatalf("configured override should be allowed: %v", err)
	}
	if _, err := s.validateProxyURL("https://other.example/x"); err == nil {
		t.Fatalf("unrelated origin must stay blocked")
	}
	// An override with credentials or bad scheme must not be normalized.
	s2 := &OidcService{
		AllowedOrigins: []string{},
		Getenv: func(string) string {
			return "https://user@hub.override.example"
		},
	}
	if _, err := s2.validateProxyURL("https://hub.override.example/x"); err == nil {
		t.Fatalf("credentialed override must not allow")
	}
}

func TestProxyHTTPPostDisablesRedirects(t *testing.T) {
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer redirectTarget.Close()

	finalHits := 0
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, redirectTarget.URL, http.StatusFound)
			return
		}
		finalHits++
		w.WriteHeader(http.StatusOK)
	}))
	defer hub.Close()

	hubOrigin := strings.TrimSuffix(hub.URL, "/")
	s := newTestOidc(t, []string{hubOrigin})

	resp, err := s.DoProxyHTTPPost(context.Background(), hub.URL+"/redirect", `{"a":1}`, nil)
	if err == nil {
		t.Fatalf("expected redirect refusal, got status=%d body=%q", resp.Status, resp.Body)
	}
	if !strings.Contains(err.Error(), "redirect refused") {
		t.Fatalf("unexpected error: %v", err)
	}
	if finalHits != 0 {
		t.Fatalf("redirect target must not be fetched, hits=%d", finalHits)
	}
}

func TestProxyHTTPPostFiltersHeadersAndForwardsBody(t *testing.T) {
	var gotHeader http.Header
	var gotBody string
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Clone()
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":"OK","data":{"ok":true}}`)
	}))
	defer hub.Close()

	s := newTestOidc(t, []string{hub.URL})
	resp, err := s.DoProxyHTTPPost(context.Background(), hub.URL+"/client/auth/me", `{"hello":"world"}`, map[string]string{
		"Authorization":   "Bearer secret",
		"X-Request-Id":    "req-1",
		"X-Forwarded-For": "1.2.3.4",
		"Cookie":          "session=abc",
	})
	if err != nil {
		t.Fatalf("proxy failed: %v", err)
	}
	if resp.Status != 200 {
		t.Fatalf("status = %d", resp.Status)
	}
	if !strings.Contains(resp.Body, `"ok":true`) {
		t.Fatalf("body = %q", resp.Body)
	}
	if gotBody != `{"hello":"world"}` {
		t.Fatalf("forwarded body = %q", gotBody)
	}
	if gotHeader.Get("Authorization") != "Bearer secret" {
		t.Errorf("allowed Authorization header not forwarded")
	}
	if gotHeader.Get("X-Request-Id") != "req-1" {
		t.Errorf("allowed X-Request-Id header not forwarded")
	}
	if gotHeader.Get("X-Forwarded-For") != "" {
		t.Errorf("non-allowlisted X-Forwarded-For must be dropped")
	}
	if gotHeader.Get("Cookie") != "" {
		t.Errorf("non-allowlisted Cookie must be dropped")
	}
	if resp.Headers["content-type"] == "" {
		t.Errorf("response headers missing content-type: %v", resp.Headers)
	}
}

func TestProxyHTTPPostRejectsBeforeNetwork(t *testing.T) {
	s := newTestOidc(t, []string{"https://hub.example.invalid"})
	_, err := s.DoProxyHTTPPost(context.Background(), "http://169.254.169.254/latest/meta-data/", "", nil)
	if err == nil || !strings.Contains(err.Error(), "not allowlisted") {
		t.Fatalf("expected SSRF rejection, got %v", err)
	}
}

// ── OIDC callback server ────────────────────────────────────────────────

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

type eventRecorder struct {
	mu     sync.Mutex
	events []recordedEvent
	ch     chan recordedEvent
}

type recordedEvent struct {
	name    string
	payload any
}

func newEventRecorder() *eventRecorder {
	return &eventRecorder{ch: make(chan recordedEvent, 8)}
}

func (r *eventRecorder) emit(name string, payload any) {
	r.mu.Lock()
	r.events = append(r.events, recordedEvent{name, payload})
	r.mu.Unlock()
	select {
	case r.ch <- recordedEvent{name, payload}:
	default:
	}
}

func (r *eventRecorder) wait(t *testing.T, timeout time.Duration) recordedEvent {
	t.Helper()
	select {
	case ev := <-r.ch:
		return ev
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for event")
		return recordedEvent{}
	}
}

func startTestCallbackServer(t *testing.T, rec *eventRecorder) (*OidcService, int) {
	t.Helper()
	port := freePort(t)
	bind := fmt.Sprintf("127.0.0.1:%d", port)
	svc := &OidcService{
		BindAddr:        bind,
		Emit:            rec.emit,
		Getenv:          func(string) string { return "" },
		CallbackTimeout: time.Minute,
	}
	boundPort, err := svc.StartOidcCallbackServer(context.Background())
	if err != nil {
		t.Fatalf("start callback server: %v", err)
	}
	if boundPort != port {
		t.Fatalf("bound port = %d, want %d", boundPort, port)
	}
	t.Cleanup(svc.Stop)
	return svc, port
}

func doCallbackRequest(t *testing.T, port int, host, path string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("callback request: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func TestOidcCallbackValidEmitsEvent(t *testing.T) {
	rec := newEventRecorder()
	_, port := startTestCallbackServer(t, rec)

	resp, body := doCallbackRequest(t, port, fmt.Sprintf("127.0.0.1:%d", port),
		"/callback?code=code-1&state=state-1&iss="+url.QueryEscape("https://account.example"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%q", resp.StatusCode, body)
	}
	if !strings.Contains(body, "Callback Received") {
		t.Fatalf("unexpected body: %q", body)
	}
	ev := rec.wait(t, 2*time.Second)
	if ev.name != "oidc-callback" {
		t.Fatalf("event name = %q", ev.name)
	}
	payload, ok := ev.payload.(OidcCallbackPayload)
	if !ok {
		t.Fatalf("payload type = %T", ev.payload)
	}
	if payload.Code != "code-1" || payload.State != "state-1" || payload.Iss != "https://account.example" {
		t.Fatalf("payload = %+v", payload)
	}
}

func TestOidcCallbackMissingParamsReturns400AndEmitsError(t *testing.T) {
	rec := newEventRecorder()
	_, port := startTestCallbackServer(t, rec)

	resp, body := doCallbackRequest(t, port, fmt.Sprintf("127.0.0.1:%d", port), "/callback?code=only-code")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "Invalid Callback") {
		t.Fatalf("unexpected body: %q", body)
	}
	ev := rec.wait(t, 2*time.Second)
	if ev.name != "oidc-callback-error" {
		t.Fatalf("event name = %q", ev.name)
	}
	payload := ev.payload.(OidcCallbackErrorPayload)
	if payload.Error != "invalid_callback" {
		t.Fatalf("payload = %+v", payload)
	}
}

func TestOidcCallbackErrorResponseIsHTMLEscaped(t *testing.T) {
	rec := newEventRecorder()
	_, port := startTestCallbackServer(t, rec)

	resp, body := doCallbackRequest(t, port, fmt.Sprintf("127.0.0.1:%d", port),
		"/callback?error=%3Cscript%3Ealert(1)%3C/script%3E&error_description=%3Cb%3Ebad%3C/b%3E")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatalf("error value must be HTML-escaped, body=%q", body)
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("escaped error missing: %q", body)
	}
	if !strings.Contains(body, "&lt;b&gt;bad&lt;/b&gt;") {
		t.Fatalf("escaped description missing: %q", body)
	}
	ev := rec.wait(t, 2*time.Second)
	if ev.name != "oidc-callback-error" {
		t.Fatalf("event name = %q", ev.name)
	}
	payload := ev.payload.(OidcCallbackErrorPayload)
	if payload.Error != "<script>alert(1)</script>" {
		t.Fatalf("raw error payload = %q", payload.Error)
	}
}

func TestOidcCallbackWrongHostRejected(t *testing.T) {
	rec := newEventRecorder()
	_, port := startTestCallbackServer(t, rec)

	resp, body := doCallbackRequest(t, port, "evil.example",
		"/callback?code=c&state=s&iss=https%3A%2F%2Faccount.example")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if body != "Invalid Host" {
		t.Fatalf("body = %q", body)
	}
	select {
	case ev := <-rec.ch:
		t.Fatalf("wrong-host request must not emit events, got %+v", ev)
	default:
	}
}

func TestOidcCallbackWrongMethodAndPathRejected(t *testing.T) {
	rec := newEventRecorder()
	_, port := startTestCallbackServer(t, rec)

	// POST rejected.
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/callback", port), "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST status = %d", resp.StatusCode)
	}

	// Wrong path rejected.
	resp2, _ := doCallbackRequest(t, port, fmt.Sprintf("127.0.0.1:%d", port), "/other")
	if resp2.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong path status = %d", resp2.StatusCode)
	}
}

func TestOidcCallbackEmptyQueryServesWaitingPageWithoutConsuming(t *testing.T) {
	rec := newEventRecorder()
	_, port := startTestCallbackServer(t, rec)

	resp, body := doCallbackRequest(t, port, fmt.Sprintf("127.0.0.1:%d", port), "/callback")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "Waiting for OIDC callback") {
		t.Fatalf("body = %q", body)
	}
	// A subsequent real callback must still work.
	resp2, _ := doCallbackRequest(t, port, fmt.Sprintf("127.0.0.1:%d", port),
		"/callback?code=c&state=s&iss=https%3A%2F%2Faccount.example")
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("second callback status = %d", resp2.StatusCode)
	}
	rec.wait(t, 2*time.Second)
}

func TestOidcCallbackServerIsSingleUse(t *testing.T) {
	rec := newEventRecorder()
	_, port := startTestCallbackServer(t, rec)

	_, _ = doCallbackRequest(t, port, fmt.Sprintf("127.0.0.1:%d", port),
		"/callback?code=c&state=s&iss=https%3A%2F%2Faccount.example")
	rec.wait(t, 2*time.Second)

	// Wait for the server to close, then a second request must fail to connect.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/callback", port))
		if err != nil {
			return // closed as expected
		}
		_ = resp.Body.Close()
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("callback server should stop after one callback")
}

func TestCheckLoopbackReadinessAvailableThenBusy(t *testing.T) {
	ready := CheckLoopbackReadiness(DefaultOidcBindAddr)
	if !ready.Available {
		// The fixed port may be occupied by another test/process; report but
		// still verify the failure shape is honest.
		if ready.RedirectURI != nil || ready.Port != nil || ready.Error == nil {
			t.Fatalf("unavailable readiness shape invalid: %+v", ready)
		}
	} else {
		if ready.BindHost != "127.0.0.1" || ready.Port == nil || *ready.Port != 53682 {
			t.Fatalf("readiness = %+v", ready)
		}
		if ready.RedirectURI == nil || *ready.RedirectURI != "http://127.0.0.1:53682/callback" {
			t.Fatalf("redirect uri = %v", ready.RedirectURI)
		}
	}

	port := freePort(t)
	bind := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", bind)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	busy := CheckLoopbackReadiness(bind)
	if busy.Available || busy.Error == nil || busy.RedirectURI != nil {
		t.Fatalf("busy readiness = %+v", busy)
	}
	if !strings.Contains(*busy.Error, "failed to bind") {
		t.Fatalf("error = %q", *busy.Error)
	}
}

func TestOidcServiceStartTwiceStopsPrevious(t *testing.T) {
	rec := newEventRecorder()
	svc := &OidcService{
		BindAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		Emit:     rec.emit,
		Getenv:   func(string) string { return "" },
	}
	if _, err := svc.StartOidcCallbackServer(context.Background()); err != nil {
		t.Fatalf("first start: %v", err)
	}
	t.Cleanup(svc.Stop)
	if _, err := svc.StartOidcCallbackServer(context.Background()); err != nil {
		t.Fatalf("second start should rebind: %v", err)
	}
}

func TestOidcServiceStartFailsOnOccupiedPort(t *testing.T) {
	port := freePort(t)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	svc := &OidcService{
		BindAddr: fmt.Sprintf("127.0.0.1:%d", port),
		Emit:     func(string, any) {},
	}
	_, err = svc.StartOidcCallbackServer(context.Background())
	if err == nil || !strings.Contains(err.Error(), "failed to bind callback server") {
		t.Fatalf("expected bind failure, got %v", err)
	}
}
