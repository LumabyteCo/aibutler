package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

// ClientVersion is reported to servers during the initialize handshake.
const ClientVersion = "0.1.0"

// ErrRemote marks an error the server reported in a JSON-RPC error response, as
// opposed to a transport failure. The distinction matters: a remote error means
// the connection is healthy and must not trigger a reconnect.
var ErrRemote = errors.New("mcp: remote error")

// ServerConfig describes how to connect to an MCP server.
type ServerConfig struct {
	Name      string
	Command   string
	Args      []string
	Env       map[string]string
	Transport string // "stdio" (default) or "http" (Streamable HTTP)
	URL       string // required for the http transport
	Headers   map[string]string
	// CallTimeout bounds a single tools/call when the caller's context has
	// no deadline. Zero uses the 60s default; slow servers (ClarifyPrompt's
	// compose_prompt with a local model) should raise it.
	CallTimeout time.Duration
}

type serverConn struct {
	name      string
	transport Transport
	tools     []ToolInfo
	cfg       ServerConfig // retained for reconnection

	// Negotiated during the initialize handshake.
	protocolVersion string
	serverInfo      ServerInfo
	serverCaps      ServerCapabilities
}

// Client manages connections to one or more MCP servers.
type Client struct {
	mu      sync.RWMutex
	servers map[string]*serverConn
	nextID  int

	// registry is set by RegisterMCPTools so that Reconnect can re-register tools.
	registry    ToolRegistry
	registrySet bool

	// hmu guards the peer-traffic hooks. It is deliberately separate from mu:
	// hooks fire from transport goroutines and must not contend with an
	// in-flight connect/call holding mu.
	hmu          sync.RWMutex
	elicit       ElicitationHandler
	progress     ProgressHandler
	notification NotificationHandler
	// reRegister re-adds a server's tools to the registry after a reconnect.
	// It is a callback rather than a ToolRegistry method to keep the mcp → tool
	// import cycle broken.
	reRegister func(serverName string)
}

// ToolRegistry is the subset of tool.Registry that the MCP client needs.
// This avoids an import cycle (mcp → tool → mcp).
type ToolRegistry interface {
	UnregisterPrefix(prefix string)
}

// NewClient creates an MCP client.
//
// Elicitation defaults to DeclineElicitation: the client advertises that it can
// answer elicitation/create (so servers never hang waiting) but refuses to
// invent answers on the user's behalf until a policy is chosen.
func NewClient() *Client {
	return &Client{
		servers: make(map[string]*serverConn),
		elicit:  DeclineElicitation,
	}
}

// SetRegistry stores a reference to the tool registry for reconnect-time re-registration.
func (c *Client) SetRegistry(r ToolRegistry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.registry = r
	c.registrySet = true
}

// SetElicitationHandler installs the policy used to answer server elicitation
// requests. Passing nil restores the safe default (decline).
func (c *Client) SetElicitationHandler(h ElicitationHandler) {
	c.hmu.Lock()
	defer c.hmu.Unlock()
	if h == nil {
		h = DeclineElicitation
	}
	c.elicit = h
}

// SetProgressHandler installs a sink for notifications/progress.
func (c *Client) SetProgressHandler(h ProgressHandler) {
	c.hmu.Lock()
	defer c.hmu.Unlock()
	c.progress = h
}

// NotificationHandler receives every server→client notification (method +
// raw params), in addition to the built-in handling (progress, list_changed,
// task status). Useful for diagnostics and tests.
type NotificationHandler func(serverName, method string, params json.RawMessage)

// SetNotificationHandler installs a general notification sink.
func (c *Client) SetNotificationHandler(h NotificationHandler) {
	c.hmu.Lock()
	defer c.hmu.Unlock()
	c.notification = h
}

// SetReRegisterHook installs the callback Reconnect uses to re-add a server's
// tools to the tool registry.
func (c *Client) SetReRegisterHook(fn func(serverName string)) {
	c.hmu.Lock()
	defer c.hmu.Unlock()
	c.reRegister = fn
}

