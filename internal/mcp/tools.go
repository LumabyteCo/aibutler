package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/LumabyteCo/aibutler/internal/tool"
)

// RegisterMCPTools bridges all discovered MCP tools into the local tool registry.
// It also stores the registry reference in the client so that Reconnect can
// unregister stale tools and re-register fresh ones.
func RegisterMCPTools(registry *tool.Registry, client *Client) {
	// Store registry reference for reconnect-time re-registration.
	client.SetRegistry(registry)

	// Reconnect drops the server's stale tools; this puts the fresh set back.
	client.SetReRegisterHook(func(serverName string) {
		registerServerTools(registry, client, serverName)
	})

	// Register individual server tools as mcp.<server>.<tool>.
	for _, serverName := range client.Servers() {
		registerServerTools(registry, client, serverName)
	}

	// Register the dynamic call tool.
	registry.Register(&mcpCallTool{client: client})

	// Generic resource access. Servers like ClarifyPrompt expose prompt
	// platforms, packs, traces, and memory facts as resources/templates; these
	// tools let the model read them instead of only calling tools.
	registry.Register(&mcpResourcesListTool{client: client})
	registry.Register(&mcpResourceTemplatesTool{client: client})
	registry.Register(&mcpResourceReadTool{client: client})

	// Prompt templates (prompts/list, prompts/get).
	registry.Register(&mcpPromptsListTool{client: client})
	registry.Register(&mcpPromptsGetTool{client: client})
}

// registerServerTools registers all tools from a single MCP server.
func registerServerTools(registry *tool.Registry, client *Client, serverName string) {
	tools, err := client.Tools(serverName)
	if err != nil {
		return
	}
	for _, ti := range tools {
		registry.Register(&mcpTool{
			client:     client,
			serverName: serverName,
			info:       ti,
		})
	}
}

// ReRegisterServerTools refreshes tool schemas from a server and re-registers them.
// Call this after Reconnect to pick up added/removed/renamed tools.
func ReRegisterServerTools(registry *tool.Registry, client *Client, serverName string) error {
	// Remove old tools for this server.
	registry.UnregisterPrefix("mcp." + serverName + ".")

	// Re-register with fresh tool list.
	registerServerTools(registry, client, serverName)
	return nil
}

// mcpTool wraps a remote MCP tool as a local tool.Tool.
type mcpTool struct {
	client     *Client
	serverName string
	info       ToolInfo
}

func (t *mcpTool) Name() string {
	return fmt.Sprintf("mcp.%s.%s", t.serverName, t.info.Name)
}

func (t *mcpTool) Description() string { return t.info.Description }
func (t *mcpTool) Capability() string  { return "mcp.call" }

func (t *mcpTool) Schema() string {
	if len(t.info.InputSchema) > 0 {
		return string(t.info.InputSchema)
	}
	return `{"type": "object"}`
}

func (t *mcpTool) Execute(ctx context.Context, input string) (string, error) {
	result, err := t.client.Call(ctx, t.serverName, t.info.Name, json.RawMessage(input))
	if err != nil {
		return "", err
	}
	if result.IsError {
		return "", fmt.Errorf("mcp tool error: %s", result.AgentText())
	}
	return result.AgentText(), nil
}

// mcpCallTool is a generic dynamic invocation tool.
type mcpCallTool struct {
	client *Client
}

type mcpCallInput struct {
	Server string          `json:"server"`
	Tool   string          `json:"tool"`
	Args   json.RawMessage `json:"args"`
}

func (t *mcpCallTool) Name() string        { return "mcp.call" }
func (t *mcpCallTool) Description() string { return "Call any tool on a connected MCP server." }
func (t *mcpCallTool) Capability() string  { return "mcp.call" }

func (t *mcpCallTool) Schema() string {
	return `{
		"type": "object",
		"properties": {
			"server": {"type": "string", "description": "MCP server name"},
			"tool":   {"type": "string", "description": "Tool name on the server"},
			"args":   {"type": "object", "description": "Tool arguments"}
		},
		"required": ["server", "tool"]
	}`
}

func (t *mcpCallTool) Execute(ctx context.Context, input string) (string, error) {
	var in mcpCallInput
	if err := json.Unmarshal([]byte(input), &in); err != nil {
		return "", fmt.Errorf("mcp.call: %w", err)
	}

	args := in.Args
	if args == nil {
		args = json.RawMessage("{}")
	}

	result, err := t.client.Call(ctx, in.Server, in.Tool, args)
	if err != nil {
		return "", err
	}
	if result.IsError {
		return "", fmt.Errorf("mcp tool error: %s", result.AgentText())
	}
	return result.AgentText(), nil
}

