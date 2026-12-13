package voice

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCommandSTTRejectsTraversalFormat is the regression test for an
// arbitrary-file-write primitive. voice.transcribe accepts `format` as a free
// string and unknown formats reach this provider unchanged, where it was
// joined as filepath.Join(dir, "input."+format). A format of
// "x/../../<name>" escaped the temp dir and wrote attacker-controlled bytes
// outside it (and the deferred RemoveAll(dir) did not clean that up).
//
// The assertion that matters is the file's absence, not the error: the old
// code also returned an error later (no transcript was produced), so an
// error-only assertion would pass on the vulnerable version too.
func TestCommandSTTRejectsTraversalFormat(t *testing.T) {
	name := fmt.Sprintf("aibutler-traversal-poc-%d", time.Now().UnixNano())
	escaped := filepath.Join(os.TempDir(), name)
	// Clean up even when run against the vulnerable implementation.
	_ = os.Remove(escaped)
	t.Cleanup(func() { _ = os.Remove(escaped) })

	p := NewCommandSTTProvider([]string{"/bin/true"})
	_, err := p.Transcribe(context.Background(), []byte("attacker-controlled-bytes"), AudioFormat("x/../../"+name))
	if err == nil {
		t.Fatal("expected a traversal format to be rejected")
	}
	if !strings.Contains(err.Error(), "format") {
		t.Errorf("error = %q, want it to name the audio format as the problem", err)
	}
	if _, statErr := os.Stat(escaped); statErr == nil {
		t.Fatalf("attacker-controlled bytes were written outside the STT temp dir at %s", escaped)
	} else if !os.IsNotExist(statErr) {
		t.Fatalf("stat %s: %v", escaped, statErr)
	}
}

// TestCommandSTTRejectsMetacharacterFormat covers the second half of the same
// hole: shell metacharacters in the format became part of the {audio} path,
// which is dangerous for interpreter-form STT configurations that embed
// {audio} inside a script string.
func TestCommandSTTRejectsMetacharacterFormat(t *testing.T) {
	for _, format := range []string{
		"wav;rm -rf ~", "wav$(id)", "wav`id`", "wav|id", "wav&id",
		"wav/x", "../wav", "wav..", "..", "w av", "wav\nid",
	} {
		t.Run(fmt.Sprintf("%q", format), func(t *testing.T) {
			p := NewCommandSTTProvider([]string{"/bin/true"})
			if _, err := p.Transcribe(context.Background(), []byte("x"), AudioFormat(format)); err == nil {
				t.Fatalf("format %q was accepted", format)
			}
		})
	}
}

// TestCommandSTTAcceptsKnownFormats is the positive control: the allowlist
// must not break legitimate transcription. A real transcriber stub writes
// the transcript the contract requires.
func TestCommandSTTAcceptsKnownFormats(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "transcribe.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf 'transcript ok' > \"$1/out.txt\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	for _, format := range []string{"", "wav", ".wav", "WAV", "mp3", "webm", "flac", "m4a", "s16le"} {
		t.Run(fmt.Sprintf("%q", format), func(t *testing.T) {
			p := NewCommandSTTProvider([]string{script, "{dir}"})
			res, err := p.Transcribe(context.Background(), []byte("RIFFfake"), AudioFormat(format))
			if err != nil {
				t.Fatalf("Transcribe with format %q: %v", format, err)
			}
			if res.Text != "transcript ok" {
				t.Errorf("text = %q, want the stub transcript", res.Text)
			}
		})
	}
}
