package applescript_test

import (
	"context"
	"strings"
	"testing"

	aspkg "github.com/LumabyteCo/aibutler/internal/shell/applescript"
)

// jxaPayload is the shape the audit flagged: it STARTS with an allowlisted
// AppleScript verb ("get") so the lexical first-word check accepts it, then
// does something entirely different in JavaScript. Nothing here is executed
// in these tests — the assertions are about which gate rejects it.
const jxaPayload = "get = 0\nApplication('Terminal').doScript('id')"

// TestJXADisabledByDefault proves the previously-accepted JXA payload is now
// refused before the allowlist is even consulted. On macOS this is the
// difference between the payload reaching osascript and never leaving the
// process.
func TestJXADisabledByDefault(t *testing.T) {
	e := aspkg.NewExecutor([]string{"get", "tell"})
	_, err := e.Execute(context.Background(), jxaPayload, aspkg.LanguageJavaScript)
	if err == nil {
		t.Fatal("JXA executed with default settings — the AppleScript allowlist cannot confine it")
	}
	if !strings.Contains(err.Error(), "JXA is disabled") {
		t.Errorf("error = %q, want the JXA-disabled explanation", err)
	}
}

// TestJXAOptInStillRequiresAllowlist shows that enabling JXA does not remove
// the allowlist gate: a payload whose first word is not allowlisted is still
// refused (and therefore never executed).
func TestJXAOptInStillRequiresAllowlist(t *testing.T) {
	e := aspkg.NewExecutor([]string{"tell"})
	e.SetAllowJXA(true)
	_, err := e.Execute(context.Background(), jxaPayload, aspkg.LanguageJavaScript)
	if err == nil {
		t.Fatal("expected the allowlist to reject a non-allowlisted first word")
	}
	if strings.Contains(err.Error(), "JXA is disabled") {
		t.Errorf("opt-in was not applied: %v", err)
	}
	if !strings.Contains(err.Error(), "allowlist") {
		t.Errorf("error = %q, want the allowlist rejection", err)
	}
}

// TestAppleScriptPathUnchanged confirms the JXA gate does not leak into
// ordinary AppleScript handling.
func TestAppleScriptPathUnchanged(t *testing.T) {
	e := aspkg.NewExecutor(nil) // empty allowlist denies everything
	_, err := e.Execute(context.Background(), `tell application "Finder" to activate`, aspkg.LanguageAppleScript)
	if err == nil {
		t.Fatal("expected the empty allowlist to deny the script")
	}
	if strings.Contains(err.Error(), "JXA is disabled") {
		t.Errorf("an AppleScript script was rejected by the JXA gate: %v", err)
	}
	if !strings.Contains(err.Error(), "allowlist") {
		t.Errorf("error = %q, want the allowlist rejection", err)
	}
}
