package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type envService struct {
	*fakeService
	envID string
}

func (e *envService) GetHealth(context.Context) (domain.HealthStatus, error) {
	return domain.HealthStatus{OK: true, EnvironmentID: e.envID, Epoch: 1, Seq: 7}, nil
}

func startWithService(t *testing.T, svc domain.EngineService, opts Options) *loopback {
	t.Helper()
	s, err := New(svc, opts)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve() }()
	client := &http.Client{
		Transport:     &http.Transport{},
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(func() {
		client.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.Shutdown(ctx); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return &loopback{s, "http://" + s.Addr(), client}
}

func pairCookie(t *testing.T, l *loopback) *http.Cookie {
	t.Helper()
	code, _ := l.IssuePairCode()
	resp, _ := l.do(t, l.request(t, "GET", "/auth/callback?code="+code, ""), 302, "")
	return resp.Cookies()[0]
}

func snapshotStatus(t *testing.T, l *loopback, cookie *http.Cookie) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, l.url+"/api/v1/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := l.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func sessionCookieWithValue(value string) *http.Cookie {
	return &http.Cookie{Name: sessionCookie, Value: value}
}

func TestPersistentSessionSurvivesRestart(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "session.key")
	first := startWithService(t, &fakeService{}, Options{SessionKeyPath: keyPath})
	cookie := pairCookie(t, first)
	if cookie.MaxAge != int(sessionTTL/time.Second) || cookie.Expires.IsZero() ||
		cookie.Expires.Before(time.Now().Add(sessionTTL-time.Minute)) || cookie.Expires.After(time.Now().Add(sessionTTL+time.Minute)) {
		t.Fatalf("unexpected cookie expiry: MaxAge=%d Expires=%v", cookie.MaxAge, cookie.Expires)
	}
	raw, err := os.ReadFile(keyPath)
	if err != nil || len(raw) != sessionKeySize {
		t.Fatalf("session key file: len=%d err=%v", len(raw), err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(keyPath)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("session key mode = %v, want 0600 (err=%v)", info.Mode().Perm(), err)
		}
	}
	if status := snapshotStatus(t, first, cookie); status != 200 {
		t.Fatalf("fresh cookie status = %d, want 200", status)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := first.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}

	restarted := startWithService(t, &fakeService{}, Options{SessionKeyPath: keyPath})
	if status := snapshotStatus(t, restarted, cookie); status != 200 {
		t.Fatalf("cookie rejected after restart with same session.key: %d", status)
	}
	// Existing key material is reused rather than rotated on startup.
	again, err := os.ReadFile(keyPath)
	if err != nil || !bytes.Equal(again, raw) {
		t.Fatal("session key changed across restart")
	}
	// CSRF protection is unchanged for signed cookies.
	req := restarted.request(t, "POST", "/api/v1/projects", `{"workspace_root":"repo"}`)
	req.AddCookie(cookie)
	restarted.do(t, req, 403, "CSRF_REQUIRED")
	req = restarted.request(t, "POST", "/api/v1/projects", `{"workspace_root":"repo"}`)
	req.AddCookie(cookie)
	req.Header.Set("Origin", restarted.url)
	req.Header.Set("X-AgentHub-CSRF", "1")
	restarted.do(t, req, 201, "")
}

