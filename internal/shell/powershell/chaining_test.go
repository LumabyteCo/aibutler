package powershell

import "testing"

// TestStatementChainingCharQuoteAware pins both directions of the guard:
// nested commands must be caught even without statement separators, and
// ordinary quoted Windows paths must not be rejected.
func TestStatementChainingCharQuoteAware(t *testing.T) {
	cases := []struct {
		name    string
		command string
		want    string
	}{
		{"single cmdlet", `Get-Process -Name explorer`, ""},
		{"parenthesized nested command (the bypass)", `ls (Start-Process calc)`, "("},
		{"nested expression as an argument", `Get-Process (Get-Date)`, "("},
		{"dollar sub-expression", `Get-Date $(Remove-Item C:\x)`, "$("},
		{"array sub-expression", `Get-Date @(1,2)`, "@("},
		{"statement separator", `Get-Date; Remove-Item C:\x`, ";"},
		{"pipeline", `Get-ChildItem | ForEach-Object { $_ }`, "|"},
		{"call operator", `Get-Date & whoami`, "&"},
		{"backtick escape", "Get-Date `n Remove-Item C:\\x", "`"},
		{"newline", "Get-Date\nRemove-Item C:\\x", "\n"},

		{"double-quoted path with parentheses", `Get-ChildItem "C:\Program Files (x86)"`, ""},
		{"single-quoted path with parentheses", `Get-ChildItem 'C:\Program Files (x86)\app'`, ""},
		{"unquoted path without parentheses", `Get-ChildItem C:\Windows`, ""},
		{"semicolon inside a quoted argument is data", `Write-Output "a;b"`, ""},
		{"pipe inside a quoted argument is data", `Write-Output 'a|b'`, ""},
		{"parenthesis inside a quoted argument is data", `Write-Output "(hello)"`, ""},

		// PowerShell expands $(...) inside DOUBLE quotes, so this one must
		// still be caught even though it is quoted.
		{"sub-expression inside double quotes is code", `Write-Output "a$(whoami)"`, "$("},
		// ...but single-quoted strings are inert, so it is data there.
		{"sub-expression inside single quotes is data", `Write-Output 'a$(b)'`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := statementChainingChar(tc.command); got != tc.want {
				t.Errorf("statementChainingChar(%q) = %q, want %q", tc.command, got, tc.want)
			}
		})
	}
}
