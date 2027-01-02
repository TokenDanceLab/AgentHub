package harness

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fixtureRequestBudget ends a test on its own terms. A regression that removes
// a bound in the installer must fail the test, not hang it or exhaust memory.
const fixtureRequestBudget = 40

// releaseFixture serves the official release contract in memory: the API
// metadata, a 302 from github.com to the asset host, checksums.txt and the
// platform package.
type releaseFixture struct {
	tag            string
	asset          string
	pkg            []byte
	sums           string
	listed         []string
	apiStatus      int
	redirectScheme string
	redirectHost   string
	loop           bool
	pkgBody        []byte
	declaredSize   int64
	contactedHosts []string
	requests       int
	overBudget     bool
}

func (f *releaseFixture) client() *http.Client {
	client := NewDownloadClient()
	client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		f.requests++
		if f.requests > fixtureRequestBudget {
			f.overBudget = true
			return nil, errors.New("fixture request budget exceeded")
		}
		host := req.URL.Hostname()
		f.contactedHosts = append(f.contactedHosts, host)
		reply := func(status int, body []byte, location string) *http.Response {
			header := http.Header{}
			if location != "" {
				header.Set("Location", location)
			}
			return &http.Response{
				StatusCode: status, Header: header, Request: req,
				Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)),
			}
		}
		assetHost := orDefault(f.redirectHost, "objects.githubusercontent.com")
		scheme := orDefault(f.redirectScheme, "https")
		name := path.Base(req.URL.Path)
		switch host {
		case "api.github.com":
			if f.apiStatus != 0 {
				return reply(f.apiStatus, []byte(`{"message":"nope"}`), ""), nil
			}
			return reply(http.StatusOK, f.releaseJSON(), ""), nil
		case "github.com":
			return reply(http.StatusFound, nil, scheme+"://"+assetHost+"/github-production-release-asset/TokenDanceLab/tokendance-code/"+name+"?X-Amz-Signature=secret"), nil
		case "objects.githubusercontent.com", "release-assets.githubusercontent.com":
			if f.loop {
				return reply(http.StatusFound, nil, "https://github.com/TokenDanceLab/tokendance-code/releases/download/"+f.tag+"/"+name), nil
			}
			switch name {
			case "checksums.txt":
				return reply(http.StatusOK, []byte(f.sums), ""), nil
			case f.asset:
				return reply(http.StatusOK, orBytes(f.pkgBody, f.pkg), ""), nil
			}
			return reply(http.StatusNotFound, nil, ""), nil
		}
		return nil, fmt.Errorf("unexpected host %q", host)
	})
	return client
}

