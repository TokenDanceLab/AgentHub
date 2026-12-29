package host

import (
	"context"
	"strings"
	"testing"
)

func TestValidateExternalURLAllowsHTTPAndHTTPS(t *testing.T) {
	for _, raw := range []string{
		"https://example.com/path?q=1",
		"http://127.0.0.1:8080/callback",
		"https://id.example/authorize?state=abc#frag",
	} {
		got, err := ValidateExternalURL(raw)
		if err != nil || got != strings.TrimSpace(raw) {
			t.Errorf("ValidateExternalURL(%q) = %q, %v", raw, got, err)
		}
	}
}

func TestValidateExternalURLRejectsDangerousSchemes(t *testing.T) {
	cases := []string{
		"",
		"   ",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox",
		"ftp://example.com",
		"smb://server/share",
		"chrome://settings",
		"https://example.com/a\r\nSet-Cookie: x",
		"https://" + "user" + ":" + "pass" + "@example.com",
		"http://",
		"https:///nohost",
		"not a url",
	}
	for _, raw := range cases {
		if _, err := ValidateExternalURL(raw); err == nil {
			t.Errorf("ValidateExternalURL(%q) should fail", raw)
		}
	}
}

func TestOpenExternalURLOnlyOpensValidatedURL(t *testing.T) {
	var opened []string
	svc := NewShellService(ShellOptions{
		OpenExternal: func(target string) error {
			opened = append(opened, target)
			return nil
		},
	})
	if err := svc.OpenExternalURL(context.Background(), "https://id.example/authorize"); err != nil {
		t.Fatalf("open: %v", err)
	}
	if len(opened) != 1 || opened[0] != "https://id.example/authorize" {
		t.Fatalf("opened = %v", opened)
	}
	if err := svc.OpenExternalURL(context.Background(), "file:///etc/passwd"); err == nil {
		t.Fatalf("file scheme must be rejected")
	}
	if len(opened) != 1 {
		t.Fatalf("invalid URL must not reach opener: %v", opened)
	}
}

func TestConfirmDialogReturnsUserChoice(t *testing.T) {
	var got ConfirmDialogOptions
	svc := NewShellService(ShellOptions{
		Confirm: func(opts ConfirmDialogOptions) (bool, error) {
			got = opts
			return true, nil
		},
	})
	ok, err := svc.ConfirmDialog(context.Background(), ConfirmDialogOptions{
		Title: "Update", Message: "Install v9?", Kind: "info", OKLabel: "Install", CancelLabel: "Later",
	})
	if err != nil || !ok {
		t.Fatalf("confirm = %v err=%v", ok, err)
	}
	if got.Title != "Update" || got.OKLabel != "Install" {
		t.Fatalf("opts = %+v", got)
	}
}

func TestSetTrayLabelsAppliesDefaults(t *testing.T) {
	var captured TrayLabels
	svc := NewShellService(ShellOptions{
		SetTrayLabels: func(l TrayLabels) error {
			captured = l
			return nil
		},
	})
	if err := svc.SetTrayLabels(TrayLabels{Show: "显示", Hide: "隐藏", Quit: "退出"}); err != nil {
		t.Fatalf("set labels: %v", err)
	}
	if captured.Show != "显示" || captured.Hide != "隐藏" || captured.Quit != "退出" {
		t.Fatalf("captured = %+v", captured)
	}
	if captured.StartEdge != "Start Edge" || captured.StopEdge != "Stop Edge" || captured.Tooltip != "AgentHub Desktop" {
		t.Fatalf("defaults not applied: %+v", captured)
	}
}

type fakeWindowOps struct {
	minimized   int
	maximized   int
	closed      int
	focused     int
}

func (f *fakeWindowOps) Minimize()       { f.minimized++ }
func (f *fakeWindowOps) ToggleMaximize() { f.maximized++ }
func (f *fakeWindowOps) Close()          { f.closed++ }
func (f *fakeWindowOps) Focus()          { f.focused++ }
func (f *fakeWindowOps) Show()           {}
func (f *fakeWindowOps) Hide()           {}

func TestShellWindowControlsDelegate(t *testing.T) {
	ops := &fakeWindowOps{}
	svc := NewShellService(ShellOptions{WindowOps: ops})
	ctx := context.Background()
	if err := svc.MinimizeWindow(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.ToggleMaximizeWindow(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.CloseWindow(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.FocusWindow(ctx); err != nil {
		t.Fatal(err)
	}
	if ops.minimized != 1 || ops.maximized != 1 || ops.closed != 1 || ops.focused != 1 {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestShellWindowControlsFailWithoutWindow(t *testing.T) {
	svc := NewShellService(ShellOptions{})
	if err := svc.MinimizeWindow(context.Background()); err == nil {
		t.Fatalf("expected error without window")
	}
}