// --- Resource tools ---

type mcpServerInput struct {
	Server string `json:"server"`
}

type mcpResourcesListTool struct{ client *Client }

func (t *mcpResourcesListTool) Name() string { return "mcp.resources.list" }
func (t *mcpResourcesListTool) Description() string {
	return "List the resources an MCP server exposes (name, URI, MIME type)."
}
func (t *mcpResourcesListTool) Capability() string { return "mcp.call" }
func (t *mcpResourcesListTool) Schema() string {
	return `{"type":"object","properties":{"server":{"type":"string","description":"MCP server name"}},"required":["server"]}`
}
func (t *mcpResourcesListTool) Execute(ctx context.Context, input string) (string, error) {
	var in mcpServerInput
	if err := json.Unmarshal([]byte(input), &in); err != nil {
		return "", fmt.Errorf("mcp.resources.list: %w", err)
	}
	if in.Server == "" {
		return "", fmt.Errorf("mcp.resources.list: server is required")
	}
	res, err := t.client.ListResources(ctx, in.Server)
	if err != nil {
		return "", fmt.Errorf("mcp.resources.list: %w", err)
	}
	if res == nil {
		res = []ResourceInfo{}
	}
	out, _ := json.Marshal(res)
	return string(out), nil
}

type mcpResourceTemplatesTool struct{ client *Client }

func (t *mcpResourceTemplatesTool) Name() string { return "mcp.resources.templates" }
func (t *mcpResourceTemplatesTool) Description() string {
	return "List an MCP server's parameterized resource templates (URI templates such as clarifyprompt://platforms/{category}/{id})."
}
func (t *mcpResourceTemplatesTool) Capability() string { return "mcp.call" }
func (t *mcpResourceTemplatesTool) Schema() string {
	return `{"type":"object","properties":{"server":{"type":"string","description":"MCP server name"}},"required":["server"]}`
}
func (t *mcpResourceTemplatesTool) Execute(ctx context.Context, input string) (string, error) {
	var in mcpServerInput
	if err := json.Unmarshal([]byte(input), &in); err != nil {
		return "", fmt.Errorf("mcp.resources.templates: %w", err)
	}
	if in.Server == "" {
		return "", fmt.Errorf("mcp.resources.templates: server is required")
	}
	res, err := t.client.ListResourceTemplates(ctx, in.Server)
	if err != nil {
		// A server without resource templates answers method-not-found; that
		// is "no templates", not an error the model should retry.
		if errors.Is(err, ErrRemote) && strings.Contains(strings.ToLower(err.Error()), "method") {
			return "[]", nil
		}
		return "", fmt.Errorf("mcp.resources.templates: %w", err)
	}
	if res == nil {
		res = []ResourceTemplate{}
	}
	out, _ := json.Marshal(res)
	return string(out), nil
}

type mcpResourceReadTool struct{ client *Client }

func (t *mcpResourceReadTool) Name() string { return "mcp.resources.read" }
func (t *mcpResourceReadTool) Description() string {
	return "Read an MCP resource by URI (e.g. clarifyprompt://categories, clarifyprompt://platforms/image/midjourney)."
}
func (t *mcpResourceReadTool) Capability() string { return "mcp.call" }
func (t *mcpResourceReadTool) Schema() string {
	return `{"type":"object","properties":{"server":{"type":"string","description":"MCP server name"},"uri":{"type":"string","description":"Resource URI"}},"required":["server","uri"]}`
}

// maxResourceBytes bounds what a single resource read hands to the model.
const maxResourceBytes = 64 << 10

