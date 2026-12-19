package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Runner checks one MCP server's upstream repo and reports changes.
type Runner struct {
	Upstream Upstream
	Store    *Store
	// Capture snapshots the live MCP surface; refresh=true should re-fetch
	// tools/list (and re-register them). Nil skips surface verification.
	Capture func(ctx context.Context, server string, refresh bool) (Surface, error)
	// Notify delivers a summary to the user. Optional.
	Notify func(ctx context.Context, text string) error
	Now    func() time.Time
}

// Result is the outcome of one Check call.
type Result struct {
	Server  string
	Repo    string
	Changed bool
	Summary string
}

// Check compares the upstream repo with the stored state. On the first run it
// records a baseline; afterwards it only reports when the commit or release
// changed. A changed repo refreshes the MCP tool list and diffs the surface.
func (r *Runner) Check(ctx context.Context, server, repo string) (Result, error) {
	if r.Upstream == nil {
		return Result{}, fmt.Errorf("watch: upstream is not configured")
	}
	now := time.Now().UTC()
	if r.Now != nil {
		now = r.Now().UTC()
	}

	commit, err := r.Upstream.LatestCommit(ctx, repo)
	if err != nil {
		return Result{}, fmt.Errorf("watch: %s: %w", repo, err)
	}
	rel, err := r.Upstream.LatestRelease(ctx, repo)
	if err != nil {
		rel = Release{} // releases are optional; the commit SHA is authoritative
	}
	upstreamVersion := strings.TrimPrefix(strings.TrimSpace(rel.Tag), "v")

	var prev *State
	if r.Store != nil {
		prev, err = r.Store.Get(ctx, server)
		if err != nil {
			return Result{}, err
		}
	}
	if prev != nil && prev.SHA == commit.SHA && prev.Version == upstreamVersion {
		return Result{Server: server, Repo: repo, Changed: false}, nil
	}

	baseline := prev == nil
	var prevSurface Surface
	if prev != nil && prev.SurfaceJSON != "" {
		_ = json.Unmarshal([]byte(prev.SurfaceJSON), &prevSurface)
	}

	var next Surface
	captured := false
	captureNote := ""
	if r.Capture != nil {
		if s, err := r.Capture(ctx, server, true); err != nil {
			captureNote = "MCP server surface not verified: " + err.Error()
		} else {
			next = s
			captured = true
		}
	} else {
		captureNote = "MCP server surface not verified (no live client)"
	}
	if !captured {
		next = prevSurface // preserve the previous snapshot; never report false removals
	}
	diff := DiffSurfaces(prevSurface, next)

	notes := strings.TrimSpace(rel.Body)
	if notes == "" {
		if md, err := r.Upstream.Changelog(ctx, repo, commit.SHA); err == nil {
			notes = TopChangelogSection(md)
		}
	}

	var b strings.Builder
	if baseline {
		fmt.Fprintf(&b, "Now watching %s for MCP server %q — baseline commit %s", repo, server, shortSHA(commit.SHA))
		if upstreamVersion != "" {
			fmt.Fprintf(&b, " (v%s)", upstreamVersion)
		}
		b.WriteString(".\n")
		if captured {
			fmt.Fprintf(&b, "Server reports v%s, MCP protocol %s, %d tools", next.ServerVersion, next.ProtocolVersion, len(next.Tools))
			if len(next.Resources) > 0 || len(next.Templates) > 0 {
				fmt.Fprintf(&b, ", %d resources, %d templates", len(next.Resources), len(next.Templates))
			}
			b.WriteString(".\n")
			if upstreamVersion != "" && next.ServerVersion != "" && semverGreater(upstreamVersion, next.ServerVersion) {
				fmt.Fprintf(&b, "Connected server reports v%s but upstream is v%s — update the MCP server to pick up newer tools; the surface is re-checked after the update.\n",
					next.ServerVersion, upstreamVersion)
			}
			if !diff.Compatible() {
				fmt.Fprintf(&b, "Verdict: NEEDS ATTENTION — %s\n", strings.Join(diff.NeedsAttention, "; "))
			}
		}
		if captureNote != "" {
			b.WriteString(captureNote + "\n")
		}
		b.WriteString("Checks run daily; new releases and tool-surface changes are reported here and tools are refreshed automatically.")
	} else {
		fmt.Fprintf(&b, "MCP upstream change: %s (%s) — ", server, repo)
		switch {
		case upstreamVersion != "" && prev.Version != upstreamVersion:
			fmt.Fprintf(&b, "v%s → v%s", prev.Version, upstreamVersion)
		case upstreamVersion != "" && prev.Version == "":
			fmt.Fprintf(&b, "release v%s", upstreamVersion)
		default:
			fmt.Fprintf(&b, "commit %s → %s", shortSHA(prev.SHA), shortSHA(commit.SHA))
		}
		b.WriteString("\n")
		if rel.Name != "" && rel.Name != rel.Tag {
			fmt.Fprintf(&b, "Release: %s\n", rel.Name)
		}
		if msg := firstLine(commit.Message); msg != "" {
			fmt.Fprintf(&b, "Commit: %s — %s\n", shortSHA(commit.SHA), msg)
		}
		if notes != "" {
			fmt.Fprintf(&b, "Notes: %s\n", truncateText(notes, 500))
		}
		if captured && (prev.SurfaceJSON != "" || len(next.Tools) > 0) {
			fmt.Fprintf(&b, "MCP surface: %s\n", diff.Describe())
		}
		if upstreamVersion != "" && next.ServerVersion != "" && semverGreater(upstreamVersion, next.ServerVersion) {
			fmt.Fprintf(&b, "Server reports v%s but upstream is v%s — update/restart the MCP server to pick up the new release.\n",
				next.ServerVersion, upstreamVersion)
		}
		if captureNote != "" {
			b.WriteString(captureNote + "\n")
		}
		if diff.Compatible() {
			if captured {
				b.WriteString("Verdict: COMPATIBLE — tool registry refreshed automatically; no AI Butler update needed.")
			} else {
				b.WriteString("Verdict: upstream changed; compatibility will be verified when the MCP server is connected.")
			}
		} else {
			fmt.Fprintf(&b, "Verdict: NEEDS ATTENTION — %s", strings.Join(diff.NeedsAttention, "; "))
		}
	}
	summary := strings.TrimSpace(b.String())

	if r.Store != nil {
		surfaceJSON, _ := json.Marshal(next)
		st := State{
			Server:      server,
			Repo:        repo,
			SHA:         commit.SHA,
			Version:     upstreamVersion,
			SurfaceJSON: string(surfaceJSON),
			CheckedAt:   now.Format(time.RFC3339),
		}
		if !baseline {
			st.ChangedAt = now.Format(time.RFC3339)
		}
		if err := r.Store.Save(ctx, st); err != nil {
			return Result{}, err
		}
	}
	if r.Notify != nil {
		if err := r.Notify(ctx, summary); err != nil {
			return Result{Server: server, Repo: repo, Changed: !baseline, Summary: summary}, fmt.Errorf("watch: notify: %w", err)
		}
	}
	return Result{Server: server, Repo: repo, Changed: !baseline, Summary: summary}, nil
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return truncateText(strings.TrimSpace(s), 120)
}

func truncateText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.TrimSpace(s[:max]) + "…"
}

func parseSemver(v string) (major, minor, patch int, ok bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, 0, false
	}
	var err error
	if major, err = strconv.Atoi(parts[0]); err != nil {
		return 0, 0, 0, false
	}
	if minor, err = strconv.Atoi(parts[1]); err != nil {
		return 0, 0, 0, false
	}
	if len(parts) == 3 {
		if patch, err = strconv.Atoi(parts[2]); err != nil {
			return 0, 0, 0, false
		}
	}
	return major, minor, patch, true
}

func semverGreater(a, b string) bool {
	am, an, ap, aok := parseSemver(a)
	bm, bn, bp, bok := parseSemver(b)
	if !aok || !bok {
		return false
	}
	if am != bm {
		return am > bm
	}
	if an != bn {
		return an > bn
	}
	return ap > bp
}
