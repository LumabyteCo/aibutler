package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/LumabyteCo/aibutler/internal/selfupdate"
)

// CmdUpdate checks for or installs a signed release with cosign signature
// verification, SHA-256 verification, and rollback on failed verification.
func CmdUpdate(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	check := fs.Bool("check", false, "check for an update without installing")
	force := fs.Bool("force", false, "install even if the latest version is not newer")
	version := fs.String("version", "", "install a specific version/tag (e.g. v0.9.0)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	res, err := selfupdate.Run(context.Background(), selfupdate.Options{
		CurrentVersion: Version,
		Version:        strings.TrimSpace(*version),
		CheckOnly:      *check,
		Force:          *force,
	})
	if err != nil {
		return err
	}
	switch {
	case res.UpToDate:
		fmt.Fprintf(w, "AI Butler is up to date (v%s).\n", res.CurrentVersion)
	case res.Updated:
		fmt.Fprintf(w, "Updated AI Butler v%s -> v%s (%s).\n", res.CurrentVersion, res.LatestVersion, res.BinaryPath)
		fmt.Fprintln(w, "Restart any running instance to use the new version:")
		fmt.Fprintln(w, "  aibutler stop && aibutler up     # or: aibutler service restart")
	default:
		fmt.Fprintf(w, "Update available: v%s -> v%s (%s).\n", res.CurrentVersion, res.LatestVersion, res.LatestTag)
		fmt.Fprintln(w, "Run `aibutler update` to verify and install it.")
	}
	return nil
}