func (t *mcpResourceReadTool) Execute(ctx context.Context, input string) (string, error) {
	var in struct {
		Server string `json:"server"`
		URI    string `json:"uri"`
	}
	if err := json.Unmarshal([]byte(input), &in); err != nil {
		return "", fmt.Errorf("mcp.resources.read: %w", err)
	}
	if in.Server == "" || in.URI == "" {
		return "", fmt.Errorf("mcp.resources.read: server and uri are required")
	}
	contents, err := t.client.ReadResource(ctx, in.Server, in.URI)
	if err != nil {
		return "", fmt.Errorf("mcp.resources.read: %w", err)
	}
	var b strings.Builder
	for _, c := range contents {
		switch {
		case c.Text != "":
			b.WriteString(c.Text)
		case c.Blob != "":
			fmt.Fprintf(&b, "[binary resource %s, %d base64 bytes]", c.MimeType, len(c.Blob))
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
	}
	out := strings.TrimRight(b.String(), "\n")
	if len(out) > maxResourceBytes {
		out = out[:maxResourceBytes] + "\n[truncated: resource exceeds 64 KiB]"
	}
	if out == "" {
		return "[]", nil
	}
	return out, nil
}

// --- Prompt tools ---

type mcpPromptsListTool struct{ client *Client }

func (t *mcpPromptsListTool) Name() string { return "mcp.prompts.list" }
func (t *mcpPromptsListTool) Description() string {
	return "List the prompt templates an MCP server exposes (name, description, arguments)."
}
func (t *mcpPromptsListTool) Capability() string { return "mcp.call" }
func (t *mcpPromptsListTool) Schema() string {
	return `{"type":"object","properties":{"server":{"type":"string","description":"MCP server name"}},"required":["server"]}`
}
func (t *mcpPromptsListTool) Execute(ctx context.Context, input string) (string, error) {
	var in mcpServerInput
	if err := json.Unmarshal([]byte(input), &in); err != nil {
		return "", fmt.Errorf("mcp.prompts.list: %w", err)
	}
	if in.Server == "" {
		return "", fmt.Errorf("mcp.prompts.list: server is required")
	}
	res, err := t.client.ListPrompts(ctx, in.Server)
	if err != nil {
		if errors.Is(err, ErrRemote) && strings.Contains(strings.ToLower(err.Error()), "method") {
			return "[]", nil
		}
		return "", fmt.Errorf("mcp.prompts.list: %w", err)
	}
	if res == nil {
		res = []PromptInfo{}
	}
	out, _ := json.Marshal(res)
	return string(out), nil
}

type mcpPromptsGetTool struct{ client *Client }

func (t *mcpPromptsGetTool) Name() string { return "mcp.prompts.get" }
func (t *mcpPromptsGetTool) Description() string {
	return "Render an MCP prompt template by name with arguments (prompts/get)."
}
func (t *mcpPromptsGetTool) Capability() string { return "mcp.call" }
func (t *mcpPromptsGetTool) Schema() string {
	return `{"type":"object","properties":{"server":{"type":"string","description":"MCP server name"},"name":{"type":"string","description":"Prompt name"},"arguments":{"type":"object","additionalProperties":{"type":"string"},"description":"Prompt arguments"}},"required":["server","name"]}`
}
func (t *mcpPromptsGetTool) Execute(ctx context.Context, input string) (string, error) {
	var in struct {
		Server    string            `json:"server"`
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal([]byte(input), &in); err != nil {
		return "", fmt.Errorf("mcp.prompts.get: %w", err)
	}
	if in.Server == "" || in.Name == "" {
		return "", fmt.Errorf("mcp.prompts.get: server and name are required")
	}
	res, err := t.client.GetPrompt(ctx, in.Server, in.Name, in.Arguments)
	if err != nil {
		return "", fmt.Errorf("mcp.prompts.get: %w", err)
	}
	var b strings.Builder
	if res.Description != "" {
		b.WriteString(res.Description)
		b.WriteString("\n\n")
	}
	for _, m := range res.Messages {
		text := renderPromptContent(m.Content)
		if text == "" {
			continue
		}
		fmt.Fprintf(&b, "[%s] %s\n", m.Role, text)
	}
	out := strings.TrimRight(b.String(), "\n")
	if len(out) > maxResourceBytes {
		out = out[:maxResourceBytes] + "\n[truncated: prompt exceeds 64 KiB]"
	}
	return out, nil
}

// renderPromptContent turns a prompt message content block into text the
// model can read (text verbatim, resources inlined, binary as a placeholder).
func renderPromptContent(c ContentBlock) string {
	switch c.Type {
	case "text":
		return c.Text
	case "resource":
		if c.Resource == nil {
			return ""
		}
		if c.Resource.Text != "" {
			return c.Resource.Text
		}
		if c.Resource.Blob != "" {
			return "[" + describeBinary("resource", c.Resource.MimeType, len(c.Resource.Blob)) + " " + c.Resource.URI + "]"
		}
	case "resource_link":
		label := c.Name
		if label == "" {
			label = c.URI
		}
		return "[resource_link " + label + " " + c.URI + "]"
	case "image", "audio":
		return "[" + describeBinary(c.Type, c.MimeType, len(c.Data)) + "]"
	}
	return ""
}
