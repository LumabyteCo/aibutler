package cli

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/LumabyteCo/aibutler/internal/config"
	"github.com/LumabyteCo/aibutler/internal/mcp/watch"
)

// CmdMCP handles the `aibutler mcp` subcommands.
func CmdMCP(app *App, args []string, w io.Writer) error {
	if len(args) == 0 {
		fmt.Fprintln(w, "Usage: aibutler mcp <subcommand>")
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "Subcommands:")
		fmt.Fprintln(w, "  serve    Start MCP server on stdin/stdout")
		fmt.Fprintln(w, "  tools    List tools exposed via MCP server")
		fmt.Fprintln(w, "  watch    Check configured MCP servers' upstream repos for changes")
		return nil
	}

	switch args[0] {
	case "serve":
		return cmdMCPServe(app, w)
	case "tools":
		return cmdMCPTools(app, w)
	case "watch":
		return cmdMCPWatch(app, args[1:], w)
	default:
		return fmt.Errorf("unknown mcp subcommand: %s", args[0])
	}
}

func cmdMCPServe(app *App, w io.Writer) error {
	if app.MCPServer == nil {
		return fmt.Errorf("MCP server not initialized")
	}

	// Redirect log output to stderr so it doesn't interfere with JSON-RPC on stdout.
	log.SetOutput(os.Stderr)

	fmt.Fprintln(os.Stderr, "aibutler: MCP server starting on stdio...")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle shutdown signals.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Fprintln(os.Stderr, "aibutler: MCP server shutting down...")
		cancel()
	}()

	return app.MCPServer.Serve(ctx, os.Stdin, os.Stdout)
}

func cmdMCPTools(app *App, w io.Writer) error {
	if app.MCPServer == nil {
		return fmt.Errorf("MCP server not initialized")
	}

	tools := app.MCPServer.Tools()
	if len(tools) == 0 {
		fmt.Fprintln(w, "No tools exposed via MCP server.")
		return nil
	}

	fmt.Fprintf(w, "MCP server tools (%d):\n", len(tools))
	for _, t := range tools {
		fmt.Fprintf(w, "  %-30s %s\n", t.Name, t.Description)
	}
	return nil
}

// cmdMCPWatch checks the GitHub repo configured on each MCP server, refreshes
// and diffs the live tool surface, saves state, and prints a report. It is the
// manual form of the daily "mcp.upstream_watch" builtin schedule.
func cmdMCPWatch(app *App, args []string, w io.Writer) error {
	filter := ""
	if len(args) > 0 {
		filter = args[0]
	}
	var servers []config.MCPServerConfig
	for _, srv := range app.Config.Configurations.MCP.Servers {
		if strings.TrimSpace(srv.Repo) == "" {
			continue
		}
		if filter != "" && srv.Name != filter {
			continue
		}
		servers = append(servers, srv)
	}
	if len(servers) == 0 {
		if filter != "" {
			return fmt.Errorf("mcp watch: server %q has no repo configured", filter)
		}
		return fmt.Errorf("mcp watch: no MCP server has a repo configured — add `repo: owner/name` under configurations.mcp.servers[]")
	}
	if app.Offline != nil && app.Offline.IsEnabled() {
		return fmt.Errorf("mcp watch: offline mode is enabled")
	}

	token := ""
	if app.Vault != nil {
		if cred, err := app.Vault.Get(context.Background(), "github_token"); err == nil {
			token = string(cred.Value)
		}
	}
	runner := &watch.Runner{
		Upstream: watch.NewGitHubUpstream(token),
		Store:    watch.NewStore(app.DB.Conn()),
		Capture: func(ctx context.Context, server string, refresh bool) (watch.Surface, error) {
			return watch.Capture(ctx, app.MCPClient, server, refresh)
		},
	}
	ctx := context.Background()
	for _, srv := range servers {
		res, err := runner.Check(ctx, srv.Name, srv.Repo)
		if err != nil {
			return fmt.Errorf("mcp watch: %s: %w", srv.Name, err)
		}
		if res.Summary == "" {
			fmt.Fprintf(w, "%s (%s): no changes\n", srv.Name, srv.Repo)
			continue
		}
		fmt.Fprintln(w, res.Summary)
		fmt.Fprintln(w)
	}
	return nil
}