// ServerInfo returns the identity a server reported at initialize.
func (c *Client) ServerInfo(name string) (ServerInfo, string, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	conn, ok := c.servers[name]
	if !ok {
		return ServerInfo{}, "", fmt.Errorf("mcp: server %q not connected", name)
	}
	return conn.serverInfo, conn.protocolVersion, nil
}

// ServerCapabilities returns what a server declared at initialize.
func (c *Client) ServerCapabilities(name string) (ServerCapabilities, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	conn, ok := c.servers[name]
	if !ok {
		return ServerCapabilities{}, fmt.Errorf("mcp: server %q not connected", name)
	}
	return conn.serverCaps, nil
}

// ConnectWithTransport connects using a provided transport (useful for testing).
func (c *Client) ConnectWithTransport(ctx context.Context, name string, t Transport) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.connectLocked(ctx, name, t, ServerConfig{Name: name})
}

// installHandlers wires peer-initiated traffic for one server's transport.
func (c *Client) installHandlers(name string, t Transport) {
	t.SetHandlers(Handlers{
		OnRequest: func(method string, params json.RawMessage) (interface{}, *JSONRPCError) {
			switch method {
			case "elicitation/create":
				var p ElicitRequestParams
				if err := json.Unmarshal(params, &p); err != nil {
					return nil, &JSONRPCError{Code: ErrCodeInternalError, Message: "bad elicitation params: " + err.Error()}
				}
				c.hmu.RLock()
				h := c.elicit
				c.hmu.RUnlock()
				if h == nil {
					h = DeclineElicitation
				}
				res := h(name, p)
				log.Printf("mcp: %s elicitation/create → %s", name, res.Action)
				return res, nil

			case "ping":
				return struct{}{}, nil

			default:
				return nil, &JSONRPCError{Code: ErrCodeMethodNotFound, Message: "unsupported: " + method}
			}
		},
		OnNotification: func(method string, params json.RawMessage) {
			c.hmu.RLock()
			nh := c.notification
			c.hmu.RUnlock()
			if nh != nil {
				nh(name, method, params)
			}
			switch method {
			case "notifications/progress":
				var p ProgressParams
				if err := json.Unmarshal(params, &p); err != nil {
					return
				}
				c.hmu.RLock()
				h := c.progress
				c.hmu.RUnlock()
				if h != nil {
					h(name, p)
				}
			case "notifications/tools/list_changed":
				log.Printf("mcp: %s reports tools/list_changed — refreshing", name)
				// Refresh off the notification worker so the stream keeps
				// draining. New/renamed/removed tools land in the registry
				// without a restart.
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					if _, err := c.RefreshAndRegister(ctx, name); err != nil {
						log.Printf("mcp: %s tool refresh after list_changed failed: %v", name, err)
					}
				}()
			case "notifications/resources/list_changed":
				log.Printf("mcp: %s reports resources/list_changed", name)
			case "notifications/prompts/list_changed":
				log.Printf("mcp: %s reports prompts/list_changed", name)
			case "notifications/tasks/status":
				var t Task
				if json.Unmarshal(params, &t) == nil && t.TaskID != "" {
					log.Printf("mcp: %s task %s → %s", name, t.TaskID, t.Status)
				}
			}
		},
	})
}

