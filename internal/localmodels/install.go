package localmodels

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// githubReleasesBase is a variable so tests can point at a fake release
// server. Production always uses the official Ollama GitHub releases.
var githubReleasesBase = "https://github.com/ollama/ollama/releases"

var releaseTagRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// InstallResult describes a verified, user-level Ollama installation.
type InstallResult struct {
	Version    string
	Asset      string
	SHA256     string
	BinaryPath string
	InstallDir string
	Size       int64
}

// InstallProgress receives stage transitions ("checksum", "download",
// "extract") and download byte progress.
type InstallProgress func(stage string, downloaded, total int64)

// InstallOllama downloads the current official Ollama release asset for this
// OS/architecture, verifies its SHA-256 against the release's sha256sum.txt,
// and extracts it into <dataDir>/runtime/ollama/<version>/ (user-level, 0700,
// no sudo). It never executes downloaded scripts.
func InstallOllama(ctx context.Context, dataDir string, progress InstallProgress) (*InstallResult, error) {
	return installForPlatform(ctx, dataDir, runtime.GOOS, runtime.GOARCH, progress)
}

// assetForPlatform maps an OS/architecture to the official Ollama release
// asset and archive kind.
func assetForPlatform(goos, goarch string) (name, kind string, err error) {
	switch goos {
	case "darwin":
		if goarch == "amd64" || goarch == "arm64" {
			return "ollama-darwin.tgz", "tgz", nil
		}
	case "linux":
		switch goarch {
		case "amd64":
			return "ollama-linux-amd64.tar.zst", "tarzst", nil
		case "arm64":
			return "ollama-linux-arm64.tar.zst", "tarzst", nil
		}
	case "windows":
		switch goarch {
		case "amd64":
			return "ollama-windows-amd64.zip", "zip", nil
		case "arm64":
			return "ollama-windows-arm64.zip", "zip", nil
		}
	}
	return "", "", fmt.Errorf("unsupported platform %s/%s for automatic Ollama install", goos, goarch)
}

