// Package watch keeps AI Butler aware of upstream changes to MCP servers it
// uses. For a server with a GitHub repo configured (e.g. ClarifyPrompt), it
// checks the latest commit/release, refreshes and snapshots the MCP tool
// surface, diffs it against the last snapshot, saves state, and reports a
// human-readable summary — so a new ClarifyPrompt release is noticed and its
// new tools are picked up without a restart.
package watch

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/LumabyteCo/aibutler/internal/mcp"
)

// ToolDigest is the compatibility-relevant shape of one MCP tool.
type ToolDigest struct {
	Name       string   `json:"name"`
	InputHash  string   `json:"input_hash,omitempty"`
	OutputHash string   `json:"output_hash,omitempty"`
	Required   []string `json:"required,omitempty"`
	Properties []string `json:"properties,omitempty"`
}

// Surface is the snapshot of what an MCP server exposes.
type Surface struct {
	ServerVersion   string       `json:"server_version,omitempty"`
	ProtocolVersion string       `json:"protocol_version,omitempty"`
	Tools           []ToolDigest `json:"tools,omitempty"`
	Resources       []string     `json:"resources,omitempty"`
	Templates       []string     `json:"templates,omitempty"`
}

// Capture snapshots a connected server, optionally refreshing its tool list
// first (which also re-registers the tools with the local registry).
func Capture(ctx context.Context, client *mcp.Client, server string, refresh bool) (Surface, error) {
	if client == nil {
		return Surface{}, fmt.Errorf("watch: MCP client is not connected")
	}
	if refresh {
		if _, err := client.RefreshAndRegister(ctx, server); err != nil {
			return Surface{}, err
		}
	}
	tools, err := client.Tools(server)
	if err != nil {
		return Surface{}, err
	}
	info, proto, err := client.ServerInfo(server)
	if err != nil {
		return Surface{}, err
	}
	s := Surface{ServerVersion: info.Version, ProtocolVersion: proto}
	for _, t := range tools {
		s.Tools = append(s.Tools, digestTool(t))
	}
	sort.Slice(s.Tools, func(i, j int) bool { return s.Tools[i].Name < s.Tools[j].Name })

	// Resources are best-effort: a server may not implement them, or may
	// answer only templates. Never fail the snapshot over them.
	if caps, err := client.ServerCapabilities(server); err == nil && caps.Resources != nil {
		if res, err := client.ListResources(ctx, server); err == nil {
			for _, r := range res {
				s.Resources = append(s.Resources, r.URI)
			}
			sort.Strings(s.Resources)
		}
		if tpl, err := client.ListResourceTemplates(ctx, server); err == nil {
			for _, t := range tpl {
				s.Templates = append(s.Templates, t.URITemplate)
			}
			sort.Strings(s.Templates)
		}
	}
	return s, nil
}

func digestTool(t mcp.ToolInfo) ToolDigest {
	d := ToolDigest{
		Name:       t.Name,
		InputHash:  hashJSON(t.InputSchema),
		OutputHash: hashJSON(t.OutputSchema),
	}
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if len(t.InputSchema) > 0 && json.Unmarshal(t.InputSchema, &schema) == nil {
		d.Required = append([]string(nil), schema.Required...)
		sort.Strings(d.Required)
		for k := range schema.Properties {
			d.Properties = append(d.Properties, k)
		}
		sort.Strings(d.Properties)
	}
	return d
}

// hashJSON canonicalizes JSON (Go sorts map keys) before hashing, so
// whitespace and key order do not read as a schema change.
func hashJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return ""
	}
	canon, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(canon)
	return hex.EncodeToString(sum[:8])
}

// ToolChange describes how one tool's input schema moved between snapshots.
type ToolChange struct {
	Name            string
	AddedProps      []string
	RemovedProps    []string
	AddedRequired   []string
	RemovedRequired []string
	OutputChanged   bool
	DetailsChanged  bool
}

// Diff is the compatibility-relevant difference between two surfaces.
type Diff struct {
	AddedTools       []string
	RemovedTools     []string
	ChangedTools     []ToolChange
	AddedResources   []string
	RemovedResources []string
	AddedTemplates   []string
	RemovedTemplates []string
	VersionBefore    string
	VersionAfter     string
	ProtocolBefore   string
	ProtocolAfter    string
	NeedsAttention   []string
}