// connectLocked performs the handshake and tool discovery while holding the write lock.
func (c *Client) connectLocked(ctx context.Context, name string, t Transport, cfg ServerConfig) error {
	// Bound the handshake here rather than trusting the caller: Bootstrap
	// connects with context.Background(), so a server that starts but never
	// answers would otherwise wedge startup forever — and it holds c.mu while
	// it hangs, blocking every other server too.
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, connectTimeout)
		defer cancel()
	}

	// 0. Route peer-initiated traffic before any request goes out, so an
	//    elicitation or progress message can never arrive unhandled.
	c.installHandlers(name, t)

	// 1. Initialize handshake.
	initResp, err := t.Send(ctx, JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      c.nextRequestID(),
		Method:  "initialize",
		Params: InitializeParams{
			ProtocolVersion: PreferredProtocolVersion,
			ClientInfo:      ClientInfo{Name: "aibutler", Version: ClientVersion},
			Capabilities: &ClientCapabilities{
				// Declared because OnRequest above always answers
				// elicitation/create. Advertising a capability we could not
				// answer would leave servers waiting forever.
				Elicitation: &EmptyCapability{},
				// 2025-11-25 task operations this client supports. Servers
				// gate task-augmented tools/call on their own capability.
				Tasks: &TasksCapability{
					List:   &EmptyCapability{},
					Cancel: &EmptyCapability{},
				},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("mcp: initialize %s: %w", name, err)
	}
	if initResp.Error != nil {
		return fmt.Errorf("mcp: initialize %s: %s", name, initResp.Error.Message)
	}

	// 2. Read back what the server negotiated. The server picks the version;
	//    if it names one we cannot speak, the spec says to disconnect.
	var initResult InitializeResult
	if len(initResp.Result) > 0 {
		if err := json.Unmarshal(initResp.Result, &initResult); err != nil {
			return fmt.Errorf("mcp: parse initialize result %s: %w", name, err)
		}
	}
	negotiated := initResult.ProtocolVersion
	if negotiated == "" {
		// Pre-spec server that echoes nothing: assume the oldest we offered.
		negotiated = ProtocolVersion20241105
	}
	if !IsSupportedProtocolVersion(negotiated) {
		t.Close()
		return fmt.Errorf("mcp: %s requested unsupported protocol version %q (client supports %v)",
			name, negotiated, SupportedProtocolVersions)
	}
	if setter, ok := t.(interface{ SetProtocolVersion(string) }); ok {
		setter.SetProtocolVersion(negotiated)
	}

	// 3. Tell the server the handshake is complete. Required by the MCP
	//    lifecycle before normal requests; notifications carry no id and get
	//    no response.
	if err := t.Notify(ctx, "notifications/initialized", struct{}{}); err != nil {
		return fmt.Errorf("mcp: initialized notification %s: %w", name, err)
	}

	// 4. Discover tools (following nextCursor pagination to the end).
	tools, err := c.listAllTools(ctx, t)
	if err != nil {
		return fmt.Errorf("mcp: tools/list %s: %w", name, err)
	}

	c.servers[name] = &serverConn{
		name:            name,
		transport:       t,
		tools:           tools,
		cfg:             cfg,
		protocolVersion: negotiated,
		serverInfo:      initResult.ServerInfo,
		serverCaps:      initResult.Capabilities,
	}

	return nil
}

// Connect opens the configured transport and connects to a server.
// Transport defaults to stdio; "http"/"streamable-http" uses Streamable HTTP.
func (c *Client) Connect(ctx context.Context, cfg ServerConfig) error {
	var t Transport
	var err error
	switch strings.ToLower(strings.TrimSpace(cfg.Transport)) {
	case "", "stdio":
		var envSlice []string
		for k, v := range cfg.Env {
			envSlice = append(envSlice, k+"="+v)
		}
		t, err = NewStdioTransport(cfg.Command, cfg.Args, envSlice)
	case "http", "streamable-http", "streamable_http":
		t, err = NewHTTPTransport(cfg.URL, cfg.Headers, nil)
	default:
		return fmt.Errorf("mcp: server %q: unknown transport %q (use stdio or http)", cfg.Name, cfg.Transport)
	}
	if err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.connectLocked(ctx, cfg.Name, t, cfg); err != nil {
		// The handshake failed, so nothing owns this transport. Without an
		// explicit close the subprocess and its read-loop goroutine leak for
		// the life of the process — once per failed connect attempt.
		t.Close()
		return err
	}
	return nil
}

// Reconnect tears down a server connection and re-establishes it using the stored config.
// Stale tools are unregistered first and re-registered on success, so the agent
// keeps a working tool set across a restart.
func (c *Client) Reconnect(ctx context.Context, serverName string) error {
	c.mu.Lock()
	conn, ok := c.servers[serverName]
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("mcp: server %q not connected", serverName)
	}

	// Capture config, tear down old connection.
	cfg := conn.cfg
	conn.transport.Close()
	delete(c.servers, serverName)

	// Unregister stale tools while still holding the lock.
	if c.registrySet && c.registry != nil {
		c.registry.UnregisterPrefix("mcp." + serverName + ".")
	}
	c.mu.Unlock()

	// Re-connect (Connect acquires its own lock).
	if err := c.Connect(ctx, cfg); err != nil {
		return err
	}

	// Re-register the fresh tool set. Unregistering without this leaves the
	// agent permanently unable to call the server it just reconnected to.
	c.hmu.RLock()
	hook := c.reRegister
	c.hmu.RUnlock()
	if hook != nil {
		hook(serverName)
	}
	return nil
}

