package localmodels

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func tarEntry(t *testing.T, name, content string, mode int64) ([]byte, []byte) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(content)), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), nil
}

func tarBytes(t *testing.T, entries []struct {
	name, content string
	mode          int64
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.content)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(0755)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func fakeReleaseServer(t *testing.T, asset string, payload []byte, checksum string) *httptest.Server {
	t.Helper()
	base := "/ollama/ollama/releases"
	mux := http.NewServeMux()
	mux.HandleFunc(base+"/latest/download/sha256sum.txt", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, base+"/download/v1.2.3/sha256sum.txt", http.StatusFound)
	})
	mux.HandleFunc(base+"/download/v1.2.3/sha256sum.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  ./%s\n", checksum, asset)
	})
	mux.HandleFunc(base+"/download/v1.2.3/"+asset, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		_, _ = w.Write(payload)
	})
	srv := httptest.NewServer(mux)
	old := githubReleasesBase
	githubReleasesBase = srv.URL + base
	t.Cleanup(func() {
		githubReleasesBase = old
		srv.Close()
	})
	return srv
}

func TestAssetForPlatform(t *testing.T) {
	cases := []struct {
		goos, goarch, want string
	}{
		{"darwin", "arm64", "ollama-darwin.tgz"},
		{"darwin", "amd64", "ollama-darwin.tgz"},
		{"linux", "amd64", "ollama-linux-amd64.tar.zst"},
		{"linux", "arm64", "ollama-linux-arm64.tar.zst"},
		{"windows", "amd64", "ollama-windows-amd64.zip"},
		{"windows", "arm64", "ollama-windows-arm64.zip"},
	}
	for _, c := range cases {
		got, _, err := assetForPlatform(c.goos, c.goarch)
		if err != nil || got != c.want {
			t.Errorf("assetForPlatform(%s,%s) = %q, %v, want %q", c.goos, c.goarch, got, err, c.want)
		}
	}
	if _, _, err := assetForPlatform("plan9", "mips"); err == nil {
		t.Error("expected unsupported platform error")
	}
}

func TestInstallForPlatformTarGz(t *testing.T) {
	payload := tarBytes(t, []struct {
		name, content string
		mode          int64
	}{
		{name: "ollama", content: "#!/bin/sh\necho ollama\n", mode: 0755},
		{name: "lib/readme.txt", content: "docs", mode: 0644},
	})
	fakeReleaseServer(t, "ollama-darwin.tgz", payload, sha256Hex(payload))
	dir := t.TempDir()
	var stages []string
	res, err := installForPlatform(context.Background(), dir, "darwin", "arm64", func(stage string, done, total int64) {
		if len(stages) == 0 || stages[len(stages)-1] != stage {
			stages = append(stages, stage)
		}
	})
	if err != nil {
		t.Fatalf("installForPlatform: %v", err)
	}
	if res.Version != "v1.2.3" || res.Asset != "ollama-darwin.tgz" || res.SHA256 != sha256Hex(payload) {
		t.Errorf("result = %+v", res)
	}
	if _, err := os.Stat(res.BinaryPath); err != nil {
		t.Fatalf("binary missing: %v", err)
	}
	if fi, err := os.Stat(res.BinaryPath); err != nil || fi.Mode()&0111 == 0 {
		t.Errorf("binary mode = %v (err %v), want executable", fi.Mode(), err)
	}
	if !strings.HasPrefix(res.InstallDir, filepath.Join(dir, "runtime", "ollama")) {
		t.Errorf("install dir = %q", res.InstallDir)
	}
	if got, ok := FindRuntimeBinary(dir); !ok || got != res.BinaryPath {
		t.Errorf("FindRuntimeBinary = %q %v, want %q", got, ok, res.BinaryPath)
	}
	wantStages := []string{"checksum", "download", "extract"}
	for _, want := range wantStages {
		found := false
		for _, s := range stages {
			if s == want {
				found = true
			}
		}
		if !found {
			t.Errorf("progress stages = %v, missing %q", stages, want)
		}
	}
}

func TestInstallForPlatformChecksumMismatch(t *testing.T) {
	payload := tarBytes(t, []struct {
		name, content string
		mode          int64
	}{{name: "ollama", content: "bin", mode: 0755}})
	fakeReleaseServer(t, "ollama-darwin.tgz", payload, strings.Repeat("0", 64))
	dir := t.TempDir()
	_, err := installForPlatform(context.Background(), dir, "darwin", "arm64", nil)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("err = %v, want SHA-256 mismatch", err)
	}
	if _, ok := FindRuntimeBinary(dir); ok {
		t.Error("binary should not be published after checksum mismatch")
	}
}

func TestInstallForPlatformZipWindows(t *testing.T) {
	payload := zipBytes(t, map[string]string{"ollama.exe": "MZ fake", "lib/readme.txt": "docs"})
	fakeReleaseServer(t, "ollama-windows-amd64.zip", payload, sha256Hex(payload))
	dir := t.TempDir()
	res, err := installForPlatform(context.Background(), dir, "windows", "amd64", nil)
	if err != nil {
		t.Fatalf("installForPlatform windows: %v", err)
	}
	if !strings.HasSuffix(res.BinaryPath, "ollama.exe") {
		t.Errorf("binary path = %q, want ollama.exe", res.BinaryPath)
	}
	if _, err := os.Stat(res.BinaryPath); err != nil {
		t.Errorf("binary missing: %v", err)
	}
}

func TestInstallRejectsArchivePathTraversal(t *testing.T) {
	payload := tarBytes(t, []struct {
		name, content string
		mode          int64
	}{{name: "../evil", content: "bad", mode: 0644}})
	fakeReleaseServer(t, "ollama-darwin.tgz", payload, sha256Hex(payload))
	dir := t.TempDir()
	_, err := installForPlatform(context.Background(), dir, "darwin", "arm64", nil)
	if err == nil || !strings.Contains(err.Error(), "escapes destination") {
		t.Fatalf("err = %v, want path traversal rejection", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "evil")); statErr == nil {
		t.Error("path traversal wrote outside extraction dir")
	}
}

func TestParseChecksums(t *testing.T) {
	h1 := strings.Repeat("a", 64)
	h2 := strings.Repeat("b", 64)
	sums, err := parseChecksums(h1 + "  ./ollama-darwin.tgz\n" + h2 + " *ollama-windows-amd64.zip\n" + "\n")
	if err != nil {
		t.Fatalf("parseChecksums: %v", err)
	}
	if sums["ollama-darwin.tgz"] != h1 || sums["ollama-windows-amd64.zip"] != h2 {
		t.Errorf("sums = %v", sums)
	}
	if _, err := parseChecksums("not-a-hash  ./x\n"); err == nil {
		t.Error("expected malformed checksum error")
	}
}

func TestVersionFromReleaseLocation(t *testing.T) {
	v, err := versionFromReleaseLocation("https://github.com/ollama/ollama/releases/download/v0.40.25/sha256sum.txt")
	if err != nil || v != "v0.40.25" {
		t.Errorf("version = %q err=%v", v, err)
	}
	if _, err := versionFromReleaseLocation("https://github.com/ollama/ollama/releases/download/bad%2f..%2f/sha256sum.txt"); err == nil {
		t.Error("expected unsafe tag error")
	}
}

var _ = runtime.GOOS