// Compatible reports whether the change is purely additive / non-breaking.
func (d Diff) Compatible() bool { return len(d.NeedsAttention) == 0 }

// HasSurfaceChange reports whether tools, resources, or templates changed.
func (d Diff) HasSurfaceChange() bool {
	return len(d.AddedTools)+len(d.RemovedTools)+len(d.ChangedTools)+
		len(d.AddedResources)+len(d.RemovedResources)+
		len(d.AddedTemplates)+len(d.RemovedTemplates) > 0
}

// Describe renders a compact, human-readable summary of the surface diff.
func (d Diff) Describe() string {
	var parts []string
	if len(d.AddedTools) > 0 {
		parts = append(parts, "added tools: "+strings.Join(d.AddedTools, ", "))
	}
	if len(d.RemovedTools) > 0 {
		parts = append(parts, "removed tools: "+strings.Join(d.RemovedTools, ", "))
	}
	for _, c := range d.ChangedTools {
		var bits []string
		if len(c.AddedProps) > 0 {
			bits = append(bits, "+"+strings.Join(c.AddedProps, ", +"))
		}
		if len(c.RemovedProps) > 0 {
			bits = append(bits, "-"+strings.Join(c.RemovedProps, ", -"))
		}
		if len(c.AddedRequired) > 0 {
			bits = append(bits, "required+"+strings.Join(c.AddedRequired, ", +"))
		}
		if len(c.RemovedRequired) > 0 {
			bits = append(bits, "required-"+strings.Join(c.RemovedRequired, ", -"))
		}
		if len(bits) == 0 && c.OutputChanged {
			bits = append(bits, "output schema changed")
		} else if len(bits) == 0 {
			bits = append(bits, "schema changed")
		}
		parts = append(parts, c.Name+" ("+strings.Join(bits, "; ")+")")
	}
	if len(d.AddedResources) > 0 {
		parts = append(parts, "added resources: "+strings.Join(d.AddedResources, ", "))
	}
	if len(d.RemovedResources) > 0 {
		parts = append(parts, "removed resources: "+strings.Join(d.RemovedResources, ", "))
	}
	if len(d.AddedTemplates) > 0 {
		parts = append(parts, "added templates: "+strings.Join(d.AddedTemplates, ", "))
	}
	if len(d.RemovedTemplates) > 0 {
		parts = append(parts, "removed templates: "+strings.Join(d.RemovedTemplates, ", "))
	}
	if len(parts) == 0 {
		return "no tool/resource surface change"
	}
	return strings.Join(parts, "; ")
}

