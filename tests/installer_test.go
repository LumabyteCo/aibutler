package tests

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

type installerFixture struct {
	tag         string
	version     string
	archiveName string
	archive     []byte
	checksums   string
	bundle      string
}

func installerPlatform(t *testing.T) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell installer tests require a POSIX shell")
	}
	arch := runtime.GOARCH
	switch arch {
	case "amd64", "arm64":
		return runtime.GOOS, arch
	case "arm":
		return runtime.GOOS, "armv7"
	default:
		t.Skipf("no installer fixture for %s/%s", runtime.GOOS, arch)
		return "", ""
	}
}

func buildInstallerFixture(t *testing.T, version string, failingBinary bool) installerFixture {
	t.Helper()
	tag := "v" + version
	osName, archName := installerPlatform(t)
	archiveName := fmt.Sprintf("aibutler_%s_%s_%s.tar.gz", version, osName, archName)

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	script := "#!/bin/sh\n" +
		"if [ \"${1:-}\" = \"version\" ]; then echo \"aibutler v" + version + "\"; exit 0; fi\n" +
		"printf '%s\\n' \"$@\" > \"$TEST_UP_MARKER\"\n"
	if failingBinary {
		script = "#!/bin/sh\nexit 42\n"
	}
	if err := tw.WriteHeader(&tar.Header{
		Name: "aibutler",
		Mode: 0755,
		Size: int64(len(script)),
	}); err != nil {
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
	sum := sha256.Sum256(buf.Bytes())
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName)
	return installerFixture{
		tag:         tag,
		version:     version,
		archiveName: archiveName,
		archive:     buf.Bytes(),
		checksums:   checksums,
		bundle:      `{"fake":"sigstore-bundle"}`,
	}
}

