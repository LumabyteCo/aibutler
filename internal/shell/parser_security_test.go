package shell_test

import (
	"fmt"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/config"
	"github.com/LumabyteCo/aibutler/internal/shell"
)

// defaultPolicyError runs a command through the exact gates shell.exec
// applies — parse, AST validation, then the shipped default allowlist — and
// returns nil only if all three accept it. Nothing is executed.
func defaultPolicyError(t *testing.T, command string) error {
	t.Helper()
	prog, err := shell.Parse(command)
	if err != nil {
		return err
	}
	if err := shell.Validate(prog); err != nil {
		return err
	}
	defaults := config.Default().Configurations.Security.Shell.Allowed
	name := shell.ExtractCommandName(prog)
	if !shell.MatchAllowlist(defaults, name) {
		return fmt.Errorf("command %q is not in the default allowlist", name)
	}
	return nil
}

// TestDefaultShellPolicyBlocksDelegatedExecution proves the default policy
// cannot be turned into arbitrary execution or file writes through
// *arguments*, which the first-command allowlist never inspects.
func TestDefaultShellPolicyBlocksDelegatedExecution(t *testing.T) {
	cases := map[string]string{
		"env delegates to a shell":         "env sh -c 'id'",
		"env delegates to bash":            "env bash -c 'id'",
		"env delegates to python":          "env python3 -c 'import os; os.system(\"id\")'",
		"find -exec runs a command":        "find . -exec rm {} +",
		"find -execdir runs a command":     "find . -execdir rm {} +",
		"find -ok prompts to run":          "find . -ok rm {} +",
		"find -delete removes files":       "find . -name logs -delete",
		"output redirection writes a file": "echo hi > /tmp/aibutler-policy-test",
		"append redirection":               "echo hi >> /tmp/aibutler-policy-test",
		"input redirection":                "cat < /etc/passwd",
	}
	for name, command := range cases {
		t.Run(name, func(t *testing.T) {
			if err := defaultPolicyError(t, command); err == nil {
				t.Fatalf("%q was ACCEPTED by the default shell policy", command)
			}
		})
	}
}

// TestDefaultShellPolicyAllowsReadOnlyCommands is the positive control: the
// hardening must not break the everyday read-only commands the defaults are
// for.
func TestDefaultShellPolicyAllowsReadOnlyCommands(t *testing.T) {
	for _, command := range []string{
		"ls -la",
		"cat go.mod",
		"head -5 go.mod",
		"grep module go.mod",
		"wc -l go.mod",
		"find . -type f",
		"find . -name README.md",
		"printenv HOME",
		"echo hello",
		"pwd",
		"date",
		"sort go.mod",
	} {
		t.Run(command, func(t *testing.T) {
			if err := defaultPolicyError(t, command); err != nil {
				t.Errorf("%q was rejected: %v", command, err)
			}
		})
	}
}

// TestEnvIsNotADefaultCommand pins the policy decision: env is out of the
// defaults because it executes whatever it is handed, printenv stays.
func TestEnvIsNotADefaultCommand(t *testing.T) {
	defaults := config.Default().Configurations.Security.Shell.Allowed
	if shell.MatchAllowlist(defaults, "env") {
		t.Error("env is back in the default allowlist — `env sh -c ...` bypasses the first-command check")
	}
	if !shell.MatchAllowlist(defaults, "printenv") {
		t.Error("printenv should remain available for reading environment variables")
	}
}