// RefreshTools re-sends tools/list to a connected server and updates the cached tool list.
func (c *Client) RefreshTools(ctx context.Context, serverName string) ([]ToolInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	conn, ok := c.servers[serverName]
	if !ok {
		return nil, fmt.Errorf("mcp: server %q not connected", serverName)
	}

	tools, err := c.listAllTools(ctx, conn.transport)
	if err != nil {
		return nil, fmt.Errorf("mcp: refresh tools %s: %w", serverName, err)
	}
	conn.tools = tools
	return tools, nil
}

// RefreshAndRegister refreshes a server's tool list and re-registers it with
// the local tool registry (same hook Reconnect uses). Called when the server
// sends notifications/tools/list_changed.
func (c *Client) RefreshAndRegister(ctx context.Context, serverName string) ([]ToolInfo, error) {
	tools, err := c.RefreshTools(ctx, serverName)
	if err != nil {
		return nil, err
	}
	c.hmu.RLock()
	hook := c.reRegister
	c.hmu.RUnlock()
	if hook != nil {
		hook(serverName)
	}
	return tools, nil
}

// listAllTools fetches every page of tools/list. Callers must hold c.mu (or be
// in connectLocked, which owns the connection exclusively).
func (c *Client) listAllTools(ctx context.Context, t Transport) ([]ToolInfo, error) {
	var all []ToolInfo
	cursor := ""
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		var params interface{}
		if cursor != "" {
			params = map[string]string{"cursor": cursor}
		}
		resp, err := t.Send(ctx, JSONRPCRequest{
			JSONRPC: "2.0",
			ID:      c.nextRequestID(),
			Method:  "tools/list",
			Params:  params,
		})
		if err != nil {
			return nil, err
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("%s", resp.Error.Message)
		}
		var toolList ToolListResult
		if err := json.Unmarshal(resp.Result, &toolList); err != nil {
			return nil, fmt.Errorf("parse tools: %w", err)
		}
		all = append(all, toolList.Tools...)
		if toolList.NextCursor == "" {
			return all, nil
		}
		if seen[toolList.NextCursor] {
			return nil, fmt.Errorf("tools/list pagination loop at cursor %q", toolList.NextCursor)
		}
		seen[toolList.NextCursor] = true
		cursor = toolList.NextCursor
	}
	return nil, fmt.Errorf("tools/list pagination exceeded 100 pages")
}

// Disconnect closes the connection to a named server.
func (c *Client) Disconnect(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	conn, ok := c.servers[name]
	if !ok {
		return fmt.Errorf("mcp: server %q not connected", name)
	}

	err := conn.transport.Close()
	delete(c.servers, name)
	return err
}

// Tools returns the tool list for a specific server.
func (c *Client) Tools(serverName string) ([]ToolInfo, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	conn, ok := c.servers[serverName]
	if !ok {
		return nil, fmt.Errorf("mcp: server %q not connected", serverName)
	}

	out := make([]ToolInfo, len(conn.tools))
	copy(out, conn.tools)
	return out, nil
}