func newInstallerServer(t *testing.T, fx installerFixture, opts map[string]bool) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	requests := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()
		base := "/releases/download/" + fx.tag + "/"
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/"+fx.tag, http.StatusFound)
		case "/releases/tag/" + fx.tag:
			w.WriteHeader(http.StatusOK)
		case base + "checksums.txt":
			_, _ = w.Write([]byte(fx.checksums))
		case base + "checksums.txt.sigstore.json":
			if opts["missing_bundle"] {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(fx.bundle))
		case base + fx.archiveName:
			if opts["missing_archive"] {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(fx.archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writeInstallerHelper(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0755); err != nil {
		t.Fatal(err)
	}
	return p
}

func installerEnv(overrides map[string]string) []string {
	skip := map[string]bool{}
	for k := range overrides {
		skip[k] = true
	}
	var env []string
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i >= 0 && skip[kv[:i]] {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

type installerRun struct {
	out      string
	err      error
	argsLog  string
	marker   string
	destPath string
}

func runShellInstaller(t *testing.T, fx installerFixture, serverBase string, envOverrides map[string]string) installerRun {
	t.Helper()
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "cosign-args.txt")
	marker := filepath.Join(dir, "up-marker.txt")
	installDir := filepath.Join(dir, "bin")
	cosign := writeInstallerHelper(t, dir, "cosign", "#!/bin/sh\n"+
		"printf '%s\\n' \"$@\" > \"$TEST_COSIGN_ARGS\"\n"+
		"if [ \"${TEST_COSIGN_FAIL:-}\" = \"1\" ]; then echo 'fake cosign failure' >&2; exit 1; fi\n"+
		"exit 0\n")
	env := map[string]string{
		"AIBUTLER_RELEASES_BASE_URL": serverBase + "/releases",
		"AIBUTLER_COSIGN":            cosign,
		"AIBUTLER_INSTALL_DIR":       installDir,
		"AIBUTLER_NO_UP":             "",
		"AIBUTLER_VERSION":           "",
		"TEST_COSIGN_ARGS":           argsLog,
		"TEST_UP_MARKER":             marker,
	}
	for k, v := range envOverrides {
		env[k] = v
	}
	cmd := exec.Command("sh", "../website/public/install.sh", "--no-open")
	cmd.Env = installerEnv(env)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	run := installerRun{out: out.String(), err: err, destPath: filepath.Join(installDir, "aibutler")}
	if b, rerr := os.ReadFile(argsLog); rerr == nil {
		run.argsLog = string(b)
	}
	if b, rerr := os.ReadFile(marker); rerr == nil {
		run.marker = string(b)
	}
	return run
}

func TestShellInstallerVerifiesSignatureChecksumAndRunsUp(t *testing.T) {
	fx := buildInstallerFixture(t, "9.9.9", false)
	srv := newInstallerServer(t, fx, nil)

	// No AIBUTLER_VERSION: resolve through the latest-release redirect.
	run := runShellInstaller(t, fx, srv.URL, nil)
	if run.err != nil {
		t.Fatalf("installer failed: %v\n%s", run.err, run.out)
	}
	for _, want := range []string{"Signature verified", "Archive checksum verified", "Installed"} {
		if !strings.Contains(run.out, want) {
			t.Errorf("installer output missing %q:\n%s", want, run.out)
		}
	}
	fi, err := os.Stat(run.destPath)
	if err != nil {
		t.Fatalf("installed binary missing: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0755 {
		t.Errorf("installed binary mode = %04o, want 0755", perm)
	}
	if run.marker != "up\n--no-open\n" {
		t.Errorf("forwarded up args marker = %q, want up + --no-open", run.marker)
	}
	for _, want := range []string{
		"verify-blob",
		"--bundle",
		"--certificate-identity",
		"https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/v9.9.9",
		"--certificate-oidc-issuer",
		"https://token.actions.githubusercontent.com",
	} {
		if !strings.Contains(run.argsLog, want) {
			t.Errorf("cosign args missing %q:\n%s", want, run.argsLog)
		}
	}
}

func TestShellInstallerRejectsTamperedArchive(t *testing.T) {
	fx := buildInstallerFixture(t, "9.9.9", false)
	// Replace the archive after computing checksums so verification must fail.
	fx.archive = append([]byte{}, fx.archive...)
	fx.archive[len(fx.archive)-1] ^= 0xff
	srv := newInstallerServer(t, fx, nil)

	run := runShellInstaller(t, fx, srv.URL, map[string]string{"AIBUTLER_VERSION": "v9.9.9"})
	if run.err == nil {
		t.Fatalf("installer should reject a tampered archive:\n%s", run.out)
	}
	if !strings.Contains(run.out, "SHA-256 mismatch") {
		t.Errorf("output missing SHA-256 mismatch:\n%s", run.out)
	}
	if _, err := os.Stat(run.destPath); !os.IsNotExist(err) {
		t.Errorf("binary should not be installed after checksum failure")
	}
	if run.marker != "" {
		t.Errorf("aibutler up should not run after checksum failure")
	}
}

func TestShellInstallerRejectsBadSignature(t *testing.T) {
	fx := buildInstallerFixture(t, "9.9.9", false)
	srv := newInstallerServer(t, fx, nil)

	run := runShellInstaller(t, fx, srv.URL, map[string]string{
		"AIBUTLER_VERSION": "9.9.9",
		"TEST_COSIGN_FAIL": "1",
	})
	if run.err == nil {
		t.Fatalf("installer should fail when cosign rejects the signature:\n%s", run.out)
	}
	if !strings.Contains(run.out, "cosign signature verification failed") {
		t.Errorf("output missing signature failure:\n%s", run.out)
	}
	if _, err := os.Stat(run.destPath); !os.IsNotExist(err) {
		t.Errorf("binary should not be installed after signature failure")
	}
}

func TestShellInstallerRequiresSignatureBundle(t *testing.T) {
	fx := buildInstallerFixture(t, "9.9.9", false)
	srv := newInstallerServer(t, fx, map[string]bool{"missing_bundle": true})

	run := runShellInstaller(t, fx, srv.URL, map[string]string{"AIBUTLER_VERSION": "v9.9.9"})
	if run.err == nil {
		t.Fatalf("installer should fail on an unsigned release:\n%s", run.out)
	}
	if !strings.Contains(run.out, "not signed") {
		t.Errorf("output missing unsigned-release message:\n%s", run.out)
	}
	if _, err := os.Stat(run.destPath); !os.IsNotExist(err) {
		t.Errorf("binary should not be installed without a signature bundle")
	}
}

func TestShellInstallerNoUpAndInstallOnly(t *testing.T) {
	fx := buildInstallerFixture(t, "9.9.9", false)
	srv := newInstallerServer(t, fx, nil)

	run := runShellInstaller(t, fx, srv.URL, map[string]string{
		"AIBUTLER_VERSION": "v9.9.9",
		"AIBUTLER_NO_UP":   "1",
	})
	if run.err != nil {
		t.Fatalf("install-only failed: %v\n%s", run.err, run.out)
	}
	if !strings.Contains(run.out, "Skipping 'aibutler up'") {
		t.Errorf("output missing skip message:\n%s", run.out)
	}
	if run.marker != "" {
		t.Errorf("aibutler up ran despite AIBUTLER_NO_UP=1: %q", run.marker)
	}
	if _, err := os.Stat(run.destPath); err != nil {
		t.Errorf("binary not installed: %v", err)
	}
}

func TestInstallerStaticChecks(t *testing.T) {
	sh, err := os.ReadFile("../website/public/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	ps, err := os.ReadFile("../website/public/install.ps1")
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"install.sh": string(sh), "install.ps1": string(ps)} {
		for _, want := range []string{
			"get.aibutler.dev",
			"verify-blob",
			"checksums.txt.sigstore.json",
			".github/workflows/release.yml",
			"https://token.actions.githubusercontent.com",
			"v3.1.7",
			"AIBUTLER_NO_UP",
		} {
			if !strings.Contains(content, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
	for _, want := range []string{
		"51c91de4d1a42872db0067b48518175e8cb08f6c1d53c21bdc8cb1c552f53afe",
		"b631fe3891235e5359c0564b789b958862b36cb16ef476954caac7e57c150522",
		"7dd158cb3845c25ff11f5c77b5aaaba22aa8cfeba4c891df0b7480127aca96ad",
	} {
		if !strings.Contains(string(sh), want) {
			t.Errorf("install.sh missing pinned cosign hash %s", want)
		}
	}
	if !strings.Contains(string(ps), "be12bfd0f59136ea1c044edbca976a15b448a931239c58e020edc90dd6721695") {
		t.Error("install.ps1 missing pinned cosign Windows SHA-256")
	}
}

func TestVercelConfigServesGetInstaller(t *testing.T) {
	raw, err := os.ReadFile("../website/vercel.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Redirects []struct {
			Source      string `json:"source"`
			Destination string `json:"destination"`
			Has         []struct {
				Type  string `json:"type"`
				Value string `json:"value"`
			} `json:"has"`
		} `json:"redirects"`
		Headers []struct {
			Source  string `json:"source"`
			Headers []struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			} `json:"headers"`
		} `json:"headers"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("parse vercel.json: %v", err)
	}
	foundRoot := false
	for _, rd := range cfg.Redirects {
		if rd.Source != "/" || rd.Destination != "/install.sh" {
			continue
		}
		for _, h := range rd.Has {
			if h.Type == "host" && h.Value == "get.aibutler.dev" {
				foundRoot = true
			}
		}
	}
	if !foundRoot {
		t.Error("vercel.json missing get.aibutler.dev root -> /install.sh redirect")
	}
	for _, want := range []string{"/install.sh", "/install.ps1"} {
		if _, err := os.Stat(filepath.Join("..", "website", "public", want)); err != nil {
			t.Errorf("website/public%s missing: %v", want, err)
		}
		headered := false
		for _, h := range cfg.Headers {
			if h.Source == want {
				for _, hh := range h.Headers {
					if hh.Key == "Content-Type" {
						headered = true
					}
				}
			}
		}
		if !headered {
			t.Errorf("vercel.json missing Content-Type header for %s", want)
		}
	}
}

func TestReleaseWorkflowSignsAndAttests(t *testing.T) {
	raw, err := os.ReadFile("../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	wf := string(raw)
	for _, want := range []string{
		"id-token: write",
		"attestations: write",
		"cosign-release: 'v3.1.7'",
		"cosign sign-blob --yes",
		"cosign verify-blob",
		"gh release upload \"$TAG\" dist/checksums.txt.sigstore.json",
		"actions/attest-build-provenance@v4.2.2",
		"https://github.com/LumabyteCo/aibutler/.github/workflows/release.yml@refs/tags/${TAG}",
		"Require release tag ref",
		"Build & sign Docker image",
		"docker/build-push-action@v7",
		"cosign sign --yes",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("release.yml missing %q", want)
		}
	}
	dockerfile, err := os.ReadFile("../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ARG VERSION=", "internal/cli.Version=${VERSION}", "AIBUTLER_WEB_BIND=0.0.0.0", "AIBUTLER_LOCAL_AUTH=1"} {
		if !strings.Contains(string(dockerfile), want) {
			t.Errorf("Dockerfile missing %q", want)
		}
	}
}
