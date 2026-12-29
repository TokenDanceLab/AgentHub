package host

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAuthStoreAccessTokenCRUD(t *testing.T) {
	store := NewMemorySecretStore()
	svc := NewAuthStoreService(store)

	got, err := svc.ReadHubAccessToken(context.Background())
	if err != nil || got != nil {
		t.Fatalf("empty read = %v err=%v", got, err)
	}
	if err := svc.StoreHubAccessToken("access-secret"); err != nil {
		t.Fatalf("store: %v", err)
	}
	got, err = svc.ReadHubAccessToken(context.Background())
	if err != nil || got == nil || *got != "access-secret" {
		t.Fatalf("read = %v err=%v", got, err)
	}
	if err := svc.ClearHubAccessToken(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	got, err = svc.ReadHubAccessToken(context.Background())
	if err != nil || got != nil {
		t.Fatalf("after clear = %v err=%v", got, err)
	}
	// Clearing again is a no-op (missing entry is not an error).
	if err := svc.ClearHubAccessToken(); err != nil {
		t.Fatalf("second clear: %v", err)
	}
}

func TestAuthStoreRefreshTokenCRUDAndIsolation(t *testing.T) {
	store := NewMemorySecretStore()
	svc := NewAuthStoreService(store)

	if err := svc.StoreHubRefreshToken("refresh-secret"); err != nil {
		t.Fatalf("store refresh: %v", err)
	}
	if err := svc.StoreHubAccessToken("access-secret"); err != nil {
		t.Fatalf("store access: %v", err)
	}
	refresh, err := svc.ReadHubRefreshToken(context.Background())
	if err != nil || refresh == nil || *refresh != "refresh-secret" {
		t.Fatalf("refresh = %v err=%v", refresh, err)
	}
	access, err := svc.ReadHubAccessToken(context.Background())
	if err != nil || access == nil || *access != "access-secret" {
		t.Fatalf("access = %v err=%v", access, err)
	}
	// Clearing refresh must not clear access.
	if err := svc.ClearHubRefreshToken(); err != nil {
		t.Fatalf("clear refresh: %v", err)
	}
	refresh, _ = svc.ReadHubRefreshToken(context.Background())
	access, _ = svc.ReadHubAccessToken(context.Background())
	if refresh != nil || access == nil || *access != "access-secret" {
		t.Fatalf("isolation broken refresh=%v access=%v", refresh, access)
	}
}

func TestAuthStoreRejectsEmptyTokens(t *testing.T) {
	svc := NewAuthStoreService(NewMemorySecretStore())
	if err := svc.StoreHubRefreshToken("   "); err == nil || !strings.Contains(err.Error(), "refresh token must not be empty") {
		t.Fatalf("err = %v", err)
	}
	if err := svc.StoreHubAccessToken(""); err == nil || !strings.Contains(err.Error(), "access token must not be empty") {
		t.Fatalf("err = %v", err)
	}
}

func TestAuthStorePropagatesBackendErrors(t *testing.T) {
	store := NewMemorySecretStore()
	store.failSet = errors.New("locked")
	store.failGet = errors.New("locked")
	store.failDel = errors.New("locked")
	svc := NewAuthStoreService(store)

	if err := svc.StoreHubAccessToken("a"); err == nil || !strings.Contains(err.Error(), "credential store write failed: locked") {
		t.Fatalf("write err = %v", err)
	}
	if _, err := svc.ReadHubAccessToken(context.Background()); err == nil || !strings.Contains(err.Error(), "credential store read failed: locked") {
		t.Fatalf("read err = %v", err)
	}
	if err := svc.ClearHubAccessToken(); err == nil || !strings.Contains(err.Error(), "credential store delete failed: locked") {
		t.Fatalf("delete err = %v", err)
	}
}

func TestCredentialStoreReadiness(t *testing.T) {
	ok := NewAuthStoreService(NewMemorySecretStore()).CredentialStoreReadiness()
	if !ok.Available || ok.Service != "com.agenthub.desktop" || ok.Error != nil {
		t.Fatalf("ok readiness = %+v", ok)
	}
	// Token usernames must not appear in readiness payload.
	if ok.Service == hubRefreshTokenUser || ok.Service == hubAccessTokenUser {
		t.Fatalf("readiness leaked token user: %q", ok.Service)
	}

	bad := NewMemorySecretStore()
	bad.failGet = errors.New("credential store unavailable")
	unavailable := NewAuthStoreService(bad).CredentialStoreReadiness()
	if unavailable.Available || unavailable.Service != "com.agenthub.desktop" || unavailable.Error == nil {
		t.Fatalf("unavailable readiness = %+v", unavailable)
	}
	if !strings.Contains(*unavailable.Error, "credential store unavailable") {
		t.Fatalf("error = %q", *unavailable.Error)
	}
}

func TestCredentialStoreReadinessFromResult(t *testing.T) {
	ok := CredentialStoreReadinessFromResult(nil)
	if !ok.Available || ok.Error != nil {
		t.Fatalf("ok = %+v", ok)
	}
	bad := CredentialStoreReadinessFromResult(errors.New("credential store unavailable"))
	if bad.Available || bad.Error == nil || *bad.Error != "credential store unavailable" {
		t.Fatalf("bad = %+v", bad)
	}
}
