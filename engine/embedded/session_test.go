package embedded_test

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
)

func pairCookieFor(t *testing.T, inst *embedded.Instance) *http.Cookie {
	t.Helper()
	_, loginURL, _, err := inst.IssuePairCode()
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	resp, err := client.Get(loginURL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound || len(resp.Cookies()) != 1 {
		t.Fatalf("callback status=%d cookies=%d", resp.StatusCode, len(resp.Cookies()))
	}
	return resp.Cookies()[0]
}

func cookieSnapshotStatus(t *testing.T, inst *embedded.Instance, cookie *http.Cookie) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, inst.URL()+"/api/v1/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func stopEmbedded(t *testing.T, inst *embedded.Instance) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := inst.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

func TestEmbeddedSessionSurvivesRestart(t *testing.T) {
	dataDir := t.TempDir()
	first, err := embedded.Start(t.Context(), embedded.Options{DataDir: dataDir, Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	cookie := pairCookieFor(t, first)
	if status := cookieSnapshotStatus(t, first, cookie); status != http.StatusOK {
		t.Fatalf("fresh cookie status = %d, want 200", status)
	}
	keyPath := filepath.Join(dataDir, "session.key")
	rawKey, err := os.ReadFile(keyPath)
	if err != nil || len(rawKey) != 32 {
		t.Fatalf("session.key: len=%d err=%v", len(rawKey), err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(keyPath)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("session.key mode = %v, want 0600 (err=%v)", info.Mode().Perm(), err)
		}
	}
	stopEmbedded(t, first)

	second, err := embedded.Start(t.Context(), embedded.Options{DataDir: dataDir, Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = second.Shutdown(ctx)
	})
	if status := cookieSnapshotStatus(t, second, cookie); status != http.StatusOK {
		t.Fatalf("cookie rejected after embedded restart: %d", status)
	}
	rawCookie, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(rawCookie) != 32 {
		t.Fatalf("unexpected cookie payload %q (%v)", cookie.Value, err)
	}
	rawCookie[20] ^= 0x01
	tampered := &http.Cookie{Name: cookie.Name, Value: base64.RawURLEncoding.EncodeToString(rawCookie)}
	if status := cookieSnapshotStatus(t, second, tampered); status != http.StatusUnauthorized {
		t.Fatalf("tampered cookie status = %d, want 401", status)
	}
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	stopEmbedded(t, second)

	third, err := embedded.Start(t.Context(), embedded.Options{DataDir: dataDir, Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = third.Shutdown(ctx)
	})
	if status := cookieSnapshotStatus(t, third, cookie); status != http.StatusUnauthorized {
		t.Fatalf("cookie after deleting session.key status = %d, want 401", status)
	}
	regenerated, err := os.ReadFile(keyPath)
	if err != nil || len(regenerated) != 32 {
		t.Fatalf("regenerated session.key: len=%d err=%v", len(regenerated), err)
	}
	if status := cookieSnapshotStatus(t, third, pairCookieFor(t, third)); status != http.StatusOK {
		t.Fatalf("fresh cookie after key regeneration status = %d, want 200", status)
	}
}

func TestEmbeddedDemoUsesEphemeralSessionKey(t *testing.T) {
	demo, err := embedded.StartDemo(t.Context(), embedded.DemoOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = demo.Shutdown(nil) })
	if _, err := os.Stat(filepath.Join(demo.DataDir, "session.key")); !os.IsNotExist(err) {
		t.Fatalf("demo persisted a session key: %v", err)
	}
}
