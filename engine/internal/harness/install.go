package harness

import (
	"archive/tar"
	"archive/zip"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// Runner packages are official first-party runner releases published as GitHub
// release assets: one archive per platform plus a checksums.txt in GNU
// sha256sum format. Nothing in this file runs unless the user asks for an
// install, and nothing is ever replaced before its checksum matches.
const (
	runnerBinary         = "tokendance"
	releaseAPI           = "https://api.github.com/repos/TokenDanceLab/tokendance-code/releases/latest"
	releaseDownloadBase  = "https://github.com/TokenDanceLab/tokendance-code/releases/download"
	releaseChecksumsFile = "checksums.txt"

	maxReleaseJSONBytes = 256 << 10
	maxChecksumsBytes   = 64 << 10
	maxPackageBytes     = 64 << 20
	maxRunnerBytes      = 256 << 20
)

var (
	releaseTag   = regexp.MustCompile(`^v[0-9][0-9A-Za-z._-]{0,63}$`)
	checksumLine = regexp.MustCompile(`^([0-9a-fA-F]{64}) [ *](.+)$`)

	downloadHosts = map[string]bool{
		"github.com":                           true,
		"api.github.com":                       true,
		"objects.githubusercontent.com":        true,
		"release-assets.githubusercontent.com": true,
	}
)

// RunnerInstallOptions overrides the release endpoints and HTTP client. The
// zero value talks to the official release.
type RunnerInstallOptions struct {
	Client  *http.Client
	APIURL  string
	BaseURL string
}

type runnerRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

type downloadRefused struct{ reason string }

func (e *downloadRefused) Error() string { return e.reason }

var errNoRelease = errors.New("no published release")

func installFailed(message string) error {
	return domain.NewError(domain.ErrCodeHarnessUnavailable, message)
}

// NewDownloadClient is the only HTTP client in the engine that follows
// redirects, and only between the official release hosts over HTTPS.
func NewDownloadClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       30 * time.Second,
		},
		CheckRedirect: checkDownloadRedirect,
	}
}

func checkDownloadRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return &downloadRefused{"the download redirected too many times"}
	}
	if req.URL.Scheme != "https" || !downloadHosts[strings.ToLower(req.URL.Hostname())] {
		return &downloadRefused{"refusing a redirect to " + req.URL.Scheme + "://" + req.URL.Hostname()}
	}
	return nil
}

// InstallTokenDanceCode downloads the official package for the current
// platform, verifies it against the release checksums and installs it into
// ~/.tokendance/bin, the directory the TokenDance Code installer scripts use.
// A failure at any step leaves the previously installed runner untouched.
func InstallTokenDanceCode(ctx context.Context, opts RunnerInstallOptions) (domain.HarnessInstallResult, error) {
	var out domain.HarnessInstallResult
	client := opts.Client
	if client == nil {
		client = NewDownloadClient()
	}
	rel, err := fetchRelease(ctx, client, cmp.Or(opts.APIURL, releaseAPI))
	if err != nil {
		if errors.Is(err, errNoRelease) {
			out.Reason = "No official TokenDance Code package has been published yet."
			return out, nil
		}
		return out, err
	}
	if !releaseTag.MatchString(rel.TagName) {
		return out, installFailed("the release metadata has an unusable tag")
	}
	asset, supported := runnerAssetName(rel.TagName)
	if !supported {
		out.Reason = "TokenDance Code is not published for " + runtime.GOOS + "/" + runtime.GOARCH + "."
		return out, nil
	}
	listed := func(name string) (int64, bool) {
		for _, a := range rel.Assets {
			if a.Name == name {
				return a.Size, true
			}
		}
		return 0, false
	}
	size, ok := listed(asset)
	if !ok {
		return out, installFailed("the release does not include " + asset)
	}
	if _, ok := listed(releaseChecksumsFile); !ok {
		return out, installFailed("the release does not include " + releaseChecksumsFile)
	}
	out.Available = true

	base := cmp.Or(opts.BaseURL, releaseDownloadBase)
	sums, _, err := fetchBytes(ctx, client, runnerAssetURL(base, rel.TagName, releaseChecksumsFile), "text/plain", maxChecksumsBytes)
	if err != nil {
		return out, err
	}
	wantSum, ok := checksumFor(sums, asset)
	if !ok {
		return out, installFailed("the release checksums do not list " + asset)
	}
	pkg, err := downloadPackage(ctx, client, runnerAssetURL(base, rel.TagName, asset), size, wantSum)
	if err != nil {
		return out, err
	}
	defer func() { _ = os.Remove(pkg) }()

	dir, err := InstallDir()
	if err != nil {
		return out, installFailed("could not locate the user home directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return out, installFailed("could not create the install directory ~/.tokendance/bin")
	}
	dest := filepath.Join(dir, runnerFileName())
	if err := replaceRunner(pkg, asset, dest); err != nil {
		return out, err
	}
	out.Installed = true
	out.Version = rel.TagName
	out.Path = dest
	return out, nil
}

func runnerFileName() string {
	if runtime.GOOS == "windows" {
		return runnerBinary + ".exe"
	}
	return runnerBinary
}

func runnerAssetName(tag string) (string, bool) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return "", false
	}
	switch runtime.GOOS {
	case "windows":
		return "tokendance_" + tag + "_windows_" + runtime.GOARCH + ".zip", true
	case "linux", "darwin":
		return "tokendance_" + tag + "_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz", true
	}
	return "", false
}

func runnerAssetURL(base, tag, name string) string {
	return base + "/" + url.PathEscape(tag) + "/" + url.PathEscape(name)
}