func TestSessionCookieTamperingAndExpiry(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "session.key")
	l := startWithService(t, &fakeService{}, Options{SessionKeyPath: keyPath})
	cookie := pairCookie(t, l)
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(raw) != sessionValueSize {
		t.Fatalf("unexpected cookie payload: %q", cookie.Value)
	}
	for _, idx := range []int{0, 7, 8, 15, 16, 31} {
		tampered := append([]byte(nil), raw...)
		tampered[idx] ^= 0x01
		value := base64.RawURLEncoding.EncodeToString(tampered)
		if status := snapshotStatus(t, l, sessionCookieWithValue(value)); status != 401 {
			t.Fatalf("tampered byte %d status = %d, want 401", idx, status)
		}
	}
	for _, value := range []string{"", "not-a-cookie", base64.RawURLEncoding.EncodeToString(raw[:31]), base64.RawURLEncoding.EncodeToString(append(raw, 0))} {
		if status := snapshotStatus(t, l, sessionCookieWithValue(value)); status != 401 {
			t.Fatalf("malformed cookie %q status = %d, want 401", value, status)
		}
	}

	expired, err := l.signedSession(t.Context(), time.Now().Add(-sessionTTL-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if status := snapshotStatus(t, l, sessionCookieWithValue(expired)); status != 401 {
		t.Fatalf("expired cookie status = %d, want 401", status)
	}
	// Expiry is authenticated: extending the timestamp without the key fails.
	expiredRaw, _ := base64.RawURLEncoding.DecodeString(expired)
	expiredRaw[7] = 0xff
	if status := snapshotStatus(t, l, sessionCookieWithValue(base64.RawURLEncoding.EncodeToString(expiredRaw))); status != 401 {
		t.Fatalf("forged expiry status = %d, want 401", status)
	}
}

func TestSessionCookieKeyRotationAndDeletion(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "session.key")
	first := startWithService(t, &fakeService{}, Options{SessionKeyPath: keyPath})
	old := pairCookie(t, first)

	rotated := make([]byte, sessionKeySize)
	if _, err := rand.Read(rotated); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, rotated, 0o600); err != nil {
		t.Fatal(err)
	}
	second := startWithService(t, &fakeService{}, Options{SessionKeyPath: keyPath})
	if status := snapshotStatus(t, second, old); status != 401 {
		t.Fatalf("cookie after key rotation status = %d, want 401", status)
	}
	fresh := pairCookie(t, second)
	if status := snapshotStatus(t, second, fresh); status != 200 {
		t.Fatalf("fresh cookie after rotation status = %d, want 200", status)
	}

	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	third := startWithService(t, &fakeService{}, Options{SessionKeyPath: keyPath})
	if status := snapshotStatus(t, third, fresh); status != 401 {
		t.Fatalf("cookie after key deletion status = %d, want 401", status)
	}
	regenerated, err := os.ReadFile(keyPath)
	if err != nil || len(regenerated) != sessionKeySize || bytes.Equal(regenerated, rotated) {
		t.Fatalf("session key was not regenerated cleanly: len=%d err=%v", len(regenerated), err)
	}
	if status := snapshotStatus(t, third, pairCookie(t, third)); status != 200 {
		t.Fatalf("fresh cookie after key deletion status = %d, want 200", status)
	}
}

func TestSessionCookieBoundToEnvironment(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "session.key")
	one := startWithService(t, &envService{fakeService: &fakeService{}, envID: "env-1"}, Options{SessionKeyPath: keyPath})
	other := startWithService(t, &envService{fakeService: &fakeService{}, envID: "env-2"}, Options{SessionKeyPath: keyPath})
	cookieOne := pairCookie(t, one)
	cookieOther := pairCookie(t, other)
	if status := snapshotStatus(t, one, cookieOne); status != 200 {
		t.Fatalf("env-1 cookie on env-1 status = %d, want 200", status)
	}
	if status := snapshotStatus(t, other, cookieOne); status != 401 {
		t.Fatalf("env-1 cookie on env-2 status = %d, want 401", status)
	}
	if status := snapshotStatus(t, other, cookieOther); status != 200 {
		t.Fatalf("env-2 cookie on env-2 status = %d, want 200", status)
	}
	if status := snapshotStatus(t, one, cookieOther); status != 401 {
		t.Fatalf("env-2 cookie on env-1 status = %d, want 401", status)
	}
}

func TestEphemeralSessionRejectsCrossInstanceCookies(t *testing.T) {
	first := startWithService(t, &fakeService{}, Options{})
	second := startWithService(t, &fakeService{}, Options{})
	cookie := pairCookie(t, first)
	if status := snapshotStatus(t, first, cookie); status != 200 {
		t.Fatalf("ephemeral cookie on issuing server status = %d, want 200", status)
	}
	if status := snapshotStatus(t, second, cookie); status != 401 {
		t.Fatalf("ephemeral cookie on another server status = %d, want 401", status)
	}
}

func TestCorruptSessionKeyRejected(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "session.key")
	if err := os.WriteFile(keyPath, []byte("too-short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := New(&fakeService{}, Options{SessionKeyPath: keyPath}); err == nil {
		_ = s.Shutdown(context.Background())
		t.Fatal("accepted truncated session key")
	} else if !strings.Contains(err.Error(), "32 bytes") {
		t.Fatalf("unexpected error: %v", err)
	}
}
