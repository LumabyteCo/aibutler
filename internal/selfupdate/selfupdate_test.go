package selfupdate

import (
	"archive/tar"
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
	"sync"
	"testing"
)

type updateFixture struct {
	tag         string
	version     string
	archiveName string
	archive     []byte
	checksums   string
	bundle      string
}

func makeUpdateFixture(t *testing.T, version string, archiveOverride []byte) updateFixture {
	t.Helper()
	tag := "v" + version
	archiveName := fmt.Sprintf("aibutler_%s_linux_amd64.tar.gz", version)
	script := "#!/bin/sh\n" +
		"if [ \"${1:-}\" = \"version\" ]; then echo \"aibutler v" + version + "\"; exit 0; fi\n" +
		"exit 0\n"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "aibutler", Mode: 0755, Size: int64(len(script))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(script)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	archive := buf.Bytes()
	sum := sha256.Sum256(archive)
	if archiveOverride != nil {
		archive = archiveOverride
	}
	return updateFixture{
		tag:         tag,
		version:     version,
		archiveName: archiveName,
		archive:     archive,
		checksums:   fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName),
		bundle:      `{"fake":"sigstore-bundle"}`,
	}
}

type updateServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []string
}

func newUpdateServer(t *testing.T, fx updateFixture, missingBundle bool) *updateServer {
	t.Helper()
	us := &updateServer{}
	us.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		us.mu.Lock()
		us.requests = append(us.requests, r.Method+" "+r.URL.Path)
		us.mu.Unlock()
		base := "/releases/download/" + fx.tag + "/"
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/"+fx.tag, http.StatusFound)
		case "/releases/tag/" + fx.tag:
			w.WriteHeader(http.StatusOK)
		case base + "checksums.txt":
			_, _ = w.Write([]byte(fx.checksums))
		case base + "checksums.txt.sigstore.json":
			if missingBundle {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(fx.bundle))
		case base + fx.archiveName:
			_, _ = w.Write(fx.archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(us.Close)
	return us
}

func (us *updateServer) count(prefix string) int {
	us.mu.Lock()
	defer us.mu.Unlock()
	n := 0
	for _, r := range us.requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

func writeFakeBinary(t *testing.T, dir, name, version string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	script := "#!/bin/sh\nif [ \"${1:-}\" = \"version\" ]; then echo \"aibutler v" + version + "\"; exit 0; fi\n"
	if err := os.WriteFile(p, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return p
}

func updateOptions(t *testing.T, serverURL, target, cosign string) Options {
	t.Helper()
	return Options{
		CurrentVersion: "0.8.0",
		TargetPath:     target,
		ReleaseBaseURL: serverURL + "/releases",
		CosignPath:     cosign,
		GOOS:           "linux",
		GOARCH:         "amd64",
	}
}

func TestRunUpdatesVerifiedRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake release binary uses a POSIX shell script")
	}
	fx := makeUpdateFixture(t, "9.9.9", nil)
	srv := newUpdateServer(t, fx, false)
	dir := t.TempDir()
	target := writeFakeBinary(t, dir, "aibutler", "0.8.0")
	argsLog := filepath.Join(dir, "cosign-args.txt")
	cosign := filepath.Join(dir, "cosign")
	if err := os.WriteFile(cosign, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \""+argsLog+"\"\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}

	res, err := Run(context.Background(), updateOptions(t, srv.URL, target, cosign))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Updated || res.LatestTag != "v9.9.9" || res.LatestVersion != "9.9.9" {
		t.Errorf("result = %+v", res)
	}
	if res.BinaryPath != target {
		t.Errorf("binary path = %q, want %q", res.BinaryPath, target)
	}
	newContent, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(newContent), "aibutler v9.9.9") {
		t.Errorf("target was not replaced with new binary: %s", newContent)
	}
	if backups, _ := filepath.Glob(filepath.Join(dir, ".aibutler-backup-*")); len(backups) != 0 {
		t.Errorf("backup file should be removed after successful update: %v", backups)
	}
	args, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"verify-blob",
		"--bundle",
		"--certificate-identity",
		"https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/v9.9.9",
		"--certificate-oidc-issuer",
		"https://token.actions.githubusercontent.com",
	} {
		if !strings.Contains(string(args), want) {
			t.Errorf("cosign args missing %q:\n%s", want, args)
		}
	}
}

func TestRunCheckOnlyAndUpToDate(t *testing.T) {
	fx := makeUpdateFixture(t, "9.9.9", nil)
	srv := newUpdateServer(t, fx, false)
	target := writeFakeBinary(t, t.TempDir(), "aibutler", "0.8.0")
	cosign := "/nonexistent-cosign" // check-only must not need cosign

	res, err := Run(context.Background(), func() Options {
		o := updateOptions(t, srv.URL, target, cosign)
		o.CheckOnly = true
		return o
	}())
	if err != nil {
		t.Fatalf("check-only Run: %v", err)
	}
	if res.Updated || res.UpToDate || res.LatestTag != "v9.9.9" {
		t.Errorf("check-only result = %+v", res)
	}
	if srv.count("GET /releases/download/") != 0 {
		t.Errorf("check-only downloaded release assets: %v", srv.requests)
	}

	res, err = Run(context.Background(), Options{
		CurrentVersion: "9.9.9",
		TargetPath:     target,
		ReleaseBaseURL: srv.URL + "/releases",
		CosignPath:     cosign,
		GOOS:           "linux",
		GOARCH:         "amd64",
	})
	if err != nil {
		t.Fatalf("up-to-date Run: %v", err)
	}
	if !res.UpToDate || res.Updated {
		t.Errorf("up-to-date result = %+v", res)
	}
	if srv.count("GET /releases/download/") != 0 {
		t.Errorf("up-to-date run downloaded release assets: %v", srv.requests)
	}
}

