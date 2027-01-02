package harness

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func executableName() string {
	if runtime.GOOS == "windows" {
		return "tokendance.exe"
	}
	return "tokendance"
}

func writeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("runner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func withHostExecutable(t *testing.T, dir string) {
	t.Helper()
	previous := hostExecutable
	hostExecutable = func() (string, error) { return filepath.Join(dir, "agenthub"), nil }
	t.Cleanup(func() { hostExecutable = previous })
}

// withHome points the official install directory at an empty temporary home.
func withHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func installDirOf(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, ".tokendance", "bin")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func tokenDanceProfile(t *testing.T) domain.HarnessProfile {
	t.Helper()
	p, ok := NewRegistry(BuiltInProfiles()).Get("tokendance-code")
	if !ok {
		t.Fatal("missing tokendance-code profile")
	}
	return p
}

func TestResolveProfileCommandOrder(t *testing.T) {
	profile := tokenDanceProfile(t)
	home := withHome(t)
	pathDir, hostDir := t.TempDir(), t.TempDir()
	onPath := writeExecutable(t, pathDir, executableName())
	installed := writeExecutable(t, installDirOf(t, home), executableName())
	sidecar := writeExecutable(t, hostDir, executableName())
	withHostExecutable(t, hostDir)

	t.Setenv("PATH", pathDir)
	if exe, args, err := ResolveProfileCommand(profile, ""); err != nil || exe != onPath || !slices.Equal(args, []string{"acp"}) {
		t.Fatalf("PATH lookup = %q %v %v, want %q", exe, args, err, onPath)
	}

	explicit := writeExecutable(t, t.TempDir(), executableName())
	profile.Executable = explicit
	if exe, _, err := ResolveProfileCommand(profile, ""); err != nil || exe != explicit {
		t.Fatalf("explicit path = %q %v, want %q", exe, err, explicit)
	}
	profile.Executable = "tokendance"
	profile.Args = []string{"acp", "--offline"}
	if _, args, err := ResolveProfileCommand(profile, ""); err != nil || !slices.Equal(args, []string{"acp", "--offline"}) {
		t.Fatalf("argv = %v %v", args, err)
	}

	t.Setenv("PATH", t.TempDir())
	if exe, _, err := ResolveProfileCommand(profile, ""); err != nil || exe != installed {
		t.Fatalf("install directory lookup = %q %v, want %q", exe, err, installed)
	}
	if err := os.Remove(installed); err != nil {
		t.Fatal(err)
	}
	if exe, _, err := ResolveProfileCommand(profile, ""); err != nil || exe != sidecar {
		t.Fatalf("sidecar lookup = %q %v, want %q", exe, err, sidecar)
	}
}