// AllTools returns tools from all connected servers, prefixed with server name.
func (c *Client) AllTools() []ToolInfo {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var all []ToolInfo
	for _, conn := range c.servers {
		all = append(all, conn.tools...)
	}
	return all
}

// Servers returns the names of all connected servers.
func (c *Client) Servers() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	names := make([]string, 0, len(c.servers))
	for name := range c.servers {
		names = append(names, name)
	}
	return names
}

// ListResources returns the resources a server exposes (all pages).
func (c *Client) ListResources(ctx context.Context, serverName string) ([]ResourceInfo, error) {
	var all []ResourceInfo
	cursor := ""
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		var params interface{}
		if cursor != "" {
			params = map[string]string{"cursor": cursor}
		}
		resp, err := c.request(ctx, serverName, "resources/list", params)
		if err != nil {
			return nil, err
		}
		var out ResourceListResult
		if err := json.Unmarshal(resp, &out); err != nil {
			return nil, fmt.Errorf("mcp: parse resources %s: %w", serverName, err)
		}
		all = append(all, out.Resources...)
		if out.NextCursor == "" {
			return all, nil
		}
		if seen[out.NextCursor] {
			return nil, fmt.Errorf("mcp: resources/list pagination loop at cursor %q", out.NextCursor)
		}
		seen[out.NextCursor] = true
		cursor = out.NextCursor
	}
	return nil, fmt.Errorf("mcp: resources/list pagination exceeded 100 pages")
}

// ListResourceTemplates returns parameterized resource templates (all pages).
// Servers without resources/templates/list answer method-not-found; callers
// should treat that as "no templates".
func (c *Client) ListResourceTemplates(ctx context.Context, serverName string) ([]ResourceTemplate, error) {
	var all []ResourceTemplate
	cursor := ""
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		var params interface{}
		if cursor != "" {
			params = map[string]string{"cursor": cursor}
		}
		resp, err := c.request(ctx, serverName, "resources/templates/list", params)
		if err != nil {
			return nil, err
		}
		var out ResourceTemplateListResult
		if err := json.Unmarshal(resp, &out); err != nil {
			return nil, fmt.Errorf("mcp: parse resource templates %s: %w", serverName, err)
		}
		all = append(all, out.ResourceTemplates...)
		if out.NextCursor == "" {
			return all, nil
		}
		if seen[out.NextCursor] {
			return nil, fmt.Errorf("mcp: resources/templates/list pagination loop at cursor %q", out.NextCursor)
		}
		seen[out.NextCursor] = true
		cursor = out.NextCursor
	}
	return nil, fmt.Errorf("mcp: resources/templates/list pagination exceeded 100 pages")
}

// ListPrompts returns the prompt templates a server exposes (all pages).
func (c *Client) ListPrompts(ctx context.Context, serverName string) ([]PromptInfo, error) {
	var all []PromptInfo
	cursor := ""
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		var params interface{}
		if cursor != "" {
			params = map[string]string{"cursor": cursor}
		}
		raw, err := c.request(ctx, serverName, "prompts/list", params)
		if err != nil {
			return nil, err
		}
		var out PromptListResult
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, fmt.Errorf("mcp: parse prompts %s: %w", serverName, err)
		}
		all = append(all, out.Prompts...)
		if out.NextCursor == "" {
			return all, nil
		}
		if seen[out.NextCursor] {
			return nil, fmt.Errorf("mcp: prompts/list pagination loop at cursor %q", out.NextCursor)
		}
		seen[out.NextCursor] = true
		cursor = out.NextCursor
	}
	return nil, fmt.Errorf("mcp: prompts/list pagination exceeded 100 pages")
}

// GetPrompt renders a named prompt template with arguments (prompts/get).
func (c *Client) GetPrompt(ctx context.Context, serverName, name string, args map[string]string) (*PromptGetResult, error) {
	raw, err := c.request(ctx, serverName, "prompts/get", PromptGetParams{Name: name, Arguments: args})
	if err != nil {
		return nil, err
	}
	var out PromptGetResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("mcp: parse prompt %s: %w", serverName, err)
	}
	return &out, nil
}