func installForPlatform(ctx context.Context, dataDir, goos, goarch string, progress InstallProgress) (*InstallResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	asset, kind, err := assetForPlatform(goos, goarch)
	if err != nil {
		return nil, err
	}

	version, checksums, err := fetchReleaseChecksums(ctx)
	if err != nil {
		return nil, err
	}
	want := checksums[asset]
	if want == "" {
		return nil, fmt.Errorf("ollama release %s has no checksum entry for %s", version, asset)
	}

	runtimeRoot := filepath.Join(dataDir, "runtime", "ollama")
	if err := os.MkdirAll(runtimeRoot, 0700); err != nil {
		return nil, fmt.Errorf("ollama install: mkdir runtime: %w", err)
	}
	finalDir := filepath.Join(runtimeRoot, version)
	if rel, err := findBinaryInDir(finalDir, goos); err == nil {
		return &InstallResult{
			Version:    version,
			Asset:      asset,
			SHA256:     want,
			BinaryPath: filepath.Join(finalDir, rel),
			InstallDir: finalDir,
		}, nil
	}

	if progress != nil {
		progress("checksum", 0, 0)
	}
	assetURL := strings.TrimRight(githubReleasesBase, "/") + "/download/" + url.PathEscape(version) + "/" + url.PathEscape(asset)
	tmp, err := os.CreateTemp(runtimeRoot, ".download-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("ollama install: temp download: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	size, digest, err := downloadAsset(ctx, assetURL, tmp, progress)
	closeErr := tmp.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, fmt.Errorf("ollama install: close download: %w", closeErr)
	}
	if !strings.EqualFold(digest, want) {
		return nil, fmt.Errorf("ollama install: SHA-256 mismatch for %s: got %s, want %s", asset, digest, want)
	}

	if progress != nil {
		progress("extract", 0, 0)
	}
	extractDir, err := os.MkdirTemp(runtimeRoot, ".extract-*")
	if err != nil {
		return nil, fmt.Errorf("ollama install: temp extract dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(extractDir) }()

	switch kind {
	case "tgz":
		err = extractTarGz(tmpPath, extractDir)
	case "zip":
		err = extractZip(tmpPath, extractDir)
	case "tarzst":
		err = extractTarZst(ctx, tmpPath, extractDir)
	default:
		err = fmt.Errorf("unsupported archive kind %q", kind)
	}
	if err != nil {
		return nil, fmt.Errorf("ollama install: extract %s: %w", asset, err)
	}
	relBin, err := findBinaryInDir(extractDir, goos)
	if err != nil {
		return nil, fmt.Errorf("ollama install: %w", err)
	}

	// Publish atomically. If a previous partial directory exists, remove it;
	// runtimeRoot is user-owned and only contains installations we manage.
	if _, err := os.Stat(finalDir); err == nil {
		if err := os.RemoveAll(finalDir); err != nil {
			return nil, fmt.Errorf("ollama install: replace %s: %w", finalDir, err)
		}
	}
	if err := os.Rename(extractDir, finalDir); err != nil {
		return nil, fmt.Errorf("ollama install: publish %s: %w", finalDir, err)
	}
	binaryPath := filepath.Join(finalDir, relBin)
	if goos != "windows" {
		if fi, err := os.Stat(binaryPath); err == nil && fi.Mode()&0111 == 0 {
			_ = os.Chmod(binaryPath, fi.Mode().Perm()|0755)
		}
	}
	return &InstallResult{
		Version:    version,
		Asset:      asset,
		SHA256:     digest,
		BinaryPath: binaryPath,
		InstallDir: finalDir,
		Size:       size,
	}, nil
}

// fetchReleaseChecksums resolves the latest release version via the GitHub
// latest/download redirect, then reads its sha256sum.txt.
func fetchReleaseChecksums(ctx context.Context) (string, map[string]string, error) {
	base := strings.TrimRight(githubReleasesBase, "/")
	noRedirect := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/latest/download/sha256sum.txt", nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "aibutler")
	resp, err := noRedirect.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("ollama install: resolve latest release: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return "", nil, fmt.Errorf("ollama install: resolve latest release: HTTP %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", nil, fmt.Errorf("ollama install: latest release redirect had no Location")
	}
	version, err := versionFromReleaseLocation(loc)
	if err != nil {
		return "", nil, err
	}

	client := &http.Client{Timeout: 30 * time.Second}
	sumURL := base + "/download/" + url.PathEscape(version) + "/sha256sum.txt"
	sumReq, err := http.NewRequestWithContext(ctx, http.MethodGet, sumURL, nil)
	if err != nil {
		return "", nil, err
	}
	sumReq.Header.Set("User-Agent", "aibutler")
	sumResp, err := client.Do(sumReq)
	if err != nil {
		return "", nil, fmt.Errorf("ollama install: fetch checksums: %w", err)
	}
	defer sumResp.Body.Close()
	if sumResp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("ollama install: checksum file returned HTTP %d", sumResp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(sumResp.Body, 1<<20))
	if err != nil {
		return "", nil, fmt.Errorf("ollama install: read checksums: %w", err)
	}
	sums, err := parseChecksums(string(data))
	if err != nil {
		return "", nil, err
	}
	return version, sums, nil
}

func versionFromReleaseLocation(loc string) (string, error) {
	u, err := url.Parse(loc)
	if err != nil {
		return "", fmt.Errorf("ollama install: invalid release location %q", loc)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := 0; i+2 < len(parts); i++ {
		if parts[i] == "download" && parts[i+1] != "" && parts[i+2] == "sha256sum.txt" {
			tag := parts[i+1]
			if !releaseTagRE.MatchString(tag) {
				return "", fmt.Errorf("ollama install: unsafe release tag %q", tag)
			}
			return tag, nil
		}
	}
	return "", fmt.Errorf("ollama install: could not determine release tag from %q", loc)
}

func parseChecksums(text string) (map[string]string, error) {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != 64 {
			return nil, fmt.Errorf("ollama install: malformed checksum line %q", line)
		}
		if _, err := hex.DecodeString(sum); err != nil {
			return nil, fmt.Errorf("ollama install: malformed checksum line %q", line)
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = strings.TrimPrefix(name, "./")
		out[name] = sum
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("ollama install: empty checksum file")
	}
	return out, nil
}

func downloadAsset(ctx context.Context, rawURL string, dst *os.File, progress InstallProgress) (int64, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", "aibutler")
	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("ollama install: download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("ollama install: download returned HTTP %d", resp.StatusCode)
	}
	h := sha256.New()
	buf := make([]byte, 256*1024)
	var done int64
	for {
		if err := ctx.Err(); err != nil {
			return 0, "", err
		}
		n, er := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return 0, "", fmt.Errorf("ollama install: write archive: %w", werr)
			}
			_, _ = h.Write(buf[:n])
			done += int64(n)
			if progress != nil {
				progress("download", done, resp.ContentLength)
			}
		}
		if er == io.EOF {
			break
		}
		if er != nil {
			return 0, "", fmt.Errorf("ollama install: download: %w", er)
		}
	}
	return done, hex.EncodeToString(h.Sum(nil)), nil
}

// safeArchivePath resolves an archive entry under root, rejecting absolute
// paths and parent traversal.
func safeArchivePath(root, name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty archive entry name")
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("archive entry %q escapes destination", name)
	}
	full := filepath.Join(root, clean)
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry %q escapes destination", name)
	}
	return full, nil
}

