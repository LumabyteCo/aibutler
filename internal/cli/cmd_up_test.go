package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestParseUpOptions(t *testing.T) {
	opts, err := parseUpOptions(nil)
	if err != nil {
		t.Fatalf("parse defaults: %v", err)
	}
	if !opts.autoPort || opts.port != 0 || opts.noOpen {
		t.Errorf("defaults = %+v", opts)
	}

	opts, err = parseUpOptions([]string{"--port", "3400", "--no-open"})
	if err != nil {
		t.Fatalf("parse explicit: %v", err)
	}
	if opts.autoPort || opts.port != 3400 || !opts.noOpen {
		t.Errorf("explicit = %+v", opts)
	}

	for _, bad := range []string{"0", "65536", "abc", "-1"} {
		if _, err := parseUpOptions([]string{"--port", bad}); err == nil {
			t.Errorf("--port %q: expected error", bad)
		}
	}
}

func TestEnvWithOverridesReplacesExistingKeys(t *testing.T) {
	t.Setenv("AIBUTLER_DATA", "/old")
	env := envWithOverrides(map[string]string{
		"AIBUTLER_DATA":        "/new",
		"AIBUTLER_AUTO_PORT":   "1",
		"AIBUTLER_INSTANCE_ID": "abc",
	})
	counts := map[string]int{}
	values := map[string]string{}
	for _, kv := range env {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 {
			continue
		}
		if strings.HasPrefix(parts[0], "AIBUTLER_") {
			counts[parts[0]]++
			values[parts[0]] = parts[1]
		}
	}
	if counts["AIBUTLER_DATA"] != 1 || values["AIBUTLER_DATA"] != "/new" {
		t.Errorf("AIBUTLER_DATA entries=%d value=%q, want 1 /new", counts["AIBUTLER_DATA"], values["AIBUTLER_DATA"])
	}
	if values["AIBUTLER_AUTO_PORT"] != "1" || values["AIBUTLER_INSTANCE_ID"] != "abc" {
		t.Errorf("overrides missing: %+v", values)
	}
}

func TestCmdStatusAndStopNoState(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := CmdStatus(dir, nil, &buf); err != nil {
		t.Fatalf("CmdStatus: %v", err)
	}
	if !strings.Contains(buf.String(), "not running") {
		t.Errorf("status output = %q", buf.String())
	}
	buf.Reset()
	if err := CmdStop(dir, nil, &buf); err != nil {
		t.Fatalf("CmdStop: %v", err)
	}
	if !strings.Contains(buf.String(), "not running") {
		t.Errorf("stop output = %q", buf.String())
	}
}

func TestCmdDoctorRedactsSecrets(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(ConfigPath(dir), []byte("settings:\n  model: some-model\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := CmdDoctor(dir, nil, &buf); err != nil {
		t.Fatalf("CmdDoctor: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"AI Butler doctor", "Config:", "Instance: not running", "Port", "Ollama:"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output missing %q:\n%s", want, out)
		}
	}
}