func TestRunRejectsBadSignature(t *testing.T) {
	fx := makeUpdateFixture(t, "9.9.9", nil)
	srv := newUpdateServer(t, fx, false)
	dir := t.TempDir()
	target := writeFakeBinary(t, dir, "aibutler", "0.8.0")
	oldContent, _ := os.ReadFile(target)
	cosign := filepath.Join(dir, "cosign")
	if err := os.WriteFile(cosign, []byte("#!/bin/sh\necho 'bad signature' >&2\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	_, err := Run(context.Background(), updateOptions(t, srv.URL, target, cosign))
	if err == nil {
		t.Fatal("expected signature verification failure")
	}
	if !strings.Contains(err.Error(), "cosign signature verification failed") {
		t.Errorf("error = %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != string(oldContent) {
		t.Error("target binary changed after signature failure")
	}
	if srv.count("GET /releases/download/v9.9.9/aibutler_") != 0 {
		t.Errorf("archive downloaded despite signature failure: %v", srv.requests)
	}
}

func TestRunRejectsTamperedArchive(t *testing.T) {
	fx := makeUpdateFixture(t, "9.9.9", nil)
	fx.archive = append([]byte{}, fx.archive...)
	fx.archive[len(fx.archive)-1] ^= 0xff
	srv := newUpdateServer(t, fx, false)
	dir := t.TempDir()
	target := writeFakeBinary(t, dir, "aibutler", "0.8.0")
	oldContent, _ := os.ReadFile(target)
	cosign := filepath.Join(dir, "cosign")
	if err := os.WriteFile(cosign, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	_, err := Run(context.Background(), updateOptions(t, srv.URL, target, cosign))
	if err == nil {
		t.Fatal("expected checksum failure")
	}
	if !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Errorf("error = %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != string(oldContent) {
		t.Error("target binary changed after checksum failure")
	}
}

func TestRunRejectsUnsignedRelease(t *testing.T) {
	fx := makeUpdateFixture(t, "9.9.9", nil)
	srv := newUpdateServer(t, fx, true)
	target := writeFakeBinary(t, t.TempDir(), "aibutler", "0.8.0")
	_, err := Run(context.Background(), updateOptions(t, srv.URL, target, "/nonexistent"))
	if err == nil {
		t.Fatal("expected unsigned release failure")
	}
	if !strings.Contains(err.Error(), "not signed") {
		t.Errorf("error = %v", err)
	}
}

func TestRunRollsBackWhenPostInstallVerificationFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake release binary uses a POSIX shell script")
	}
	fx := makeUpdateFixture(t, "9.9.9", nil)
	srv := newUpdateServer(t, fx, false)
	dir := t.TempDir()
	target := writeFakeBinary(t, dir, "aibutler", "0.8.0")
	oldContent, _ := os.ReadFile(target)
	cosign := filepath.Join(dir, "cosign")
	if err := os.WriteFile(cosign, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	opts := updateOptions(t, srv.URL, target, cosign)
	opts.verify = func(path string) error {
		if filepath.Clean(path) == filepath.Clean(target) {
			return fmt.Errorf("simulated post-install verification failure")
		}
		return defaultVerify(path, "9.9.9")
	}
	_, err := Run(context.Background(), opts)
	if err == nil {
		t.Fatal("expected post-install verification failure")
	}
	if !strings.Contains(err.Error(), "restored previous binary") {
		t.Errorf("error = %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != string(oldContent) {
		t.Errorf("rollback did not restore previous binary:\n%s", got)
	}
	if backups, _ := filepath.Glob(filepath.Join(dir, ".aibutler-backup-*")); len(backups) != 0 {
		t.Errorf("backup file should be moved back to target on rollback: %v", backups)
	}
}

func TestValidateBaseRejectsInsecureRemote(t *testing.T) {
	if _, err := validateBase("http://example.com/releases"); err == nil {
		t.Fatal("expected http remote base to be rejected")
	}
	if _, err := validateBase("http://127.0.0.1:8080/releases"); err != nil {
		t.Fatalf("localhost http base should be allowed for tests: %v", err)
	}
	if _, err := validateBase("https://github.com/LumabyteCo/aibutler/releases"); err != nil {
		t.Fatalf("https base: %v", err)
	}
}

func TestArchiveNameMatchesGoReleaser(t *testing.T) {
	cases := []struct {
		goos, goarch, want string
	}{
		{"linux", "amd64", "aibutler_0.9.0_linux_amd64.tar.gz"},
		{"linux", "arm64", "aibutler_0.9.0_linux_arm64.tar.gz"},
		{"linux", "arm", "aibutler_0.9.0_linux_armv7.tar.gz"},
		{"linux", "riscv64", "aibutler_0.9.0_linux_riscv64.tar.gz"},
		{"darwin", "arm64", "aibutler_0.9.0_darwin_arm64.tar.gz"},
		{"windows", "amd64", "aibutler_0.9.0_windows_amd64.zip"},
	}
	for _, tc := range cases {
		osName, archName, _, _, err := platformInfo(tc.goos, tc.goarch)
		if err != nil {
			t.Fatalf("platformInfo(%s/%s): %v", tc.goos, tc.goarch, err)
		}
		if got := archiveName("0.9.0", osName, archName); got != tc.want {
			t.Errorf("archiveName(%s/%s) = %q, want %q", tc.goos, tc.goarch, got, tc.want)
		}
	}
}