// ReadResource fetches the contents of a resource by URI.
func (c *Client) ReadResource(ctx context.Context, serverName, uri string) ([]EmbeddedResource, error) {
	resp, err := c.request(ctx, serverName, "resources/read", ResourceReadParams{URI: uri})
	if err != nil {
		return nil, err
	}
	var out ResourceReadResult
	if err := json.Unmarshal(resp, &out); err != nil {
		return nil, fmt.Errorf("mcp: parse resource %s: %w", serverName, err)
	}
	return out.Contents, nil
}

// request performs a generic RPC against a connected server.
func (c *Client) request(ctx context.Context, serverName, method string, params interface{}) (json.RawMessage, error) {
	c.mu.RLock()
	conn, ok := c.servers[serverName]
	c.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("mcp: server %q not connected", serverName)
	}

	c.mu.Lock()
	id := c.nextRequestID()
	c.mu.Unlock()

	resp, err := conn.transport.Send(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, fmt.Errorf("mcp: %s %s: %w", method, serverName, err)
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("mcp: %s %s: %s: %w", method, serverName, resp.Error.Message, ErrRemote)
	}
	return resp.Result, nil
}

// defaultCallTimeout is applied when the parent context has no deadline.
const defaultCallTimeout = 60 * time.Second

// reconnectTimeout bounds a reconnect attempt. It is independent of the
// caller's context so a timed-out call can still restore a dead server.
const reconnectTimeout = 30 * time.Second

// connectTimeout bounds the initialize + tools/list handshake when the caller
// supplies no deadline of its own.
const connectTimeout = 30 * time.Second

