package host

import (
	"context"
	"errors"
	"testing"
)

func TestUpdaterDisabledReturnsEmpty(t *testing.T) {
	checked := false
	svc := NewUpdaterServiceWithHooks(
		func() bool { return false },
		func(context.Context) (string, error) { checked = true; return "9.9.9", nil },
		func(context.Context) error { return nil },
	)
	version, err := svc.CheckForUpdate(context.Background())
	if err != nil || version != nil {
		t.Fatalf("version=%v err=%v", version, err)
	}
	if checked {
		t.Fatalf("check hook must not run when disabled")
	}
	if err := svc.InstallUpdate(context.Background()); err != nil {
		t.Fatalf("install when disabled: %v", err)
	}
}

func TestUpdaterCheckReturnsAvailableVersion(t *testing.T) {
	svc := NewUpdaterServiceWithHooks(
		func() bool { return true },
		func(context.Context) (string, error) { return "1.2.3", nil },
		func(context.Context) error { return nil },
	)
	version, err := svc.CheckForUpdate(context.Background())
	if err != nil || version == nil || *version != "1.2.3" {
		t.Fatalf("version=%v err=%v", version, err)
	}
}

func TestUpdaterCheckPropagatesError(t *testing.T) {
	svc := NewUpdaterServiceWithHooks(
		func() bool { return true },
		func(context.Context) (string, error) { return "", errors.New("offline") },
		func(context.Context) error { return nil },
	)
	if _, err := svc.CheckForUpdate(context.Background()); err == nil || err.Error() != "offline" {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdaterInstallPropagatesError(t *testing.T) {
	svc := NewUpdaterServiceWithHooks(
		func() bool { return true },
		func(context.Context) (string, error) { return "1.2.3", nil },
		func(context.Context) error { return errors.New("signature mismatch") },
	)
	if err := svc.InstallUpdate(context.Background()); err == nil || err.Error() != "signature mismatch" {
		t.Fatalf("err = %v", err)
	}
}