// DiffSurfaces compares two snapshots. Additive changes are compatible;
// removed tools, removed properties, and newly required fields need attention.
func DiffSurfaces(prev, next Surface) Diff {
	d := Diff{
		VersionBefore:  prev.ServerVersion,
		VersionAfter:   next.ServerVersion,
		ProtocolBefore: prev.ProtocolVersion,
		ProtocolAfter:  next.ProtocolVersion,
	}
	if prev.ProtocolVersion != "" && next.ProtocolVersion != "" && prev.ProtocolVersion != next.ProtocolVersion {
		if !mcp.IsSupportedProtocolVersion(next.ProtocolVersion) {
			d.NeedsAttention = append(d.NeedsAttention,
				fmt.Sprintf("server negotiated unsupported MCP protocol %s", next.ProtocolVersion))
		}
	}

	prevTools := map[string]ToolDigest{}
	for _, t := range prev.Tools {
		prevTools[t.Name] = t
	}
	nextTools := map[string]ToolDigest{}
	for _, t := range next.Tools {
		nextTools[t.Name] = t
	}
	for name := range nextTools {
		if _, ok := prevTools[name]; !ok {
			d.AddedTools = append(d.AddedTools, name)
		}
	}
	for name, pt := range prevTools {
		nt, ok := nextTools[name]
		if !ok {
			d.RemovedTools = append(d.RemovedTools, name)
			d.NeedsAttention = append(d.NeedsAttention, "tool removed: "+name)
			continue
		}
		if pt.InputHash == nt.InputHash && pt.OutputHash == nt.OutputHash {
			continue
		}
		c := ToolChange{Name: name}
		c.AddedProps = missingFrom(nt.Properties, pt.Properties)
		c.RemovedProps = missingFrom(pt.Properties, nt.Properties)
		c.AddedRequired = missingFrom(nt.Required, pt.Required)
		c.RemovedRequired = missingFrom(pt.Required, nt.Required)
		c.OutputChanged = pt.OutputHash != nt.OutputHash && pt.InputHash == nt.InputHash
		c.DetailsChanged = pt.InputHash != nt.InputHash
		d.ChangedTools = append(d.ChangedTools, c)
		if len(c.RemovedProps) > 0 {
			d.NeedsAttention = append(d.NeedsAttention,
				fmt.Sprintf("%s: removed input properties %s", name, strings.Join(c.RemovedProps, ", ")))
		}
		if len(c.AddedRequired) > 0 {
			d.NeedsAttention = append(d.NeedsAttention,
				fmt.Sprintf("%s: newly required fields %s", name, strings.Join(c.AddedRequired, ", ")))
		}
	}
	sort.Strings(d.AddedTools)
	sort.Strings(d.RemovedTools)
	sort.Slice(d.ChangedTools, func(i, j int) bool { return d.ChangedTools[i].Name < d.ChangedTools[j].Name })
	d.NeedsAttention = append(d.NeedsAttention, setDiffs(prev.Resources, next.Resources, "resource", &d.AddedResources, &d.RemovedResources)...)
	d.NeedsAttention = append(d.NeedsAttention, setDiffs(prev.Templates, next.Templates, "template", &d.AddedTemplates, &d.RemovedTemplates)...)
	return d
}

func setDiffs(prev, next []string, label string, added, removed *[]string) []string {
	pm := map[string]bool{}
	for _, v := range prev {
		pm[v] = true
	}
	nm := map[string]bool{}
	for _, v := range next {
		nm[v] = true
	}
	for v := range nm {
		if !pm[v] {
			*added = append(*added, v)
		}
	}
	var attention []string
	for v := range pm {
		if !nm[v] {
			*removed = append(*removed, v)
			attention = append(attention, label+" removed: "+v)
		}
	}
	sort.Strings(*added)
	sort.Strings(*removed)
	return attention
}

func missingFrom(old, cur []string) []string {
	curSet := map[string]bool{}
	for _, v := range cur {
		curSet[v] = true
	}
	var out []string
	for _, v := range old {
		if !curSet[v] {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// --- Persistence ---

// State is the last-seen upstream + surface record for a server.
type State struct {
	Server      string
	Repo        string
	SHA         string
	Version     string
	SurfaceJSON string
	CheckedAt   string
	ChangedAt   string
}

// Store persists watch state in SQLite (mcp_watch_state).
type Store struct {
	db *sql.DB
}

// NewStore creates a watch-state store.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// Get returns the stored state, or (nil, nil) when the server has none yet.
func (s *Store) Get(ctx context.Context, server string) (*State, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT server, repo, sha, version, surface, checked_at, COALESCE(changed_at, '')
		 FROM mcp_watch_state WHERE server = ?`, server)
	var st State
	err := row.Scan(&st.Server, &st.Repo, &st.SHA, &st.Version, &st.SurfaceJSON, &st.CheckedAt, &st.ChangedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("watch.store.get: %w", err)
	}
	return &st, nil
}

// Save upserts state. An empty ChangedAt preserves the previous changed_at.
func (s *Store) Save(ctx context.Context, st State) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO mcp_watch_state (server, repo, sha, version, surface, checked_at, changed_at)
		 VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''))
		 ON CONFLICT(server) DO UPDATE SET
		   repo = excluded.repo, sha = excluded.sha, version = excluded.version,
		   surface = excluded.surface, checked_at = excluded.checked_at,
		   changed_at = COALESCE(excluded.changed_at, mcp_watch_state.changed_at)`,
		st.Server, st.Repo, st.SHA, st.Version, st.SurfaceJSON, st.CheckedAt, st.ChangedAt)
	if err != nil {
		return fmt.Errorf("watch.store.save: %w", err)
	}
	return nil
}