func orDefault(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func orBytes(value, fallback []byte) []byte {
	if value != nil {
		return value
	}
	return fallback
}

func (f *releaseFixture) releaseJSON() []byte {
	names := f.listed
	if names == nil {
		names = []string{f.asset, "checksums.txt"}
	}
	type asset struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	rel := struct {
		TagName string  `json:"tag_name"`
		Assets  []asset `json:"assets"`
	}{TagName: f.tag}
	for _, name := range names {
		size := int64(len(f.pkg))
		if name == f.asset && f.declaredSize != 0 {
			size = f.declaredSize
		}
		rel.Assets = append(rel.Assets, asset{Name: name, Size: size})
	}
	raw, _ := json.Marshal(rel)
	return raw
}

func expectedAsset(tag string) string {
	if runtime.GOOS == "windows" {
		return "tokendance_" + tag + "_windows_" + runtime.GOARCH + ".zip"
	}
	return "tokendance_" + tag + "_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
}

func runnerArchive(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if runtime.GOOS == "windows" {
		archive := zip.NewWriter(&buf)
		for _, entry := range entries {
			w, err := archive.Create(entry[0])
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(w, entry[1]); err != nil {
				t.Fatal(err)
			}
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	archive := tar.NewWriter(gz)
	for _, entry := range entries {
		header := &tar.Header{Name: entry[0], Mode: 0o755, Size: int64(len(entry[1])), Typeflag: tar.TypeReg}
		if err := archive.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(archive, entry[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func checksumLineFor(pkg []byte, name string) string {
	sum := sha256.Sum256(pkg)
	return hex.EncodeToString(sum[:]) + "  " + name
}

const installTag = "v0.1.0"

func newReleaseFixture(t *testing.T) *releaseFixture {
	t.Helper()
	asset := expectedAsset(installTag)
	pkg := runnerArchive(t, [][2]string{{executableName(), "new runner"}, {"LICENSE", "license"}, {"README.md", "readme"}})
	return &releaseFixture{
		tag:   installTag,
		asset: asset,
		pkg:   pkg,
		sums:  checksumLineFor(pkg, asset) + "\n" + strings.Repeat("0", 64) + "  tokendance_" + installTag + "_other.tar.gz\n",
	}
}

func oldRunner(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, ".tokendance", "bin")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, executableName())
	if err := os.WriteFile(dest, []byte("old runner"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dest
}

func assertOnlyRunner(t *testing.T, dest string, want string) {
	t.Helper()
	content, err := os.ReadFile(dest)
	if err != nil || string(content) != want {
		t.Fatalf("runner = %q %v, want %q", content, err, want)
	}
	entries, err := os.ReadDir(filepath.Dir(dest))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{executableName()}) {
		t.Fatalf("install directory holds %v", names)
	}
}

func TestInstallTokenDanceCode(t *testing.T) {
	for _, tc := range []struct {
		name        string
		mutate      func(*releaseFixture)
		apiURL      string
		wantErr     string
		unavailable bool
	}{
		{name: "verified package replaces the old runner"},
		{
			name: "checksum mismatch keeps the old runner",
			mutate: func(f *releaseFixture) {
				f.sums = strings.Repeat("a", 64) + "  " + f.asset + "\n"
			},
			wantErr: "checksum does not match",
		},
		{
			name: "tampered package keeps the old runner",
			mutate: func(f *releaseFixture) {
				f.pkgBody = append([]byte(nil), f.pkg...)
				f.pkgBody[len(f.pkgBody)-1] ^= 0xff
			},
			wantErr: "checksum does not match",
		},
		{
			name: "unlisted checksum keeps the old runner",
			mutate: func(f *releaseFixture) {
				f.sums = strings.Repeat("0", 64) + "  tokendance_" + installTag + "_other.tar.gz\n"
			},
			wantErr: "do not list",
		},
		{
			name: "no published release",
			mutate: func(f *releaseFixture) {
				f.apiStatus = http.StatusNotFound
			},
			unavailable: true,
		},
		{
			name: "rate limited lookup",
			mutate: func(f *releaseFixture) {
				f.apiStatus = http.StatusForbidden
			},
			wantErr: "rate limited",
		},
		{
			name: "platform package missing from the release",
			mutate: func(f *releaseFixture) {
				f.listed = []string{"checksums.txt"}
			},
			wantErr: "does not include " + expectedAsset(installTag),
		},
		{
			name: "checksums missing from the release",
			mutate: func(f *releaseFixture) {
				f.listed = []string{expectedAsset(installTag)}
			},
			wantErr: "does not include checksums.txt",
		},
		{
			name: "redirect to a foreign host",
			mutate: func(f *releaseFixture) {
				f.redirectHost = "evil.example.com"
			},
			wantErr: "refusing a redirect to https://evil.example.com",
		},
		{
			name: "redirect that leaves HTTPS",
			mutate: func(f *releaseFixture) {
				f.redirectScheme = "http"
			},
			wantErr: "refusing a redirect to http://objects.githubusercontent.com",
		},
		{
			name: "redirect loop",
			mutate: func(f *releaseFixture) {
				f.loop = true
			},
			wantErr: "redirected too many times",
		},
		{
			name: "runner not at the archive root",
			mutate: func(f *releaseFixture) {
				f.pkg = runnerArchive(t, [][2]string{{"bin/" + executableName(), "new runner"}, {"LICENSE", "license"}})
				f.sums = checksumLineFor(f.pkg, f.asset) + "\n"
			},
			wantErr: "does not contain " + executableName(),
		},
		{
			name: "incomplete download",
			mutate: func(f *releaseFixture) {
				f.declaredSize = int64(len(f.pkg)) + 5
			},
			wantErr: "incomplete",
		},
		{
			name:    "unexpected metadata host",
			apiURL:  "https://evil.example.com/releases/latest",
			wantErr: "unexpected download host",
		},
		{
			name: "unusable tag",
			mutate: func(f *releaseFixture) {
				f.tag = "../v0.1.0"
			},
			wantErr: "unusable tag",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := withHome(t)
			dest := oldRunner(t, home)
			fixture := newReleaseFixture(t)
			if tc.mutate != nil {
				tc.mutate(fixture)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			res, err := InstallTokenDanceCode(ctx, RunnerInstallOptions{Client: fixture.client(), APIURL: tc.apiURL})
			if fixture.overBudget {
				t.Fatalf("the installer made more than %d requests", fixtureRequestBudget)
			}
			switch {
			case tc.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) {
					t.Fatalf("install error = %v, want %q", err, tc.wantErr)
				}
				if res.Installed {
					t.Fatalf("failed install reported success: %+v", res)
				}
				if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "X-Amz") {
					t.Fatalf("error leaked a signed URL: %v", err)
				}
				assertOnlyRunner(t, dest, "old runner")
			case tc.unavailable:
				if err != nil || res.Available || res.Installed || res.Reason == "" {
					t.Fatalf("install = %+v %v", res, err)
				}
				assertOnlyRunner(t, dest, "old runner")
			default:
				if err != nil || !res.Available || !res.Installed || res.Version != installTag || res.Path != dest {
					t.Fatalf("install = %+v %v", res, err)
				}
				assertOnlyRunner(t, dest, "new runner")
				if runtime.GOOS != "windows" {
					info, err := os.Stat(dest)
					if err != nil || info.Mode().Perm()&0o111 == 0 {
						t.Fatalf("installed runner is not executable: %v %v", info, err)
					}
				}
				for _, host := range fixture.contactedHosts {
					if !downloadHosts[host] {
						t.Fatalf("contacted %q", host)
					}
				}
			}
		})
	}
}

func TestInstallTokenDanceCodeCreatesInstallDirectory(t *testing.T) {
	home := withHome(t)
	fixture := newReleaseFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	res, err := InstallTokenDanceCode(ctx, RunnerInstallOptions{Client: fixture.client()})
	if err != nil || !res.Installed || fixture.overBudget {
		t.Fatalf("install = %+v %v", res, err)
	}
	dest := filepath.Join(home, ".tokendance", "bin", executableName())
	if res.Path != dest {
		t.Fatalf("path = %q, want %q", res.Path, dest)
	}
	assertOnlyRunner(t, dest, "new runner")
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Dir(dest))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("install directory mode = %v %v", info, err)
		}
	}
	// The installed runner is the one the resolver finds without PATH.
	profile := tokenDanceProfile(t)
	withHostExecutable(t, t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if exe, _, err := ResolveProfileCommand(profile, ""); err != nil || exe != dest {
		t.Fatalf("resolved %q %v, want %q", exe, err, dest)
	}
}

func TestInstallTokenDanceCodeWithoutHome(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	fixture := newReleaseFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if res, err := InstallTokenDanceCode(ctx, RunnerInstallOptions{Client: fixture.client()}); err == nil || res.Installed || !strings.Contains(err.Error(), "home directory") {
		t.Fatalf("install = %+v %v", res, err)
	}
}

func TestChecksumFor(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	sums := sum + "  tokendance_v0.1.0_linux_amd64.tar.gz\r\n" + strings.Repeat("0", 64) + " *tokendance_v0.1.0_windows_amd64.zip\n"
	if got, ok := checksumFor([]byte(sums), "tokendance_v0.1.0_windows_amd64.zip"); !ok || got != strings.Repeat("0", 64) {
		t.Fatalf("binary-mode entry = %q %v", got, ok)
	}
	if got, ok := checksumFor([]byte(sums), "tokendance_v0.1.0_linux_amd64.tar.gz"); !ok || got != sum {
		t.Fatalf("text-mode entry = %q %v", got, ok)
	}
	for _, line := range []string{sum + " tokendance_v0.1.0_linux_amd64.tar.gz", sum + "  other", sum + "  ../tokendance"} {
		if _, ok := checksumFor([]byte(line+"\n"), "tokendance_v0.1.0_linux_amd64.tar.gz"); ok {
			t.Fatalf("accepted %q", line)
		}
	}
}
