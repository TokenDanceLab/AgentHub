package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestExistingDirValidation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "   ", filepath.Join(dir, "missing"), file} {
		if got, err := existingDir(bad); err == nil {
			t.Fatalf("existingDir(%q) accepted %q", bad, got)
		}
	}
	got, err := existingDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Clean(abs) {
		t.Fatalf("existingDir(%q) = %q, want %q", dir, got, abs)
	}
	if got, err := existingDir(" " + dir + " "); err == nil {
		t.Fatalf("surrounding whitespace silently changed the path: %q", got)
	}
}

func TestDirectoryCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "work space")
	for _, tc := range []struct {
		goos string
		want []string
	}{
		{"windows", []string{"explorer.exe", dir}},
		{"darwin", []string{"open", dir}},
		{"linux", []string{"xdg-open", dir}},
	} {
		cmd, err := directoryCommand(tc.goos, dir)
		if err != nil {
			t.Fatalf("%s: %v", tc.goos, err)
		}
		if !slices.Equal(cmd.Args, tc.want) {
			t.Fatalf("%s: args = %q, want %q", tc.goos, cmd.Args, tc.want)
		}
	}
}

func TestExistingFileValidation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	got, err := existingFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Clean(want) {
		t.Fatalf("existingFile(%q) = %q, want %q", file, got, want)
	}
	for _, bad := range []string{"", "   ", filepath.Join(dir, "missing"), dir, sub} {
		if got, err := existingFile(bad); err == nil {
			t.Fatalf("existingFile(%q) accepted %q", bad, got)
		}
	}

	insideLink := filepath.Join(dir, "alias.txt")
	if err := os.Symlink(file, insideLink); err == nil {
		if got, err := existingFile(insideLink); err != nil || got != filepath.Clean(want) {
			t.Fatalf("existingFile(alias) = %q %v", got, err)
		}
	}
	dirLink := filepath.Join(dir, "dirlink")
	if err := os.Symlink(sub, dirLink); err == nil {
		if got, err := existingFile(dirLink); err == nil {
			t.Fatalf("existingFile accepted directory symlink %q", got)
		}
	}
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(dir, "escape.txt")
	if err := os.Symlink(secret, escapeLink); err == nil {
		got, err := existingFile(escapeLink)
		if err != nil {
			t.Fatal(err)
		}
		realSecret, err := filepath.EvalSymlinks(secret)
		if err != nil {
			t.Fatal(err)
		}
		if got != filepath.Clean(realSecret) {
			t.Fatalf("existingFile(escape) = %q, want canonical %q", got, realSecret)
		}
	}
}

func TestFileCommand(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes & ;calc.exe.txt")
	for _, tc := range []struct {
		goos string
		want []string
	}{
		{"windows", []string{"rundll32.exe", "url.dll,FileProtocolHandler", file}},
		{"darwin", []string{"open", file}},
		{"linux", []string{"xdg-open", file}},
	} {
		cmd, err := fileCommand(tc.goos, file)
		if err != nil {
			t.Fatalf("%s: %v", tc.goos, err)
		}
		if !slices.Equal(cmd.Args, tc.want) {
			t.Fatalf("%s: args = %q, want %q", tc.goos, cmd.Args, tc.want)
		}
	}
}

func lookupOnly(available ...string) func(string) (string, error) {
	return func(name string) (string, error) {
		if slices.Contains(available, name) {
			return "/bin/" + name, nil
		}
		return "", os.ErrNotExist
	}
}

func TestTerminalCommandUsesPlatformLaunchers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "work space")
	cmd, err := terminalCommand("darwin", dir, lookupOnly("open"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cmd.Args, []string{"/bin/open", "-a", "Terminal", dir}) || cmd.Dir != dir {
		t.Fatalf("darwin terminal: args=%q dir=%q", cmd.Args, cmd.Dir)
	}

	cmd, err = terminalCommand("windows", dir, lookupOnly("wt.exe", "pwsh.exe", "powershell.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cmd.Args, []string{"/bin/wt.exe", "-d", dir}) || cmd.Dir != dir {
		t.Fatalf("windows terminal: args=%q dir=%q", cmd.Args, cmd.Dir)
	}

	cmd, err = terminalCommand("windows", dir, lookupOnly("pwsh.exe", "powershell.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cmd.Args, []string{"/bin/pwsh.exe", "-NoExit"}) || cmd.Dir != dir {
		t.Fatalf("windows terminal fallback: args=%q dir=%q", cmd.Args, cmd.Dir)
	}

	cmd, err = terminalCommand("linux", dir, lookupOnly("gnome-terminal", "xterm"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cmd.Args, []string{"/bin/gnome-terminal", "--working-directory", dir}) || cmd.Dir != dir {
		t.Fatalf("linux terminal: args=%q dir=%q", cmd.Args, cmd.Dir)
	}

	cmd, err = terminalCommand("linux", dir, lookupOnly("xterm"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cmd.Args, []string{"/bin/xterm"}) || cmd.Dir != dir {
		t.Fatalf("xterm fallback: args=%q dir=%q", cmd.Args, cmd.Dir)
	}

	if _, err := terminalCommand("linux", dir, lookupOnly()); err == nil {
		t.Fatal("expected an error without an installed terminal")
	}
}

func TestWindowsTerminalAvoidsSemicolonInjection(t *testing.T) {
	dir := `C:\workspace;calc.exe`
	cmd, err := terminalCommand("windows", dir, lookupOnly("wt.exe", "pwsh.exe", "powershell.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cmd.Args[0], "wt.exe") {
		t.Fatalf("Windows Terminal parsed a directory containing ';': %q", cmd.Args)
	}
	if !strings.Contains(cmd.Args[0], "pwsh.exe") || !slices.Equal(cmd.Args[1:], []string{"-NoExit"}) {
		t.Fatalf("unexpected PowerShell fallback: %q", cmd.Args)
	}
	if cmd.Dir != dir {
		t.Fatalf("fallback must pass the directory only via cmd.Dir, got %q", cmd.Dir)
	}
	for _, arg := range cmd.Args {
		if strings.Contains(arg, dir) {
			t.Fatalf("directory leaked into arguments: %q", cmd.Args)
		}
	}
}
