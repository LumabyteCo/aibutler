// Package selfupdate downloads and applies a signed AI Butler release with
// cosign keyless verification, SHA-256 archive verification, and rollback to
// the previous binary if the replacement fails verification.
package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/LumabyteCo/aibutler/internal/updater"
)

const (
	// DefaultReleaseBase is the GitHub release base URL.
	DefaultReleaseBase = "https://github.com/LumabyteCo/aibutler/releases"
	// WorkflowIdentityBase is the expected keyless cosign certificate identity.
	WorkflowIdentityBase = "https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml"
	// OIDCIssuer is the expected Fulcio OIDC issuer for GitHub Actions.
	OIDCIssuer = "https://token.actions.githubusercontent.com"
	// CosignVersion is the pinned fallback verifier version.
	CosignVersion = "v3.1.7"

	maxBinarySize = 256 << 20
)

type cosignAsset struct {
	asset string
	sha   string
}

// Pinned cosign v3.1.7 release assets (from cosign_checksums.txt).
var cosignAssets = map[string]cosignAsset{
	"linux/amd64":   {"cosign-linux-amd64", "51c91de4d1a42872db0067b48518175e8cb08f6c1d53c21bdc8cb1c552f53afe"},
	"linux/arm64":   {"cosign-linux-arm64", "c84ae4e7cf6e53144927a255cc74f160d737d916332d2e78eec681ec33b90977"},
	"linux/arm":     {"cosign-linux-arm", "7dd158cb3845c25ff11f5c77b5aaaba22aa8cfeba4c891df0b7480127aca96ad"},
	"linux/riscv64": {"cosign-linux-riscv64", "34dec4796120cf7518ba0bff7f3abafe9e02867028f81cdfedc62acd3a40d8c4"},
	"darwin/amd64":  {"cosign-darwin-amd64", "95e7b4de8ede9874d7e3550e80ba792341490fa6ad33b8dd704dec9fa86943b6"},
	"darwin/arm64":  {"cosign-darwin-arm64", "b631fe3891235e5359c0564b789b958862b36cb16ef476954caac7e57c150522"},
	"windows/amd64": {"cosign-windows-amd64.exe", "be12bfd0f59136ea1c044edbca976a15b448a931239c58e020edc90dd6721695"},
}

// Options configures an update run.
type Options struct {
	CurrentVersion string
	TargetPath     string // defaults to os.Executable()
	ReleaseBaseURL string
	Version        string // optional explicit version/tag to install
	CheckOnly      bool
	Force          bool
	CosignPath     string
	HTTPClient     *http.Client
	GOOS           string
	GOARCH         string

	// verify overrides binary verification in tests.
	verify func(path string) error
}

// Result describes the outcome of an update check/apply.
type Result struct {
	CurrentVersion string
	LatestTag      string
	LatestVersion  string
	Updated        bool
	UpToDate       bool
	BinaryPath     string
}

func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