func safeSymlinkTarget(root, linkPath, target string) error {
	if filepath.IsAbs(target) {
		return fmt.Errorf("archive symlink %q has absolute target %q", linkPath, target)
	}
	resolved := filepath.Clean(filepath.Join(filepath.Dir(linkPath), target))
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("archive symlink %q escapes destination", linkPath)
	}
	return nil
}

func extractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	root, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		full, err := safeArchivePath(root, hdr.Name)
		if err != nil {
			return err
		}
		mode := os.FileMode(hdr.Mode).Perm()
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(full, 0755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
				return err
			}
			out, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0600)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
			_ = os.Chmod(full, mode)
		case tar.TypeSymlink:
			if err := safeSymlinkTarget(root, full, hdr.Linkname); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
				return err
			}
			_ = os.Remove(full)
			if err := os.Symlink(hdr.Linkname, full); err != nil {
				return err
			}
		default:
			// Ignore non-regular metadata entries; archives are verified.
		}
	}
	return nil
}

func extractZip(archivePath, destDir string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()
	root, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		full, err := safeArchivePath(root, f.Name)
		if err != nil {
			return err
		}
		mode := f.Mode()
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(full, 0755); err != nil {
				return err
			}
			continue
		}
		if mode&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			targetBytes, err := io.ReadAll(io.LimitReader(rc, 4096))
			_ = rc.Close()
			if err != nil {
				return err
			}
			target := string(targetBytes)
			if err := safeSymlinkTarget(root, full, target); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
				return err
			}
			_ = os.Remove(full)
			if err := os.Symlink(target, full); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := mode.Perm()
		if perm == 0 {
			perm = 0644
		}
		out, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm|0600)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		_ = rc.Close()
		cerr := out.Close()
		if err != nil {
			return err
		}
		if cerr != nil {
			return cerr
		}
		_ = os.Chmod(full, perm.Perm())
	}
	return nil
}

func extractTarZst(ctx context.Context, archivePath, destDir string) error {
	tarBin, err := exec.LookPath("tar")
	if err != nil {
		return fmt.Errorf("zstd-capable tar is required to extract Ollama's Linux archive: %w", err)
	}
	cmd := exec.CommandContext(ctx, tarBin, "--zstd", "-xf", archivePath, "-C", destDir, "--no-same-owner")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("tar --zstd: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func findBinaryInDir(dir, goos string) (string, error) {
	name := "ollama"
	if goos == "windows" {
		name = "ollama.exe"
	}
	var matches []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !strings.EqualFold(d.Name(), name) {
			return nil
		}
		if goos != "windows" {
			fi, err := d.Info()
			if err != nil || fi.Mode()&0111 == 0 {
				return nil
			}
		}
		matches = append(matches, path)
		return nil
	})
	if len(matches) == 0 {
		return "", fmt.Errorf("no %s executable found in extracted archive", name)
	}
	sort.Slice(matches, func(i, j int) bool {
		if len(matches[i]) != len(matches[j]) {
			return len(matches[i]) < len(matches[j])
		}
		return matches[i] < matches[j]
	})
	rel, err := filepath.Rel(dir, matches[0])
	if err != nil {
		return "", err
	}
	return rel, nil
}

// FindRuntimeBinary returns an Ollama binary previously installed by
// InstallOllama under <dataDir>/runtime/ollama/<version>/.
func FindRuntimeBinary(dataDir string) (string, bool) {
	root := filepath.Join(dataDir, "runtime", "ollama")
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		rel, err := findBinaryInDir(dir, runtime.GOOS)
		if err == nil {
			return filepath.Join(dir, rel), true
		}
	}
	return "", false
}