func TestResolveProfileCommandRejectsRelativePath(t *testing.T) {
	profile := tokenDanceProfile(t)
	withHome(t)
	withHostExecutable(t, t.TempDir())
	t.Setenv("PATH", t.TempDir())

	dir := t.TempDir()
	rel := filepath.Join("tools", executableName())
	if err := os.MkdirAll(filepath.Join(dir, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, filepath.Join(dir, "tools"), executableName())
	t.Chdir(dir)

	// The file exists relative to the working directory, so only the
	// absolute-path requirement can keep it from being launched.
	profile.Executable = rel
	if exe, _, err := ResolveProfileCommand(profile, ""); err == nil || exe != "" {
		t.Fatalf("relative executable resolved to %q", exe)
	}
	custom := profile
	custom.ID = "custom-acp"
	if exe, _, err := ResolveProfileCommand(custom, ""); err == nil || exe != "" {
		t.Fatalf("custom profile resolved relative path to %q", exe)
	}
	profile.Executable = "." + string(filepath.Separator) + rel
	custom.Executable = profile.Executable
	if exe, _, err := ResolveProfileCommand(profile, ""); err == nil || exe != "" {
		t.Fatalf("dot-relative executable resolved to %q", exe)
	}
	if exe, _, err := ResolveProfileCommand(custom, ""); err == nil || exe != "" {
		t.Fatalf("custom profile resolved dot-relative path to %q", exe)
	}
}

func TestResolveProfileCommandOfficialLocationsAreFirstPartyOnly(t *testing.T) {
	home := withHome(t)
	hostDir := t.TempDir()
	installed := writeExecutable(t, installDirOf(t, home), executableName())
	sidecar := writeExecutable(t, hostDir, executableName())
	withHostExecutable(t, hostDir)
	t.Setenv("PATH", t.TempDir())

	custom := domain.HarnessProfile{ID: "custom-acp", Protocol: "acp", Executable: "tokendance", Args: []string{"acp"}}
	if exe, _, err := ResolveProfileCommand(custom, ""); err == nil || exe == installed || exe == sidecar {
		t.Fatalf("custom profile resolved to an official location: %q %v", exe, err)
	}
	profile := tokenDanceProfile(t)
	profile.Executable = filepath.Join("tools", executableName())
	if exe, _, err := ResolveProfileCommand(profile, ""); err == nil || exe == installed || exe == sidecar {
		t.Fatalf("path-qualified profile fell back to an official location: %q %v", exe, err)
	}
}

func TestResolveProfileCommandRejectsWorkingDirectoryAndWorkspace(t *testing.T) {
	profile := tokenDanceProfile(t)
	withHome(t)
	withHostExecutable(t, t.TempDir())

	t.Run("working directory", func(t *testing.T) {
		dir := t.TempDir()
		planted := writeExecutable(t, dir, executableName())
		t.Setenv("PATH", dir)
		t.Chdir(dir)
		if exe, _, err := ResolveProfileCommand(profile, ""); err == nil || exe != "" {
			t.Fatalf("resolved %q from the process working directory", exe)
		}
		// The same lookup without the first-party policy still finds it, which
		// proves the rejection comes from the policy and not from a missing file.
		custom := profile
		custom.ID = "custom-acp"
		if exe, _, err := ResolveProfileCommand(custom, ""); err != nil || exe != planted {
			t.Fatalf("custom profile lookup = %q %v, want %q", exe, err, planted)
		}
	})

	t.Run("workspace", func(t *testing.T) {
		workspace := t.TempDir()
		planted := writeExecutable(t, workspace, executableName())
		t.Setenv("PATH", workspace)
		if exe, _, err := ResolveProfileCommand(profile, workspace); err == nil || exe != "" {
			t.Fatalf("resolved %q from the workspace", exe)
		}
		if exe, _, err := ResolveProfileCommand(profile, ""); err != nil || exe != planted {
			t.Fatalf("lookup without a workspace = %q %v, want %q", exe, err, planted)
		}
	})

	t.Run("workspace subdirectory", func(t *testing.T) {
		workspace := t.TempDir()
		bin := filepath.Join(workspace, "node_modules", ".bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		writeExecutable(t, bin, executableName())
		t.Setenv("PATH", bin)
		if exe, _, err := ResolveProfileCommand(profile, workspace); err == nil || exe != "" {
			t.Fatalf("resolved %q from inside the workspace", exe)
		}
	})

	t.Run("symlink into workspace", func(t *testing.T) {
		workspace, outside := t.TempDir(), t.TempDir()
		target := writeExecutable(t, workspace, executableName())
		link := filepath.Join(outside, executableName())
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Setenv("PATH", outside)
		if exe, _, err := ResolveProfileCommand(profile, workspace); err == nil || exe != "" {
			t.Fatalf("resolved %q through a symlink into the workspace", exe)
		}
	})

	t.Run("sibling directory is not the workspace", func(t *testing.T) {
		parent := t.TempDir()
		workspace, sibling := filepath.Join(parent, "repo"), filepath.Join(parent, "repo-tools")
		for _, dir := range []string{workspace, sibling} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		tool := writeExecutable(t, sibling, executableName())
		t.Setenv("PATH", sibling)
		if exe, _, err := ResolveProfileCommand(profile, workspace); err != nil || exe != tool {
			t.Fatalf("lookup = %q %v, want %q", exe, err, tool)
		}
	})
}

// The official install directory is a fixed product location, not a PATH entry,
// so it stays usable even when the home directory is the working directory.
func TestResolveProfileCommandInstallDirectoryIsNotConfined(t *testing.T) {
	profile := tokenDanceProfile(t)
	home := withHome(t)
	withHostExecutable(t, t.TempDir())
	installed := writeExecutable(t, installDirOf(t, home), executableName())
	writeExecutable(t, home, executableName())
	t.Setenv("PATH", home)
	t.Chdir(home)

	if exe, _, err := ResolveProfileCommand(profile, home); err != nil || exe != installed {
		t.Fatalf("lookup = %q %v, want %q", exe, err, installed)
	}
}

func TestSidecarDir(t *testing.T) {
	for _, tc := range []struct{ host, want string }{
		{filepath.Join("opt", "agenthub", "agenthub"), filepath.Join("opt", "agenthub")},
		{filepath.Join("Applications", "AgentHub.app", "Contents", "MacOS", "agenthub-desktop"), filepath.Join("Applications", "AgentHub.app")},
		{filepath.Join("Applications", "MacOS", "agenthub-desktop"), filepath.Join("Applications", "MacOS")},
	} {
		if got := sidecarDirFor(tc.host); got != tc.want {
			t.Errorf("sidecarDirFor(%q) = %q, want %q", tc.host, got, tc.want)
		}
	}
}