// Call invokes a tool on a specific server. If the transport fails (e.g. the
// server crashed), it attempts one reconnect + retry. A JSON-RPC error from a
// healthy server is returned as-is — reconnecting would not help and would
// needlessly restart the subprocess.
func (c *Client) Call(ctx context.Context, serverName, toolName string, args json.RawMessage) (*ToolCallResult, error) {
	// Apply a default timeout if the caller's context is open-ended.
	// Servers may raise it (ClarifyPrompt compose_prompt with a local model
	// can run for minutes).
	if _, ok := ctx.Deadline(); !ok {
		timeout := defaultCallTimeout
		c.mu.RLock()
		if conn, ok := c.servers[serverName]; ok && conn.cfg.CallTimeout > 0 {
			timeout = conn.cfg.CallTimeout
		}
		c.mu.RUnlock()
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	result, err := c.callOnce(ctx, serverName, toolName, args)
	if err == nil {
		return result, nil
	}
	if errors.Is(err, ErrRemote) {
		// The server answered; the connection is fine.
		return nil, err
	}
	var taskErr *taskStartedError
	if errors.As(err, &taskErr) {
		// A task already ran (or was created) server-side; reconnecting and
		// retrying tools/call would duplicate the work.
		return nil, err
	}

	// The caller gave up (deadline or cancellation), which says nothing about
	// the server's health. Tearing it down here would kill a working
	// subprocess mid-work, and any tool slow enough to outrun the caller's
	// deadline would trigger it on every timeout.
	if ctx.Err() != nil {
		return nil, err
	}

	// Transport error → try one reconnect. Use a fresh context: the caller's
	// may be nearly exhausted, and a reconnect that inherits a dead deadline
	// would fail instantly and leave the server permanently unregistered.
	log.Printf("mcp: call %s.%s failed (%v), attempting reconnect", serverName, toolName, err)
	rctx, cancel := context.WithTimeout(context.Background(), reconnectTimeout)
	defer cancel()
	if reconnErr := c.Reconnect(rctx, serverName); reconnErr != nil {
		return nil, fmt.Errorf("mcp: call %s.%s: %w (reconnect failed: %v)", serverName, toolName, err, reconnErr)
	}
	log.Printf("mcp: reconnected to %s, retrying call", serverName)

	// Retry once after successful reconnect.
	return c.callOnce(ctx, serverName, toolName, args)
}

// callOnce performs a single tools/call RPC without retry.
func (c *Client) callOnce(ctx context.Context, serverName, toolName string, args json.RawMessage) (*ToolCallResult, error) {
	c.mu.RLock()
	conn, ok := c.servers[serverName]
	c.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("mcp: server %q not connected", serverName)
	}

	c.mu.Lock()
	id := c.nextRequestID()
	c.mu.Unlock()

	// Opt into live progress: servers only stream notifications/progress for
	// calls that carry a token. The request id is unique per connection, so it
	// doubles as the token.
	params := ToolCallParams{
		Name:      toolName,
		Arguments: args,
		Meta:      &RequestMeta{ProgressToken: id},
	}

	// Task augmentation (MCP 2025-11-25): only when the server declares
	// tasks.requests.tools.call and the tool marks taskSupport "required".
	c.mu.RLock()
	taskRequired := false
	if conn.serverCaps.Tasks != nil && conn.serverCaps.Tasks.Requests != nil &&
		conn.serverCaps.Tasks.Requests.Tools != nil && conn.serverCaps.Tasks.Requests.Tools.Call != nil {
		for _, ti := range conn.tools {
			if ti.Name == toolName && ti.Execution != nil && ti.Execution.TaskSupport == "required" {
				taskRequired = true
				break
			}
		}
	}
	c.mu.RUnlock()
	if taskRequired {
		ttl := int64(defaultTaskTTLms)
		params.Task = &TaskParams{TTL: &ttl}
	}

	resp, err := conn.transport.Send(ctx, JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  "tools/call",
		Params:  params,
	})
	if err != nil {
		// Tell the server to abort (MCP cancellation). Without this a long
		// tool call keeps burning CPU/model tokens after the caller gave up.
		if ctx.Err() != nil {
			nctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = conn.transport.Notify(nctx, "notifications/cancelled", CancelledParams{
				RequestID: id, Reason: ctx.Err().Error(),
			})
			cancel()
		}
		return nil, fmt.Errorf("mcp: call %s.%s: %w", serverName, toolName, err)
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("mcp: call %s.%s: %s: %w", serverName, toolName, resp.Error.Message, ErrRemote)
	}

	// A task-augmented call answers with CreateTaskResult instead of the
	// tool result. Await the task, then fetch its final result.
	var created CreateTaskResult
	if err := json.Unmarshal(resp.Result, &created); err == nil && created.Task.TaskID != "" {
		return c.awaitTask(ctx, serverName, &created.Task)
	}

	var result ToolCallResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		return nil, fmt.Errorf("mcp: parse result %s.%s: %w", serverName, toolName, err)
	}

	return &result, nil
}

// defaultTaskTTLms is the task lifetime we request for task-augmented calls
// (10 minutes). Servers may override it.
const defaultTaskTTLms = 10 * 60 * 1000

// taskStartedError marks an error that happened after a task was created
// server-side — Call must not reconnect + retry (that would duplicate work).
type taskStartedError struct{ err error }

func (e *taskStartedError) Error() string { return e.err.Error() }
func (e *taskStartedError) Unwrap() error { return e.err }