func fetchRelease(ctx context.Context, client *http.Client, apiURL string) (runnerRelease, error) {
	var rel runnerRelease
	body, status, err := fetchBytes(ctx, client, apiURL, "application/vnd.github+json", maxReleaseJSONBytes)
	if err != nil {
		return rel, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		return rel, errNoRelease
	case http.StatusForbidden, http.StatusTooManyRequests:
		return rel, installFailed("the release lookup was refused or rate limited; try again later")
	default:
		return rel, installFailed("the release lookup failed with HTTP " + strconv.Itoa(status))
	}
	if json.Unmarshal(body, &rel) != nil || rel.TagName == "" {
		return rel, installFailed("the release metadata could not be read")
	}
	return rel, nil
}

func fetchBytes(ctx context.Context, client *http.Client, target, accept string, limit int64) ([]byte, int, error) {
	req, err := newDownloadRequest(ctx, target, accept)
	if err != nil {
		return nil, 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, downloadFailure(target, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, resp.StatusCode, downloadFailure(target, err)
	}
	if int64(len(body)) > limit {
		return nil, resp.StatusCode, installFailed("the response from " + req.URL.Hostname() + " was too large")
	}
	return body, resp.StatusCode, nil
}

func newDownloadRequest(ctx context.Context, target, accept string) (*http.Request, error) {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme != "https" || !downloadHosts[strings.ToLower(parsed.Hostname())] {
		return nil, installFailed("refusing to contact an unexpected download host")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, installFailed("could not build the download request")
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "agenthub")
	return req, nil
}

// downloadFailure keeps signed redirect URLs out of the message.
func downloadFailure(target string, err error) error {
	var refused *downloadRefused
	if errors.As(err, &refused) {
		return installFailed(refused.reason)
	}
	host := "the release host"
	if parsed, parseErr := url.Parse(target); parseErr == nil {
		host = parsed.Hostname()
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return installFailed("the request to " + host + " timed out")
	case errors.Is(err, context.Canceled):
		return installFailed("the install was cancelled")
	}
	return installFailed("the request to " + host + " failed")
}

func checksumFor(sums []byte, name string) (string, bool) {
	for line := range strings.SplitSeq(string(sums), "\n") {
		match := checksumLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if match != nil && match[2] == name {
			return strings.ToLower(match[1]), true
		}
	}
	return "", false
}

func downloadPackage(ctx context.Context, client *http.Client, target string, declared int64, wantSum string) (string, error) {
	limit := int64(maxPackageBytes)
	if declared > limit {
		return "", installFailed("the release package is larger than the install limit")
	}
	req, err := newDownloadRequest(ctx, target, "application/octet-stream")
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", downloadFailure(target, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", installFailed("the package download failed with HTTP " + strconv.Itoa(resp.StatusCode))
	}
	file, err := os.CreateTemp("", "agenthub-runner-*.pkg")
	if err != nil {
		return "", installFailed("could not create a temporary file")
	}
	name := file.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(name)
		}
	}()
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hasher), io.LimitReader(resp.Body, limit+1))
	if closeErr := file.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		return "", downloadFailure(target, copyErr)
	}
	if written > limit || (declared > 0 && written != declared) {
		return "", installFailed("the package download was incomplete")
	}
	if !strings.EqualFold(hex.EncodeToString(hasher.Sum(nil)), wantSum) {
		return "", installFailed("the package checksum does not match the release checksums")
	}
	keep = true
	return name, nil
}

func replaceRunner(pkgPath, asset, dest string) error {
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".tokendance-install-*")
	if err != nil {
		return installFailed("could not write to the install directory ~/.tokendance/bin; check the folder permissions")
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()
	if err := copyRunnerBinary(pkgPath, asset, filepath.Base(dest), tmp); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return installFailed("could not prepare the downloaded runner")
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return installFailed("could not prepare the downloaded runner")
	}
	if err := tmp.Close(); err != nil {
		return installFailed("could not prepare the downloaded runner")
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return installFailed("could not replace the existing runner; close any running TokenDance Code session and retry")
	}
	committed = true
	return nil
}

// copyRunnerBinary takes only the runner at the archive root. Entries with any
// other name or type are ignored, so an archive cannot write outside the
// destination.
func copyRunnerBinary(pkgPath, asset, name string, dst io.Writer) error {
	unreadable := installFailed("the downloaded package is not a readable archive")
	limit := int64(maxRunnerBytes)
	copyEntry := func(src io.Reader) error {
		copied, err := io.Copy(dst, io.LimitReader(src, limit+1))
		if err != nil {
			return unreadable
		}
		if copied > limit {
			return installFailed("the downloaded package contains an oversized runner")
		}
		return nil
	}
	switch {
	case strings.HasSuffix(asset, ".zip"):
		archive, err := zip.OpenReader(pkgPath)
		if err != nil {
			return unreadable
		}
		defer func() { _ = archive.Close() }()
		for _, entry := range archive.File {
			if path.Clean(entry.Name) != name || !entry.FileInfo().Mode().IsRegular() {
				continue
			}
			src, err := entry.Open()
			if err != nil {
				return unreadable
			}
			err = copyEntry(src)
			_ = src.Close()
			return err
		}
	case strings.HasSuffix(asset, ".tar.gz"):
		file, err := os.Open(pkgPath) // #nosec G304 -- temporary package file created by this installer.
		if err != nil {
			return unreadable
		}
		defer func() { _ = file.Close() }()
		gz, err := gzip.NewReader(file)
		if err != nil {
			return unreadable
		}
		reader := tar.NewReader(gz)
		for {
			header, err := reader.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return unreadable
			}
			if path.Clean(header.Name) == name && header.Typeflag == tar.TypeReg {
				return copyEntry(reader)
			}
		}
	}
	return installFailed("the downloaded package does not contain " + name + " at its root")
}