func validVersion(v string) bool {
	if v == "" {
		return false
	}
	for _, r := range v {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func platformInfo(goos, goarch string) (osName, archName string, cosign cosignAsset, hasCosign bool, err error) {
	osName = goos
	switch goarch {
	case "amd64", "arm64":
		archName = goarch
	case "arm":
		archName = "armv7"
	case "riscv64":
		archName = "riscv64"
	default:
		return "", "", cosignAsset{}, false, fmt.Errorf("unsupported architecture %q", goarch)
	}
	switch goos {
	case "linux":
	case "darwin":
		if archName != "amd64" && archName != "arm64" {
			return "", "", cosignAsset{}, false, fmt.Errorf("unsupported platform %s/%s", goos, goarch)
		}
	case "windows":
		if archName != "amd64" && archName != "arm64" {
			return "", "", cosignAsset{}, false, fmt.Errorf("unsupported platform %s/%s", goos, goarch)
		}
	default:
		return "", "", cosignAsset{}, false, fmt.Errorf("unsupported operating system %q", goos)
	}
	// cosign asset key uses Go arch except linux/arm -> arm (not armv7).
	keyArch := goarch
	cosign, hasCosign = cosignAssets[goos+"/"+keyArch]
	return osName, archName, cosign, hasCosign, nil
}

func archiveName(version, osName, archName string) string {
	ext := "tar.gz"
	if osName == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("aibutler_%s_%s_%s.%s", version, osName, archName, ext)
}

func binaryName(goos string) string {
	if goos == "windows" {
		return "aibutler.exe"
	}
	return "aibutler"
}

func isLocalHost(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

func validateBase(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid release base URL %q", raw)
	}
	isLocal := isLocalHost(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && isLocal) {
		return nil, fmt.Errorf("release base URL must use https:// (got %q)", raw)
	}
	return u, nil
}

func defaultClient() *http.Client {
	return &http.Client{Timeout: 2 * time.Minute}
}

func makeRequest(ctx context.Context, client *http.Client, method, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "aibutler-selfupdate")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func resolveLatestTag(ctx context.Context, client *http.Client, base string) (string, error) {
	resp, err := makeRequest(ctx, client, http.MethodHead, base+"/latest")
	if err != nil {
		return "", fmt.Errorf("resolve latest release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("resolve latest release: HTTP %d", resp.StatusCode)
	}
	path := resp.Request.URL.Path
	tag := path[strings.LastIndex(path, "/")+1:]
	if !strings.HasPrefix(tag, "v") || !validVersion(tag[1:]) {
		return "", fmt.Errorf("resolve latest release: unexpected tag %q", tag)
	}
	return tag, nil
}

func downloadFile(ctx context.Context, client *http.Client, rawURL, dest string, limit int64) (string, error) {
	resp, err := makeRequest(ctx, client, http.MethodGet, rawURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", os.ErrNotExist
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.Request.URL.Scheme != "https" && !(resp.Request.URL.Scheme == "http" && isLocalHost(resp.Request.URL.Hostname())) {
		return "", fmt.Errorf("refusing download over insecure scheme %q", resp.Request.URL.Scheme)
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	var src io.Reader = resp.Body
	if limit > 0 {
		src = io.LimitReader(resp.Body, limit+1)
	}
	n, err := io.Copy(io.MultiWriter(f, h), src)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if limit > 0 && n > limit {
		return "", fmt.Errorf("download exceeds %d byte limit", limit)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func resolveCosign(ctx context.Context, client *http.Client, opts Options, tmpDir, goos, goarch string, cosign cosignAsset, hasCosign bool) (string, error) {
	path := strings.TrimSpace(opts.CosignPath)
	if path == "" {
		path = strings.TrimSpace(os.Getenv("AIBUTLER_COSIGN"))
	}
	if path != "" {
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("cosign binary not found: %w", err)
		}
		return path, nil
	}
	if found, err := exec.LookPath("cosign"); err == nil {
		return found, nil
	}
	if !hasCosign {
		return "", fmt.Errorf("cosign not found and no pinned cosign build is available for %s/%s; install cosign or set AIBUTLER_COSIGN", goos, goarch)
	}
	assetURL := fmt.Sprintf("https://github.com/sigstore/cosign/releases/download/%s/%s", CosignVersion, cosign.asset)
	dest := filepath.Join(tmpDir, "cosign")
	if goos == "windows" {
		dest += ".exe"
	}
	actual, err := downloadFile(ctx, client, assetURL, dest, 128<<20)
	if err != nil {
		return "", fmt.Errorf("download cosign %s: %w", CosignVersion, err)
	}
	if !strings.EqualFold(actual, cosign.sha) {
		return "", fmt.Errorf("cosign download SHA-256 mismatch (got %s, want %s)", actual, cosign.sha)
	}
	if err := os.Chmod(dest, 0755); err != nil {
		return "", fmt.Errorf("chmod cosign: %w", err)
	}
	return dest, nil
}

func parseChecksums(p string) (map[string]string, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		out[name] = strings.ToLower(fields[0])
	}
	return out, nil
}

func extractBinary(archivePath, goos, dest string) error {
	if goos == "windows" {
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return fmt.Errorf("open zip: %w", err)
		}
		defer zr.Close()
		for _, f := range zr.File {
			if path.Base(f.Name) != "aibutler.exe" || f.FileInfo().IsDir() {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			err = writeLimited(dest, rc)
			_ = rc.Close()
			if err != nil {
				return err
			}
			return nil
		}
		return fmt.Errorf("archive did not contain aibutler.exe")
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || path.Base(hdr.Name) != "aibutler" {
			continue
		}
		if err := writeLimited(dest, tr); err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf("archive did not contain aibutler binary")
}

func writeLimited(dest string, r io.Reader) error {
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, maxBinarySize+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxBinarySize {
		return fmt.Errorf("binary exceeds %d byte limit", maxBinarySize)
	}
	return os.Chmod(dest, 0755)
}

func defaultVerify(path, version string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("run %s version: %v: %s", path, err, strings.TrimSpace(string(out)))
	}
	if !strings.Contains(string(out), version) {
		return fmt.Errorf("binary reported %q, expected version %s", strings.TrimSpace(string(out)), version)
	}
	return nil
}

func replaceExecutable(target, newBinary string) (string, error) {
	dir := filepath.Dir(target)
	info, err := os.Stat(target)
	if err != nil {
		return "", fmt.Errorf("stat current binary: %w", err)
	}
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0755
	}
	newTemp, err := os.CreateTemp(dir, ".aibutler-new-*")
	if err != nil {
		return "", fmt.Errorf("create temporary binary in %s (need write access; do not use sudo): %w", dir, err)
	}
	newTempName := newTemp.Name()
	cleanupNew := true
	defer func() {
		if cleanupNew {
			_ = os.Remove(newTempName)
		}
	}()
	src, err := os.Open(newBinary)
	if err != nil {
		_ = newTemp.Close()
		return "", err
	}
	_, copyErr := io.Copy(newTemp, src)
	_ = src.Close()
	closeErr := newTemp.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := os.Chmod(newTempName, mode); err != nil {
		return "", err
	}

	backupFile, err := os.CreateTemp(dir, ".aibutler-backup-*")
	if err != nil {
		return "", fmt.Errorf("create backup path: %w", err)
	}
	backup := backupFile.Name()
	_ = backupFile.Close()
	_ = os.Remove(backup)
	if err := os.Rename(target, backup); err != nil {
		return "", fmt.Errorf("move current binary aside (is AI Butler still running on Windows?): %w", err)
	}
	if err := os.Rename(newTempName, target); err != nil {
		_ = os.Rename(backup, target)
		return "", fmt.Errorf("install new binary: %w", err)
	}
	cleanupNew = false
	return backup, nil
}

func rollbackExecutable(target, backup string) {
	_ = os.Remove(target)
	_ = os.Rename(backup, target)
}

// Run resolves the latest (or requested) release and, unless CheckOnly, verifies
// and installs it with rollback on failure.
func Run(ctx context.Context, opts Options) (*Result, error) {
	if opts.GOOS == "" {
		opts.GOOS = runtime.GOOS
	}
	if opts.GOARCH == "" {
		opts.GOARCH = runtime.GOARCH
	}
	base := strings.TrimRight(strings.TrimSpace(opts.ReleaseBaseURL), "/")
	if base == "" {
		base = DefaultReleaseBase
	}
	if _, err := validateBase(base); err != nil {
		return nil, err
	}
	client := opts.HTTPClient
	if client == nil {
		client = defaultClient()
	}
	current := normalizeVersion(opts.CurrentVersion)
	if current == "" {
		current = "0.0.0-dev"
	}

	osName, archName, cosign, hasCosign, err := platformInfo(opts.GOOS, opts.GOARCH)
	if err != nil {
		return nil, err
	}

	var tag, latest string
	if strings.TrimSpace(opts.Version) != "" {
		latest = normalizeVersion(opts.Version)
		if !validVersion(latest) {
			return nil, fmt.Errorf("invalid version %q", opts.Version)
		}
		tag = "v" + latest
	} else {
		tag, err = resolveLatestTag(ctx, client, base)
		if err != nil {
			return nil, err
		}
		latest = strings.TrimPrefix(tag, "v")
	}

	res := &Result{CurrentVersion: current, LatestTag: tag, LatestVersion: latest}
	if opts.Version == "" && !opts.Force && !updater.IsNewer(current, latest) {
		res.UpToDate = true
		return res, nil
	}
	if opts.CheckOnly {
		return res, nil
	}

	tmpDir, err := os.MkdirTemp("", "aibutler-update-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	checksumsPath := filepath.Join(tmpDir, "checksums.txt")
	bundlePath := filepath.Join(tmpDir, "checksums.txt.sigstore.json")
	baseDownload := base + "/download/" + tag + "/"
	if _, err := downloadFile(ctx, client, baseDownload+"checksums.txt", checksumsPath, 4<<20); err != nil {
		return nil, fmt.Errorf("download checksums.txt: %w", err)
	}
	if _, err := downloadFile(ctx, client, baseDownload+"checksums.txt.sigstore.json", bundlePath, 8<<20); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("release %s is not signed (missing checksums.txt.sigstore.json)", tag)
		}
		return nil, fmt.Errorf("download signature bundle: %w", err)
	}

	cosignPath, err := resolveCosign(ctx, client, opts, tmpDir, opts.GOOS, opts.GOARCH, cosign, hasCosign)
	if err != nil {
		return nil, err
	}
	cosignCmd := exec.CommandContext(ctx, cosignPath, "verify-blob",
		"--bundle", bundlePath,
		"--certificate-identity", WorkflowIdentityBase+"@refs/tags/"+tag,
		"--certificate-oidc-issuer", OIDCIssuer,
		checksumsPath,
	)
	if out, err := cosignCmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("cosign signature verification failed: %v: %s", err, strings.TrimSpace(string(out)))
	}

	checksums, err := parseChecksums(checksumsPath)
	if err != nil {
		return nil, fmt.Errorf("parse checksums: %w", err)
	}
	archive := archiveName(latest, osName, archName)
	expected := checksums[archive]
	if expected == "" {
		return nil, fmt.Errorf("checksums.txt has no entry for %s", archive)
	}
	archivePath := filepath.Join(tmpDir, archive)
	actual, err := downloadFile(ctx, client, baseDownload+archive, archivePath, maxBinarySize+(8<<20))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", archive, err)
	}
	if !strings.EqualFold(actual, expected) {
		return nil, fmt.Errorf("SHA-256 mismatch for %s (got %s, want %s)", archive, actual, expected)
	}

	newBinary := filepath.Join(tmpDir, "new-"+binaryName(opts.GOOS))
	if err := extractBinary(archivePath, opts.GOOS, newBinary); err != nil {
		return nil, err
	}

	verify := opts.verify
	if verify == nil {
		verify = func(p string) error { return defaultVerify(p, latest) }
	}
	if err := verify(newBinary); err != nil {
		return nil, fmt.Errorf("downloaded binary failed verification: %w", err)
	}

	target := opts.TargetPath
	if target == "" {
		target, err = os.Executable()
		if err != nil {
			return nil, fmt.Errorf("locate current executable: %w", err)
		}
	}
	if abs, err := filepath.Abs(target); err == nil {
		target = abs
	}
	backup, err := replaceExecutable(target, newBinary)
	if err != nil {
		return nil, err
	}
	if err := verify(target); err != nil {
		rollbackExecutable(target, backup)
		return nil, fmt.Errorf("new binary failed post-update verification; restored previous binary: %w", err)
	}
	_ = os.Remove(backup)
	res.Updated = true
	res.BinaryPath = target
	return res, nil
}