// awaitTask polls a task until it reaches a terminal status, then retrieves
// its result. Respects the server's pollInterval; on caller cancellation it
// sends tasks/cancel (best effort) so the server stops working.
func (c *Client) awaitTask(ctx context.Context, serverName string, task *Task) (*ToolCallResult, error) {
	for {
		if ctx.Err() != nil {
			cancelCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = c.CancelTask(cancelCtx, serverName, task.TaskID)
			cancel()
			return nil, ctx.Err()
		}
		switch task.Status {
		case TaskStatusCompleted:
			raw, err := c.GetTaskResult(ctx, serverName, task.TaskID)
			if err != nil {
				return nil, &taskStartedError{fmt.Errorf("mcp: task %s result: %w", task.TaskID, err)}
			}
			var result ToolCallResult
			if err := json.Unmarshal(raw, &result); err != nil {
				return nil, &taskStartedError{fmt.Errorf("mcp: parse task %s result: %w", task.TaskID, err)}
			}
			return &result, nil
		case TaskStatusFailed:
			return nil, &taskStartedError{fmt.Errorf("mcp: task %s failed: %s", task.TaskID, task.StatusMessage)}
		case TaskStatusCancelled:
			return nil, &taskStartedError{fmt.Errorf("mcp: task %s cancelled: %s", task.TaskID, task.StatusMessage)}
		case TaskStatusInputRequired:
			// tasks/result blocks until terminal and carries any server→client
			// input requests (elicitation) on the stream; our handler answers.
			raw, err := c.GetTaskResult(ctx, serverName, task.TaskID)
			if err != nil {
				if ctx.Err() != nil {
					continue
				}
				return nil, &taskStartedError{fmt.Errorf("mcp: task %s result: %w", task.TaskID, err)}
			}
			var result ToolCallResult
			if err := json.Unmarshal(raw, &result); err != nil {
				return nil, &taskStartedError{fmt.Errorf("mcp: parse task %s result: %w", task.TaskID, err)}
			}
			return &result, nil
		}

		// working (or an unknown non-terminal status): wait pollInterval.
		wait := time.Duration(task.PollInterval) * time.Millisecond
		if wait < 100*time.Millisecond {
			wait = 500 * time.Millisecond
		}
		if wait > 30*time.Second {
			wait = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			continue
		case <-time.After(wait):
		}
		updated, err := c.GetTask(ctx, serverName, task.TaskID)
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			return nil, &taskStartedError{fmt.Errorf("mcp: task %s poll: %w", task.TaskID, err)}
		}
		task = updated
	}
}

// GetTask fetches the current state of a task (tasks/get).
func (c *Client) GetTask(ctx context.Context, serverName, taskID string) (*Task, error) {
	raw, err := c.request(ctx, serverName, "tasks/get", TaskIDParams{TaskID: taskID})
	if err != nil {
		return nil, err
	}
	var task Task
	if err := json.Unmarshal(raw, &task); err != nil {
		return nil, fmt.Errorf("mcp: parse task %s: %w", serverName, err)
	}
	return &task, nil
}

// GetTaskResult retrieves the final result of a task (tasks/result).
func (c *Client) GetTaskResult(ctx context.Context, serverName, taskID string) (json.RawMessage, error) {
	return c.request(ctx, serverName, "tasks/result", TaskIDParams{TaskID: taskID})
}

// CancelTask asks the server to cancel a task (tasks/cancel).
func (c *Client) CancelTask(ctx context.Context, serverName, taskID string) (*Task, error) {
	raw, err := c.request(ctx, serverName, "tasks/cancel", TaskIDParams{TaskID: taskID})
	if err != nil {
		return nil, err
	}
	var task Task
	if err := json.Unmarshal(raw, &task); err != nil {
		return nil, fmt.Errorf("mcp: parse task %s: %w", serverName, err)
	}
	return &task, nil
}

// ListTasks lists tasks known to a server (tasks/list), all pages.
func (c *Client) ListTasks(ctx context.Context, serverName string) ([]Task, error) {
	var all []Task
	cursor := ""
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		var params interface{}
		if cursor != "" {
			params = map[string]string{"cursor": cursor}
		}
		raw, err := c.request(ctx, serverName, "tasks/list", params)
		if err != nil {
			return nil, err
		}
		var out TaskListResult
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, fmt.Errorf("mcp: parse tasks %s: %w", serverName, err)
		}
		all = append(all, out.Tasks...)
		if out.NextCursor == "" {
			return all, nil
		}
		if seen[out.NextCursor] {
			return nil, fmt.Errorf("mcp: tasks/list pagination loop at cursor %q", out.NextCursor)
		}
		seen[out.NextCursor] = true
		cursor = out.NextCursor
	}
	return nil, fmt.Errorf("mcp: tasks/list pagination exceeded 100 pages")
}

func (c *Client) nextRequestID() int {
	c.nextID++
	return c.nextID
}
