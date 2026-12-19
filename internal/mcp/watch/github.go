package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Commit is the latest upstream commit on a repo's default branch.
type Commit struct {
	SHA     string
	Message string
	Date    string
	URL     string
}

// Release is the latest GitHub release, when the repo publishes them.
type Release struct {
	Tag         string
	Name        string
	Body        string
	PublishedAt string
	URL         string
}

// Upstream is the remote change source the watcher polls.
type Upstream interface {
	LatestCommit(ctx context.Context, repo string) (Commit, error)
	LatestRelease(ctx context.Context, repo string) (Release, error)
	Changelog(ctx context.Context, repo, ref string) (string, error)
}

// GitHubUpstream talks to the public GitHub API and raw.githubusercontent.com.
// Token is optional (raises the rate limit; the watch only makes ~3 requests
// per changed repo per run).
type GitHubUpstream struct {
	Client  *http.Client
	APIBase string
	RawBase string
	Token   string
}

// NewGitHubUpstream creates a GitHub upstream client.
func NewGitHubUpstream(token string) *GitHubUpstream {
	return &GitHubUpstream{
		Client:  &http.Client{Timeout: 30 * time.Second},
		APIBase: "https://api.github.com",
		RawBase: "https://raw.githubusercontent.com",
		Token:   token,
	}
}

func (g *GitHubUpstream) init() {
	if g.Client == nil {
		g.Client = &http.Client{Timeout: 30 * time.Second}
	}
	if g.APIBase == "" {
		g.APIBase = "https://api.github.com"
	}
	if g.RawBase == "" {
		g.RawBase = "https://raw.githubusercontent.com"
	}
}

func (g *GitHubUpstream) get(ctx context.Context, url string, limit int64) ([]byte, int, error) {
	g.init()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "aibutler-mcp-watch")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	resp, err := g.Client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return data, resp.StatusCode, nil
}

// LatestCommit returns the newest commit on the repo's default branch.
func (g *GitHubUpstream) LatestCommit(ctx context.Context, repo string) (Commit, error) {
	data, status, err := g.get(ctx, g.APIBase+"/repos/"+repo+"/commits?per_page=1", 2<<20)
	if err != nil {
		return Commit{}, err
	}
	if status != http.StatusOK {
		return Commit{}, fmt.Errorf("github: commits %s: status %d", repo, status)
	}
	var commits []struct {
		SHA     string `json:"sha"`
		HTMLURL string `json:"html_url"`
		Commit  struct {
			Message   string `json:"message"`
			Committer struct {
				Date string `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	if err := json.Unmarshal(data, &commits); err != nil {
		return Commit{}, fmt.Errorf("github: decode commits: %w", err)
	}
	if len(commits) == 0 {
		return Commit{}, fmt.Errorf("github: repo %s has no commits", repo)
	}
	c := commits[0]
	return Commit{SHA: c.SHA, Message: c.Commit.Message, Date: c.Commit.Committer.Date, URL: c.HTMLURL}, nil
}

// LatestRelease returns the latest published release; a repo without releases
// returns a zero Release and no error.
func (g *GitHubUpstream) LatestRelease(ctx context.Context, repo string) (Release, error) {
	data, status, err := g.get(ctx, g.APIBase+"/repos/"+repo+"/releases/latest", 1<<20)
	if err != nil {
		return Release{}, err
	}
	if status == http.StatusNotFound {
		return Release{}, nil
	}
	if status != http.StatusOK {
		return Release{}, fmt.Errorf("github: release %s: status %d", repo, status)
	}
	var r struct {
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		Body        string `json:"body"`
		PublishedAt string `json:"published_at"`
		HTMLURL     string `json:"html_url"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return Release{}, fmt.Errorf("github: decode release: %w", err)
	}
	return Release{Tag: r.TagName, Name: r.Name, Body: r.Body, PublishedAt: r.PublishedAt, URL: r.HTMLURL}, nil
}

// Changelog fetches CHANGELOG.md at ref, capped at 256 KiB.
func (g *GitHubUpstream) Changelog(ctx context.Context, repo, ref string) (string, error) {
	data, status, err := g.get(ctx, g.RawBase+"/"+repo+"/"+ref+"/CHANGELOG.md", 256<<10)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("github: changelog %s@%s: status %d", repo, ref, status)
	}
	return string(data), nil
}

// TopChangelogSection returns the newest (first) "## " section, trimmed to a
// readable snippet. Repos that do not use that heading fall back to the first
// few hundred characters.
func TopChangelogSection(md string) string {
	lines := strings.Split(md, "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "## ") {
			start = i
			break
		}
	}
	if start < 0 {
		return truncateText(strings.TrimSpace(md), 400)
	}
	var b strings.Builder
	for i := start; i < len(lines); i++ {
		if i > start && strings.HasPrefix(strings.TrimSpace(lines[i]), "## ") {
			break
		}
		b.WriteString(lines[i])
		b.WriteByte('\n')
		if b.Len() > 1200 {
			break
		}
	}
	return truncateText(strings.TrimSpace(b.String()), 600)
}
