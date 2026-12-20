package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"net/http"

	"github.com/LumabyteCo/aibutler/internal/audit"
	"github.com/LumabyteCo/aibutler/internal/changelog"
	"github.com/LumabyteCo/aibutler/internal/config"
	"github.com/LumabyteCo/aibutler/internal/skillsynth"

	"github.com/LumabyteCo/aibutler/internal/agent"
	"github.com/LumabyteCo/aibutler/internal/agent/bus"
	missionruntimepkg "github.com/LumabyteCo/aibutler/internal/agent/missionruntime"
	"github.com/LumabyteCo/aibutler/internal/agent/router"
	"github.com/LumabyteCo/aibutler/internal/agent/specialist"
	subprocpkg "github.com/LumabyteCo/aibutler/internal/bridge/subprocess"
	"github.com/LumabyteCo/aibutler/internal/capability"
	"github.com/LumabyteCo/aibutler/internal/channel"
	"github.com/LumabyteCo/aibutler/internal/i18n"
	"github.com/LumabyteCo/aibutler/internal/instance"
	"github.com/LumabyteCo/aibutler/internal/mcp/watch"
	"github.com/LumabyteCo/aibutler/internal/memory"
	bankpkg "github.com/LumabyteCo/aibutler/internal/memory/bank"
	"github.com/LumabyteCo/aibutler/internal/memory/digest"
	"github.com/LumabyteCo/aibutler/internal/memory/entity"
	"github.com/LumabyteCo/aibutler/internal/memory/graph"
	swarmws "github.com/LumabyteCo/aibutler/internal/memory/swarm"
	"github.com/LumabyteCo/aibutler/internal/memory/vector"
	"github.com/LumabyteCo/aibutler/internal/model"
	"github.com/LumabyteCo/aibutler/internal/prompt"
	a2aclient "github.com/LumabyteCo/aibutler/internal/protocol/a2a/client"
	a2aregistry "github.com/LumabyteCo/aibutler/internal/protocol/a2a/registry"
	"github.com/LumabyteCo/aibutler/internal/ratelimit"
	"github.com/LumabyteCo/aibutler/internal/reflection"
	"github.com/LumabyteCo/aibutler/internal/stopphrase"
	"github.com/LumabyteCo/aibutler/internal/streaming"
	"github.com/LumabyteCo/aibutler/internal/swarm"
	"github.com/LumabyteCo/aibutler/internal/tool"
)

// CmdRun starts the interactive mode:
// 1. Log startup message
// 2. Start scheduler (if enabled)
// 3. Resolve AI pipeline or fall back to echo
// 4. Start all enabled channels
// 5. Block until SIGINT/SIGTERM
// 6. Graceful shutdown
func CmdRun(app *App, _ []string, w io.Writer) error {
	lock, err := instance.AcquireLock(app.dataDir)
	if err != nil {
		if errors.Is(err, instance.ErrAlreadyRunning) {
			return fmt.Errorf("AI Butler is already running for %s — use `aibutler status` or `aibutler stop`", app.dataDir)
		}
		return err
	}
	defer lock.Release()
	defer instance.RemoveState(app.dataDir)

	fmt.Fprintf(w, "AI Butler v%s starting...\n", Version)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Resolve message handler: real AI pipeline or echo fallback.
	handler := resolveHandler(app, w)

	// Mission mode runtime — starts a background poller that picks up
	// planned missions and runs them via supervisor + worker pairs.
	// Cancellation of ctx (on shutdown) propagates through Start() and
	// drains the running supervisor goroutines. Task execution is stub
	// (EchoExecutor) in this initial integration; LLM-backed execution
	// is a follow-up that wires the existing agent loop in as the
	// TaskExecutor.
	if app.MissionRuntimeEnabled && app.MissionRuntime != nil {
		// Try to upgrade the runtime's executor from EchoExecutor to
		// an LLM-backed executor that runs each step through the
		// existing agent loop. If the model adapter isn't available
		// (no API key, offline mode, etc.), fall back to echo so the
		// runtime can still demonstrate orchestration mechanics.
		if adapter, _ := resolveModelAdapter(app); adapter != nil && app.Dispatcher != nil {
			llmExec, err := missionruntimepkg.NewLLMExecutor(missionruntimepkg.LLMExecutorConfig{
				Model: adapter,
				Tools: app.Dispatcher,
			})
			if err == nil {
				app.MissionRuntime.SetExecutor(llmExec)
				fmt.Fprintln(w, "Mission mode active: runtime started (LLM-backed task executor).")
			} else {
				fmt.Fprintf(w, "Mission mode active: runtime started (echo fallback — %v).\n", err)
			}
		} else {
			fmt.Fprintln(w, "Mission mode active: runtime started (echo fallback — no model adapter configured).")
		}
		fmt.Fprintln(w, "  Create missions via the mission.create tool.")
		fmt.Fprintln(w, "  Inspect via mission.list / mission.get / mission.events.")
		fmt.Fprintln(w, "  Pause / resume / cancel via mission.interrupt.")
		go func() {
			_ = app.MissionRuntime.Start(ctx)
		}()
	}

	// Start A2A HTTP server if enabled (runner was wired in resolveHandler).
	var a2aSrv *http.Server
	if app.Config.Configurations.A2A.Enabled && app.A2AHandler != nil {
		// Apply swarm safety config to handler.
		app.A2AHandler.SetMaxDepth(app.Config.Configurations.Swarm.MaxDepth)

		port := app.Config.Configurations.A2A.Port
		if port == 0 {
			port = 8081
		}
		// Wrap A2A handler with rate limiter (100 requests per minute per IP).
		rl := ratelimit.New(100, time.Minute)
		a2aHandler := rl.Middleware(app.A2AHandler)

		// Bind to localhost only by default to prevent unintended network exposure.
		// Use a reverse proxy or explicit BindAddress config for external access.
		bindAddr := "127.0.0.1"
		if app.Config.Configurations.A2A.BindAddress != "" {
			bindAddr = app.Config.Configurations.A2A.BindAddress
		}
		a2aSrv = &http.Server{
			Addr:         fmt.Sprintf("%s:%d", bindAddr, port),
			Handler:      a2aHandler,
			ReadTimeout:  30 * time.Second,
			WriteTimeout: 30 * time.Second,
			IdleTimeout:  120 * time.Second,
		}
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("PANIC recovered in a2a-server: %v", r)
				}
			}()
			if err := a2aSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Printf("a2a: server error: %v", err)
			}
		}()
		fmt.Fprintf(w, "A2A server listening on %s:%d\n", bindAddr, port)
	}

	// Start scheduler if enabled (after handler resolved so factory can be set as runner).
	if app.Scheduler != nil {
		app.Scheduler.Start(ctx)
		// Recover any missed cron runs from downtime.
		if recovered, err := app.Scheduler.RecoverMissed(ctx); err != nil {
			log.Printf("scheduler: recover missed: %v", err)
		} else if recovered > 0 {
			fmt.Fprintf(w, "Scheduler recovered %d missed runs.\n", recovered)
		}
		fmt.Fprintln(w, "Scheduler started.")
	}

	// Start token lifecycle manager (background OAuth refresh).
	if app.Lifecycle != nil {
		app.Lifecycle.Start(ctx)
	}

	// Start background session cleanup (configurable interval and max age).
	app.Sessions.StartCleanupLoop(ctx,
		app.Config.Options.Sessions.CleanupInterval,
		app.Config.Options.Sessions.MaxAge)

	// Start auth session cleanup (remove expired login sessions every 10 minutes).
	if app.Authenticator != nil {
		app.Authenticator.StartCleanup(ctx, 10*time.Minute)
	}

	// Start all registered channels.
	channels := app.Channels.All()
	started := 0
	for name, ch := range channels {
		if err := ch.Start(ctx, handler); err != nil {
			log.Printf("channel %s failed to start: %v", name, err)
			continue
		}
		fmt.Fprintf(w, "Channel started: %s\n", name)
		started++
	}

	if started == 0 && app.Scheduler == nil {
		fmt.Fprintln(w, "No channels or scheduler running. Use 'aibutler setup' to configure.")
		return nil
	}

	// Start LAN discovery (if webchat is enabled).
	for _, ch := range app.Config.Settings.ActiveChannels {
		if ch == "webchat" && app.LANDiscovery != nil {
			if err := app.LANDiscovery.Start(ctx); err != nil {
				log.Printf("lan: start error: %v", err)
			} else {
				fmt.Fprintln(w, "LAN discovery started.")
			}
			break
		}
	}

	// Start auto-updater (if check URL is configured).
	if app.Updater != nil {
		if err := app.Updater.Start(ctx); err != nil {
			log.Printf("updater: start error: %v", err)
		}
	}

	// U5: Start config file watcher for hot-reload of hooks and permissions.
	var stopWatcher func()
	if app.configPath != "" {
		stopWatcher = app.Config.StartWatcher(ctx, app.configPath, 60*time.Second, func(newCfg *config.Config) {
			log.Println("config: hot-reload applied (hooks + permissions)")
		})
	}

	// Start workspace TTL enforcer (purges stale swarm workspace entries).
	var stopTTL func()
	if app.SwarmWorkspace != nil {
		ttlHours := app.Config.Configurations.Swarm.WorkspaceTTLHours
		if ttlHours <= 0 {
			ttlHours = 24
		}
		stopTTL = swarmws.StartTTLEnforcer(ctx, app.SwarmWorkspace, time.Hour, ttlHours)
	}

	// Publish instance state and show the WebChat handoff URL. The actual
	// bound port may differ from the configured port in auto-port mode.
	if app.webChatAdapter != nil && app.webChatAdapter.Port() > 0 {
		bind := app.Config.Configurations.Web.BindAddress
		ollamaPID, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("AIBUTLER_OLLAMA_PID")))
		ollamaManaged := strings.EqualFold(strings.TrimSpace(os.Getenv("AIBUTLER_OLLAMA_MANAGED")), "1") || strings.EqualFold(strings.TrimSpace(os.Getenv("AIBUTLER_OLLAMA_MANAGED")), "true")
		st := &instance.State{
			Version:       Version,
			InstanceID:    app.instanceID,
			PID:           os.Getpid(),
			Bind:          bind,
			Port:          app.webChatAdapter.Port(),
			URL:           instance.BaseURL(bind, app.webChatAdapter.Port()),
			HandoffToken:  app.handoffToken,
			StartedAt:     time.Now().UTC(),
			OllamaURL:     strings.TrimSpace(os.Getenv("AIBUTLER_OLLAMA_URL")),
			OllamaPID:     ollamaPID,
			OllamaManaged: ollamaManaged,
		}
		if err := instance.WriteState(app.dataDir, st); err != nil {
			log.Printf("instance: write state: %v", err)
		}
		fmt.Fprintf(w, "\nWebChat: %s\n", instance.HandoffURL(st))
		fmt.Fprintf(w, "Dashboard: %s/api/dashboard/stats\n", st.URL)
	}

	fmt.Fprintln(w, "\nReady. Press Ctrl+C to stop.")

	// Block until signal.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	fmt.Fprintln(w, "\nShutting down...")
	cancel()

	// Stop channels gracefully.
	stopCtx := context.Background()
	for name, ch := range channels {
		if err := ch.Stop(stopCtx); err != nil {
			log.Printf("channel %s stop error: %v", name, err)
		}
	}

	// Stop workspace TTL enforcer.
	if stopTTL != nil {
		stopTTL()
	}

	// Stop LAN discovery.
	if app.LANDiscovery != nil {
		app.LANDiscovery.Stop()
	}

	// Stop config watcher.
	if stopWatcher != nil {
		stopWatcher()
	}

	// Stop updater.
	if app.Updater != nil {
		app.Updater.Stop()
	}

	// Stop A2A server if running.
	if a2aSrv != nil {
		if err := a2aSrv.Shutdown(stopCtx); err != nil {
			log.Printf("a2a: shutdown error: %v", err)
		}
	}

	fmt.Fprintln(w, "Stopped.")
	return nil
}

// resolveHandler tries to create the real AI pipeline handler.
// Falls back to echo if no API key is configured.
func resolveHandler(app *App, w io.Writer) channel.MessageHandler {
	adapter, provider := resolveModelAdapter(app)
	if adapter == nil {
		fmt.Fprintln(w, "No API key found. Running in echo mode.")
		fmt.Fprintln(w, "  Add key: ./aibutler vault set anthropic_api_key sk-ant-...")
		fmt.Fprintln(w, "  Or:      ./aibutler vault set openai_api_key sk-...")
		return echoHandler(app)
	}

	// Phase 2 — hybrid local/cloud router. When a small local model is
	// configured (configurations.models.local) and fast-intent routing is
	// enabled, short device-command utterances go to the local model:
	// ~1-2s answers that keep working offline ("lights off" on a Pi with
	// no internet). Everything else — memory, reasoning, tools — stays on
	// the primary model. Deny-by-default: without both settings the
	// behavior is exactly what it was before.
	if localName := app.Config.Configurations.Models.Local; localName != "" && app.Config.Configurations.Models.Routing.FastIntentLocal {
		if localAdapter := resolveLocalModelAdapter(app, localName); localAdapter != nil {
			router := model.NewRouter(model.RouterConfig{
				Local:       localAdapter,
				LocalName:   "Local (" + localName + ")",
				Primary:     adapter,
				PrimaryName: provider,
			})
			adapter = router
			provider = provider + " + Local fast-intent (" + localName + ")"
		}
	}

	fmt.Fprintf(w, "AI provider connected: %s\n", provider)

	// Wire embedding provider for vector search (if available).
	if app.HybridSearcher != nil && app.VectorStore != nil {
		embedder, embedProvider := resolveEmbedder(app)
		if embedder != nil {
			app.HybridSearcher.SetVectorSearch(app.VectorStore, embedder.Embed)
			// Also wire the indexer into the shared memory store so that
			// SaveThought and SaveTranscript automatically populate
			// memory_vectors on the way in. Without this, memory_vectors
			// stays empty and hybrid search silently degrades to FTS5+graph.
			if app.MemStore != nil {
				indexer := memory.NewVectorIndexer(app.VectorStore, embedder.Embed, embedProvider)
				app.MemStore.SetIndexer(indexer)
			}
			fmt.Fprintf(w, "Embedding provider connected: %s\n", embedProvider)
		} else {
			fmt.Fprintln(w, "Vector search disabled (no embedding provider found).")
			fmt.Fprintln(w, "  To enable semantic search, do one of:")
			fmt.Fprintln(w, "  1. Install Ollama (https://ollama.com) and run: ollama pull nomic-embed-text")
			fmt.Fprintln(w, "  2. Add OpenAI key: ./aibutler vault set openai_api_key sk-...")
			fmt.Fprintln(w, "  3. Set in config.yaml: configurations.embedding.provider: ollama")
			fmt.Fprintln(w, "  Memory search will use keyword matching (FTS5) until embeddings are configured.")
		}
	}

	// Load skills for the prompt composer.
	if err := app.Composer.LoadSkills(); err != nil {
		log.Printf("warning: could not load skills: %v", err)
	}

	// Resolve custom role router (for ModeCustom).
	var roleRouter *agent.RoleRouter
	if app.Config.Settings.AgentMode == "custom" {
		var roles []agent.CustomRole
		// Load roles from config first.
		for _, spec := range app.Config.Configurations.Agents.CustomRoles {
			roles = append(roles, agent.CustomRole{
				Name:        spec.Name,
				Description: spec.Description,
				Model:       spec.Model,
				Tools:       spec.Tools,
				Prompt:      spec.Prompt,
			})
		}
		// Merge roles from DB (overrides config if same name).
		dbRoles, _ := agent.LoadRolesFromDB(context.Background(), app.DB.Conn())
		nameSet := make(map[string]bool, len(roles))
		for _, r := range roles {
			nameSet[r.Name] = true
		}
		for _, r := range dbRoles {
			if !nameSet[r.Name] {
				roles = append(roles, r)
			}
		}
		routing := app.Config.Configurations.Agents.Routing
		if routing == "" {
			routing = "classify"
		}
		roleRouter = agent.NewRoleRouter(roles, routing, app.DB.Conn())
	}

	// Create post-run processor for FTS5 indexing + entity extraction.
	// Reuse the shared Store/EntityStore from Bootstrap so that anything
	// wired up here (like the vector indexer above) also applies to the
	// transcript-save path taken by every chat turn.
	postProc := &postRunProcessor{mem: app.MemStore, entities: app.EntityStore}

	// Skill synthesis (opt-in): completed multi-step work with a grounded
	// success signal can be distilled into a staged skill proposal. The
	// synthesizer's capability clamp is the resource list of the same
	// default set the factory below runs with — a learned skill can never
	// declare access the run that taught it didn't have.
	if app.Config.Configurations.SkillSynthesis.Enabled {
		synthCaps := append([]capability.Capability{}, capability.MessagingDefaults()...)
		synthCaps = append(synthCaps, capability.IoTDefaults()...)
		var capResources []string
		for _, c := range synthCaps {
			capResources = append(capResources, c.Resource)
		}
		ledger := changelog.New(app.DB.Conn(), audit.NewSQLiteAuditor(app.DB.Conn()))
		postProc.synth = skillsynth.New(skillsynth.Config{
			Enabled:      true,
			MinToolCalls: app.Config.Configurations.SkillSynthesis.MinToolCalls,
			VerifyTools:  app.Config.Configurations.SkillSynthesis.VerifyTools,
			SkillsDir:    app.Config.SkillsDir(),
		}, adapter, app.DB.Conn(), ledger, capResources)
		postProc.synth.SetToolCapabilityResolver(func(toolName string) string {
			if t, ok := app.Tools.Get(toolName); ok {
				return t.Capability()
			}
			return ""
		})
	}

	// Create compactor for context window management.
	compactor := prompt.NewCompactor(prompt.DefaultCompactorConfig())

	// Create agent factory.
	// Capability set = messaging defaults + IoT overlay (iot.sensor.read +
	// iot.device.discover + comfort control). Safety IoT control is NOT
	// granted by default — it requires configurations.iot.
	// safety_control_enabled: true AND still demands confirmation + PIN
	// per call. Deny-by-default is the security posture for
	// access-granting devices (locks, alarms, garages).
	defaultCaps := append([]capability.Capability{}, capability.MessagingDefaults()...)
	defaultCaps = append(defaultCaps, capability.IoTDefaults()...)
	if app.Config.Configurations.IoT.SafetyControlEnabled {
		defaultCaps = append(defaultCaps, capability.Capability{
			Resource:   "iot.safety.control",
			Devices:    []string{"*"},
			RateLimit:  &capability.RateLimit{MaxCalls: 10, Window: time.Hour},
			AuditLevel: capability.AuditFull,
		})
		log.Printf("iot: safety control ENABLED via config — tier-3 commands (locks/alarms/garages) will still require confirmation + PIN per call")
	}
	factory := model.NewFactory(model.FactoryConfig{
		Composer:      app.Composer,
		Model:         adapter,
		Tools:         app.Dispatcher,
		Caps:          capability.NewCapabilitySet(defaultCaps),
		Tracker:       app.Tracker,
		DB:            app.DB.Conn(),
		Config:        app.Config,
		RoleRouter:    roleRouter,
		PostProcessor: postProc,
		Compactor:     compactor,
		BatchExecutor: app.BatchExecutor,
	})

	// Wire factory as scheduler runner so scheduled tasks can execute.
	if app.Scheduler != nil {
		app.Scheduler.SetRunner(factory)

		// Deliver scheduled outcomes to the schedule's channel. Without
		// this, briefings and partially completed routines ran silently.
		// Webchat accounts are connection-scoped, so it broadcasts to the
		// local tabs instead of targeting a stale remote-address key.
		app.Scheduler.SetNotifier(func(ctx context.Context, chName, accountID, text string) error {
			queueWebchat := func() error {
				if app.Notifications == nil {
					return fmt.Errorf("webchat is offline and no notification store is available")
				}
				if _, err := app.Notifications.Enqueue(ctx, "webchat", accountID, text); err != nil {
					return err
				}
				log.Printf("scheduler: webchat offline; queued notification for the next connection")
				return nil
			}
			ch, ok := app.Channels.Get(chName)
			if !ok {
				if chName == "webchat" {
					return queueWebchat()
				}
				return fmt.Errorf("channel %q is not registered", chName)
			}
			sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if broadcaster, ok := ch.(interface {
				Broadcast(context.Context, channel.OutgoingMessage) error
			}); ok {
				if err := broadcaster.Broadcast(sendCtx, channel.OutgoingMessage{Text: text}); err != nil {
					if chName == "webchat" {
						return queueWebchat()
					}
					return err
				}
				return nil
			}
			if err := ch.Send(sendCtx, accountID, channel.OutgoingMessage{Text: text}); err != nil {
				if chName == "webchat" {
					return queueWebchat()
				}
				return err
			}
			return nil
		})

		// MCP upstream watch: servers with a GitHub repo configured get a
		// daily check for new commits/releases. On change the watcher
		// refreshes tools, diffs the surface, and reports via webchat.
		if app.MCPClient != nil {
			var watched []config.MCPServerConfig
			for _, srv := range app.Config.Configurations.MCP.Servers {
				if strings.TrimSpace(srv.Repo) != "" {
					watched = append(watched, srv)
				}
			}
			if len(watched) > 0 {
				watchStore := watch.NewStore(app.DB.Conn())
				app.Scheduler.RegisterBuiltin("mcp.upstream_watch", func(ctx context.Context) (string, error) {
					if app.Offline != nil && app.Offline.IsEnabled() {
						return "offline mode: MCP upstream watch skipped", nil
					}
					token := ""
					if app.Vault != nil {
						if cred, err := app.Vault.Get(ctx, "github_token"); err == nil {
							token = string(cred.Value)
						}
					}
					runner := &watch.Runner{
						Upstream: watch.NewGitHubUpstream(token),
						Store:    watchStore,
						Capture: func(ctx context.Context, server string, refresh bool) (watch.Surface, error) {
							return watch.Capture(ctx, app.MCPClient, server, refresh)
						},
						Notify: func(ctx context.Context, text string) error {
							return deliverWebchatNotice(ctx, app, text)
						},
					}
					var summaries []string
					for _, srv := range watched {
						res, err := runner.Check(ctx, srv.Name, srv.Repo)
						if err != nil {
							summaries = append(summaries, fmt.Sprintf("%s: watch error: %v", srv.Name, err))
							continue
						}
						if res.Summary != "" {
							summaries = append(summaries, res.Summary)
						}
					}
					if len(summaries) == 0 {
						return "MCP upstream watch: no changes", nil
					}
					return strings.Join(summaries, "\n\n"), nil
				})
				if err := app.Scheduler.EnsureBuiltinSchedule(context.Background(), "mcp-upstream-watch", "0 9 * * *",
					"mcp.upstream_watch", nil); err != nil {
					log.Printf("mcp watch: ensure schedule: %v", err)
				}
			}
		}

		// Idle-time reflection (opt-in): a scheduled, deterministic
		// maintenance pass — no model, no tools — that surfaces
		// contradictions for review, flags stale high-importance facts,
		// checks index health, and (when an embedder exists) backfills
		// missing vectors. Registered as a scheduler builtin so it gets
		// cron persistence, run history, and downtime recovery.
		if app.Config.Configurations.Reflection.Enabled {
			digests := digest.NewGenerator(app.DB.Conn(), app.MemStore, app.EntityStore, graph.NewStore(app.DB.Conn()))
			var bf reflection.Backfiller
			if embedder, embedProvider := resolveEmbedder(app); embedder != nil && app.VectorStore != nil {
				bf = &backfillAdapter{inner: memory.NewBackfiller(app.DB.Conn(), app.VectorStore, embedder.EmbedBatch, embedProvider)}
			}
			maint := reflection.New(app.DB.Conn(), app.MemStore, digests, bf)
			app.Scheduler.RegisterBuiltin("memory.maintenance", maint.Run)
			cronExpr := app.Config.Configurations.Reflection.Cron
			if cronExpr == "" {
				cronExpr = "0 3 * * *"
			}
			if err := app.Scheduler.EnsureBuiltinSchedule(context.Background(), "memory-maintenance", cronExpr,
				"memory.maintenance", []string{"memory.read", "memory.write"}); err != nil {
				log.Printf("reflection: ensure schedule: %v", err)
			}
		} else {
			// Opted out after having been enabled: quiet the schedule row
			// instead of letting it fail nightly on an unregistered builtin.
			app.Scheduler.DisableBuiltinSchedule(context.Background(), "memory.maintenance")
		}
	}

	// Wire factory as A2A task runner (replaces the bootstrap-time stub).
	if app.A2AHandler != nil {
		app.A2AHandler.SetRunner(&factoryRunner{factory: factory})
	}

	// Wire factory into the MCP v2 server so `butler.agent.delegate` from
	// external MCP clients actually runs a task end-to-end instead of
	// returning "not yet implemented". The MCP server was constructed in
	// app.go before the factory existed; we inject the runner here now
	// that it's built.
	if app.MCPAgentAdapter != nil {
		app.MCPAgentAdapter.SetRunner(factory)
	}

	// Inject the agent factory into the /api/vscode/ handler so editor
	// extension commands (ask/explain/fix/tests) run through the full
	// agent pipeline.
	if app.VSCodeRunnerSetter != nil {
		app.VSCodeRunnerSetter.SetRunner(&vscodeAgentRunner{factory: factory})
	}

	// Wire swarm orchestrator (when enabled in config).
	if app.Config.Configurations.Swarm.Enabled {
		orch := swarm.New(app.DB.Conn(), adapter, &registryAdapter{reg: app.AgentRegistry}, &factoryRunner{factory: factory})
		// Apply budget cap from config.
		if app.Config.Configurations.Swarm.BudgetUSD > 0 {
			orch.SetBudget(app.Config.Configurations.Swarm.BudgetUSD)
		}
		swarmName, swarmDesc, swarmSchema, swarmCap, swarmExec := swarm.NewSwarmTool(orch, app.SwarmWorkspace)
		app.Tools.Register(&tool.FuncTool{ToolName: swarmName, ToolDesc: swarmDesc, ToolSchema: swarmSchema, ToolCap: swarmCap, Exec: swarmExec})

		// Wire orch into the MCP v2 server so `butler.swarm.run` dispatches
		// to the real orchestrator instead of the configured-out error.
		// Only wired when swarm is enabled — MCP clients get a precise
		// "not configured in this build" error otherwise.
		if app.MCPServerV2 != nil {
			app.MCPServerV2.SetSwarmRunner(&mcpSwarmRunnerAdapter{orch: orch})
		}
	}

	// Wire swarm mode components: router + message bus.
	if app.Config.Settings.AgentMode == "swarm" {
		specs := specialist.DefaultSpecialists()
		routes := specialist.BuildRoutes(specs)
		agentRouter := router.New(routes, adapter, app.DB.Conn())
		app.AgentRouter = agentRouter // Available for swarm message routing
		msgBus := bus.New()
		app.MessageBus = msgBus // Available for inter-agent pub/sub communication

		fmt.Fprintln(w, "Swarm mode active: router + message bus wired.")
		fmt.Fprintf(w, "  Specialists: %d configured\n", len(specs))

		// Double concurrency limit in swarm mode.
		maxConcurrent := app.Config.Configurations.Agents.MaxConcurrent * 2
		if maxConcurrent < 10 {
			maxConcurrent = 10
		}
		app.Config.Configurations.Agents.MaxConcurrent = maxConcurrent
	}

	// Register agent orchestration tools.
	agentSem := agent.NewSemaphore(app.Config.Configurations.Agents.MaxConcurrent)
	userSem := agent.NewUserSemaphore(agentSem, app.Config.Options.Agents.PerUserAgentLimit)
	delegateCfg := agent.DelegateConfig{
		Model:             adapter,
		Tools:             app.Dispatcher,
		Caps:              capability.NewCapabilitySet(capability.MessagingDefaults()),
		DB:                app.DB.Conn(),
		Timeout:           app.Config.Options.Agents.SubagentTimeout,
		MaxDepth:          app.Config.Configurations.Agents.MaxDepth,
		PerSubagentBudget: app.Config.Options.Agents.PerSubagentBudget,
		BackgroundMax:     app.Config.Options.Agents.BackgroundMax,
		Semaphore:         agentSem,
		UserSemaphore:     userSem,
	}
	dName, dDesc, dSchema, dCap, dExec := agent.NewDelegateTool(delegateCfg)
	app.Tools.Register(&tool.FuncTool{ToolName: dName, ToolDesc: dDesc, ToolSchema: dSchema, ToolCap: dCap, Exec: dExec})
	sName, sDesc, sSchema, sCap, sExec := agent.NewSpawnTool(delegateCfg)
	app.Tools.Register(&tool.FuncTool{ToolName: sName, ToolDesc: sDesc, ToolSchema: sSchema, ToolCap: sCap, Exec: sExec})

	// Agent lifecycle tools (status, cancel, list).
	conn := app.DB.Conn()
	for _, toolFactory := range []func(*sql.DB) (string, string, string, string, func(context.Context, string) (string, error)){
		agent.NewStatusTool,
		agent.NewCancelTool,
		agent.NewListBackgroundTool,
	} {
		tName, tDesc, tSchema, tCap, tExec := toolFactory(conn)
		app.Tools.Register(&tool.FuncTool{ToolName: tName, ToolDesc: tDesc, ToolSchema: tSchema, ToolCap: tCap, Exec: tExec})
	}

	// Agent mesh tools (peer delegation, critic, task status).
	meshReg := &meshRegistryAdapter{reg: app.AgentRegistry}
	meshRunner := &factoryRunner{factory: factory}
	// Wire A2A v2 client as the mesh A2A adapter.
	a2aHTTPClient := a2aclient.New(app.Config.Options.Models.RetryCount)
	meshA2A := a2aclient.NewMeshAdapter(a2aHTTPClient)

	// E7: Create composite A2A client that tries A2A first, then subprocess bridges.
	var peerA2A agent.A2AClient = meshA2A
	if len(app.SubprocessBridges) > 0 {
		peerA2A = &compositeA2AClient{a2a: meshA2A, bridges: app.SubprocessBridges}
	}
	peerName, peerDesc, peerSchema, peerCap, peerExec := agent.NewPeerTool(meshReg, meshRunner, peerA2A)
	app.Tools.Register(&tool.FuncTool{ToolName: peerName, ToolDesc: peerDesc, ToolSchema: peerSchema, ToolCap: peerCap, Exec: peerExec})
	criticName, criticDesc, criticSchema, criticCap, criticExec := agent.NewCriticTool(meshRunner)
	app.Tools.Register(&tool.FuncTool{ToolName: criticName, ToolDesc: criticDesc, ToolSchema: criticSchema, ToolCap: criticCap, Exec: criticExec})
	statusName, statusDesc, statusSchema, statusCap, statusExec := agent.NewTaskStatusTool(meshA2A)
	app.Tools.Register(&tool.FuncTool{ToolName: statusName, ToolDesc: statusDesc, ToolSchema: statusSchema, ToolCap: statusCap, Exec: statusExec})

	// U1+U2+U4: Wire streaming pipeline components at runtime.
	// streamDeliverFn creates a StreamDelivery for channels that support streaming.
	// BackpressureRelay pipes model output through backpressure handling before
	// delivery, and CollectStreamResponse aggregates the stream into a Response.
	streamDeliverFn := func(ctx context.Context, ch channel.Channel, accountID string, events <-chan agent.StreamEvent) agent.Response {
		// U4: Relay events through backpressure handler.
		relayed := make(chan agent.StreamEvent, streaming.DefaultStreamConfig().BufferSize)
		done := make(chan struct{})
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("PANIC recovered in streaming-relay: %v", r)
				}
			}()
			streaming.BackpressureRelay(events, relayed, done)
		}()

		// U1: Create a StreamDelivery for the target channel.
		delivery := channel.NewStreamDelivery(ch, accountID, 500*time.Millisecond)

		// Tee: deliver tokens to channel while collecting for response.
		collected := make(chan agent.StreamEvent, streaming.DefaultStreamConfig().BufferSize)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("PANIC recovered in stream-delivery: %v", r)
				}
			}()
			defer close(collected)
			for evt := range relayed {
				// Forward to collector.
				collected <- evt
				// Deliver text deltas to channel.
				if evt.Type == "text_delta" && evt.Text != "" {
					_ = delivery.DeliverToken(ctx, evt.Text)
				}
			}
			_ = delivery.Flush(ctx)
		}()

		// U2: Collect all events into a final Response for cost tracking.
		return model.CollectStreamResponse(collected)
	}
	// Create router with all dependencies.
	bundle := i18n.New(app.Config.Settings.Language)
	stop := stopphrase.NewMatcher(bundle)
	typing := channel.NewTypingManager(
		time.Duration(app.Config.Options.Typing.IntervalMs)*time.Millisecond,
		time.Duration(app.Config.Options.Typing.TimeoutMs)*time.Millisecond,
	)
	router := channel.NewRouter(channel.RouterConfig{
		Sessions:      app.Sessions,
		Stop:          stop,
		Typing:        typing,
		Channels:      app.Channels,
		Config:        app.Config,
		I18n:          bundle,
		DB:            app.DB.Conn(),
		Agent:         factory,
		Voice:         app.Voice,
		Media:         app.MediaPipeline,
		Tracker:       app.Tracker,
		StreamDeliver: streamDeliverFn,
	})

	return router.HandleMessage
}

// resolveModelAdapter checks for API keys in the vault and creates the appropriate ModelAdapter.
// It creates a single pooled HTTP client shared across all adapters for connection reuse.
func resolveModelAdapter(app *App) (agent.ModelAdapter, string) {
	cfg := app.Config
	timeout := cfg.Options.Models.RequestTimeout
	retries := cfg.Options.Models.RetryCount
	modelName := cfg.Configurations.Models.Primary

	// Create a single pooled HTTP client for all model adapters.
	pooledClient, _ := model.NewPooledClient(model.DefaultPoolConfig(), timeout)

	ctx := context.Background()

	// Check for Anthropic API key.
	if cred, err := app.Vault.Get(ctx, "anthropic_api_key"); err == nil && len(cred.Value) > 0 {
		if modelName == "" || strings.HasPrefix(modelName, "claude") {
			if modelName == "" {
				modelName = "claude-sonnet-4-6"
			}
			adapter := model.NewClaude(string(cred.Value), modelName, timeout, retries)
			adapter.SetHTTPClient(pooledClient)
			adapter.SetMaxTokens(cfg.Options.Models.MaxTokens)
			adapter.SetTemperature(cfg.Options.Models.Temperature)
			return adapter, "Anthropic Claude"
		}
	}

	// Check for OpenAI API key.
	if cred, err := app.Vault.Get(ctx, "openai_api_key"); err == nil && len(cred.Value) > 0 {
		if modelName == "" || strings.HasPrefix(modelName, "gpt") {
			if modelName == "" {
				modelName = "gpt-4o"
			}
			adapter := model.NewOpenAI(string(cred.Value), modelName, timeout, retries)
			adapter.SetHTTPClient(pooledClient)
			adapter.SetMaxTokens(cfg.Options.Models.MaxTokens)
			adapter.SetTemperature(cfg.Options.Models.Temperature)
			return adapter, "OpenAI"
		}
	}

	// Check for Google Gemini API key.
	if cred, err := app.Vault.Get(ctx, "gemini_api_key"); err == nil && len(cred.Value) > 0 {
		if modelName == "" || strings.HasPrefix(modelName, "gemini") {
			if modelName == "" {
				modelName = "gemini-2.0-flash"
			}
			adapter := model.NewGemini(string(cred.Value), modelName, timeout, retries)
			adapter.SetHTTPClient(pooledClient)
			adapter.SetMaxTokens(cfg.Options.Models.MaxTokens)
			adapter.SetTemperature(cfg.Options.Models.Temperature)
			return adapter, "Google Gemini"
		}
	}

	// Check for xAI (Grok) API key.
	if cred, err := app.Vault.Get(ctx, "xai_api_key"); err == nil && len(cred.Value) > 0 {
		if modelName == "" || strings.HasPrefix(modelName, "grok") {
			if modelName == "" {
				modelName = "grok-2"
			}
			adapter := model.NewOpenAICompat("https://api.x.ai/v1/chat/completions", string(cred.Value), modelName, timeout, retries)
			adapter.SetHTTPClient(pooledClient)
			adapter.SetMaxTokens(cfg.Options.Models.MaxTokens)
			adapter.SetTemperature(cfg.Options.Models.Temperature)
			return adapter, "xAI Grok"
		}
	}

	// Check for OpenAI-compatible endpoint (Ollama, LM Studio, etc.).
	// If model name is not claude/gpt/gemini/grok, assume local model.
	if modelName != "" && !strings.HasPrefix(modelName, "claude") && !strings.HasPrefix(modelName, "gpt") && !strings.HasPrefix(modelName, "gemini") && !strings.HasPrefix(modelName, "grok") {
		// Strip provider-hint prefixes. Docs and setup tell users to write
		// "ollama/llama3", "lmstudio/qwen", "vllm/mistral", etc., so they can
		// see at a glance which backend the model is for. The OpenAI-compat
		// endpoint itself wants the bare model name — stripping here means
		// both forms work and users following the docs don't silently end up
		// with Ollama rejecting the "ollama/" prefix as an unknown model.
		bareName := modelName
		for _, p := range []string{"ollama/", "lmstudio/", "vllm/", "localai/", "groq/", "deepseek/", "openai_compat/", "local/"} {
			if strings.HasPrefix(bareName, p) {
				bareName = strings.TrimPrefix(bareName, p)
				break
			}
		}
		compatURL := cfg.Configurations.Models.BaseURL
		if compatURL == "" {
			compatURL = model.DefaultOllamaURL
		}
		// Normalize: if the user supplied only the base hostname
		// (e.g. "https://ollama.com"), append the standard chat path so
		// they don't have to remember the trailing /v1/chat/completions.
		if !strings.Contains(compatURL, "/chat/completions") {
			compatURL = strings.TrimRight(compatURL, "/") + "/v1/chat/completions"
		}
		apiKey := ""
		if cred, err := app.Vault.Get(ctx, "openai_compat_api_key"); err == nil {
			apiKey = string(cred.Value)
		}
		adapter := model.NewOpenAICompat(compatURL, apiKey, bareName, timeout, retries)
		adapter.SetHTTPClient(pooledClient)
		adapter.SetMaxTokens(cfg.Options.Models.MaxTokens)
		adapter.SetTemperature(cfg.Options.Models.Temperature)
		label := "Local"
		if strings.Contains(compatURL, "ollama.com") {
			label = "Ollama Cloud"
		}
		return adapter, label + " (" + bareName + ")"
	}

	return nil, ""
}

// resolveEmbedder checks config and vault for embedding providers.
// Priority: explicit config > OpenAI API key > Ollama auto-detect.
func resolveEmbedder(app *App) (vector.Embedder, string) {
	cfg := app.Config.Configurations.Embedding
	timeout := app.Config.Options.Models.RequestTimeout
	ctx := context.Background()

	provider := cfg.Provider
	embedModel := cfg.Model

	// Explicit provider in config.
	switch provider {
	case "openai":
		if cred, err := app.Vault.Get(ctx, "openai_api_key"); err == nil && len(cred.Value) > 0 {
			if embedModel == "" {
				embedModel = "text-embedding-3-small"
			}
			return model.NewEmbeddingOpenAI(string(cred.Value), embedModel, timeout), "OpenAI Embeddings"
		}
		return nil, ""
	case "ollama":
		if embedModel == "" {
			embedModel = "nomic-embed-text"
		}
		baseURL := cfg.BaseURL
		if baseURL != "" {
			// User specified a custom base URL — append /api/embed if not present.
			if !strings.HasSuffix(baseURL, "/api/embed") {
				baseURL = strings.TrimRight(baseURL, "/") + "/api/embed"
			}
		}
		return model.NewEmbeddingOllamaWithURL(baseURL, embedModel, timeout), "Ollama Embeddings (" + embedModel + ")"
	case "openai_compat":
		apiKey := ""
		if cred, err := app.Vault.Get(ctx, "openai_compat_api_key"); err == nil {
			apiKey = string(cred.Value)
		}
		if embedModel == "" {
			embedModel = "nomic-embed-text"
		}
		return model.NewEmbeddingCompat(cfg.BaseURL, apiKey, embedModel, timeout), "OpenAI-Compatible Embeddings (" + embedModel + ")"
	}

	// Auto-detect: check for OpenAI key.
	if cred, err := app.Vault.Get(ctx, "openai_api_key"); err == nil && len(cred.Value) > 0 {
		if embedModel == "" {
			embedModel = "text-embedding-3-small"
		}
		return model.NewEmbeddingOpenAI(string(cred.Value), embedModel, timeout), "OpenAI Embeddings (auto)"
	}

	// Auto-detect: check for Ollama running locally.
	ollamaBase := cfg.BaseURL
	if ollamaBase == "" {
		ollamaBase = "http://localhost:11434"
	}
	client := &http.Client{Timeout: 2 * time.Second}
	if resp, err := client.Get(ollamaBase + "/api/tags"); err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == 200 {
			// If the user didn't pick an embed model explicitly, probe the
			// installed Ollama models and match the first embedding-capable
			// one. Users commonly have "nomic-embed-text:v1.5" or
			// "bge-large:latest" installed but the old auto-detect asked
			// for a bare "nomic-embed-text" tag that Ollama rejects with 404.
			if embedModel == "" {
				if picked, ok := pickOllamaEmbedModel(resp); ok {
					embedModel = picked
				} else {
					embedModel = "nomic-embed-text"
				}
			}
			embedURL := strings.TrimRight(ollamaBase, "/") + "/api/embed"
			return model.NewEmbeddingOllamaWithURL(embedURL, embedModel, timeout), "Ollama Embeddings (auto: " + embedModel + ")"
		}
	}

	return nil, ""
}

// pickOllamaEmbedModel inspects the /api/tags response body and returns the
// first model name whose name looks like an embedding model. Preference
// order: exact "nomic-embed-text*" > any "*embed*" > any "*bge*".
func pickOllamaEmbedModel(resp *http.Response) (string, bool) {
	var payload struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", false
	}
	var nomic, embed, bge string
	for _, m := range payload.Models {
		n := strings.ToLower(m.Name)
		switch {
		case strings.HasPrefix(n, "nomic-embed-text") && nomic == "":
			nomic = m.Name
		case strings.Contains(n, "embed") && embed == "":
			embed = m.Name
		case strings.Contains(n, "bge") && bge == "":
			bge = m.Name
		}
	}
	if nomic != "" {
		return nomic, true
	}
	if embed != "" {
		return embed, true
	}
	if bge != "" {
		return bge, true
	}
	return "", false
}

// postRunProcessor saves conversation turns to session_transcripts (FTS5)
// and extracts entities from all messages for the knowledge graph.
type postRunProcessor struct {
	mem      *memory.Store
	entities *entity.Store
	synth    *skillsynth.Synthesizer // nil unless skill synthesis is enabled
}

func (p *postRunProcessor) AfterAgentRun(ctx context.Context, sessionID, userMsg, assistantMsg, runStatus string, toolOutputs []agent.ToolOutput) {
	// Use session-scoped turn numbering: query max existing turn for this session
	// to avoid reset-to-0 across multiple runs in the same session.
	turn := p.mem.NextTurnNumber(ctx, sessionID)

	// Save user message + extract entities.
	if userMsg != "" {
		if _, err := p.mem.SaveTranscript(ctx, sessionID, "user", userMsg, turn); err != nil {
			log.Printf("postrun: save user transcript: %v", err)
		}
		turn++
		p.extractAndSaveEntities(ctx, sessionID, userMsg)
	}

	// Save tool outputs + extract entities.
	for _, out := range toolOutputs {
		content := out.ToolName + ": " + out.Output
		if _, err := p.mem.SaveTranscript(ctx, sessionID, "tool", content, turn); err != nil {
			log.Printf("postrun: save tool transcript: %v", err)
		}
		turn++
		p.extractAndSaveEntities(ctx, sessionID, out.Output)
	}

	// Save assistant response + extract entities.
	if assistantMsg != "" {
		if _, err := p.mem.SaveTranscript(ctx, sessionID, "assistant", assistantMsg, turn); err != nil {
			log.Printf("postrun: save assistant transcript: %v", err)
		}
		p.extractAndSaveEntities(ctx, sessionID, assistantMsg)
	}

	// Skill synthesis: distill grounded multi-step successes into staged
	// proposals. Off the hot path — the drafting model call runs in its own
	// goroutine with its own deadline, and the result is only ever a pending
	// proposal awaiting human review.
	if p.synth != nil {
		info := skillsynth.RunInfo{SessionID: sessionID, UserMessage: userMsg, Status: runStatus, ToolOutputs: toolOutputs}
		if p.synth.ShouldSynthesize(info) {
			go func() {
				sctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				if id, err := p.synth.Synthesize(sctx, info); err != nil {
					log.Printf("skillsynth: %v", err)
				} else {
					log.Printf("skillsynth: staged proposal %d — review with `aibutler skills pending`", id)
				}
			}()
		}
	}
}

// extractAndSaveEntities runs entity extraction on text, persists the entities,
// and links co-occurring ones into the knowledge graph (via SaveExtracted).
func (p *postRunProcessor) extractAndSaveEntities(ctx context.Context, sessionID, text string) {
	extracted := entity.Extract(text)
	_, _, errs := p.entities.SaveExtracted(ctx, extracted, sessionID)
	for _, e := range errs {
		log.Printf("postrun: %s", e)
	}
}

// factoryRunner adapts *model.Factory to the a2a.TaskRunner interface.
// Each inbound A2A task gets a synthetic session ID so conversations are isolated.
// backfillAdapter adapts the memory package's batched backfiller to the
// reflection cycle's narrow interface.
type backfillAdapter struct {
	inner *memory.Backfiller
}

func (a *backfillAdapter) Run(ctx context.Context) (int, int, error) {
	res, err := a.inner.BackfillMissing(ctx)
	if err != nil {
		return 0, 0, err
	}
	return res.Embedded, res.Failed, nil
}

// swarm subtasks run inside a per-run memory bank: their captured thoughts,
// facts, transcripts, entities, and embeddings are isolated from the primary
// user's memory by default. Cross-bank access only happens through surfaces
// explicitly scoped to another bank.
// vscodeAgentRunner adapts *model.Factory to webchat.AgentRunner for the
// editor extension routes.
type vscodeAgentRunner struct {
	factory *model.Factory
}

func (r *vscodeAgentRunner) Run(ctx context.Context, sessionID, task, channel string) (string, error) {
	result, err := r.factory.Run(ctx, sessionID, task, channel)
	if err != nil {
		return "", err
	}
	return result.Output, nil
}

type factoryRunner struct {
	factory *model.Factory
}

func (r *factoryRunner) RunTask(ctx context.Context, task string) (string, error) {
	sessionID := fmt.Sprintf("a2a-%d", time.Now().UnixNano())
	// Isolate the subtask's memory: everything it captures, extracts, or
	// embeds lands in a worker bank instead of the primary user's memory.
	// The swarm workspace (run-scoped KV) remains the sanctioned channel
	// for cross-subtask coordination.
	ctx = bankpkg.With(ctx, "swarm")
	result, err := r.factory.Run(ctx, sessionID, task, "a2a")
	if err != nil {
		return "", err
	}
	return result.Output, nil
}

// registryAdapter adapts *a2aregistry.Registry to swarm.RegistryLookup.
type registryAdapter struct {
	reg *a2aregistry.Registry
}

func (r *registryAdapter) Discover(ctx context.Context, capability string) ([]swarm.RegistryEntry, error) {
	records, err := r.reg.Discover(ctx, capability)
	if err != nil {
		return nil, err
	}
	entries := make([]swarm.RegistryEntry, len(records))
	for i, rec := range records {
		entries[i] = swarm.RegistryEntry{Name: rec.Name, URL: rec.URL}
	}
	return entries, nil
}

// meshRegistryAdapter adapts *a2aregistry.Registry to agent.RegistryLookup.
type meshRegistryAdapter struct {
	reg *a2aregistry.Registry
}

func (r *meshRegistryAdapter) Discover(ctx context.Context, capability string) ([]agent.RegistryEntry, error) {
	records, err := r.reg.Discover(ctx, capability)
	if err != nil {
		return nil, err
	}
	entries := make([]agent.RegistryEntry, len(records))
	for i, rec := range records {
		entries[i] = agent.RegistryEntry{
			Name:         rec.Name,
			URL:          rec.URL,
			Capabilities: rec.Capabilities,
		}
	}
	return entries, nil
}

// compositeA2AClient wraps an A2A client with subprocess bridge fallback.
// When A2A delegation fails, it attempts to find a subprocess bridge that
// matches the peer URL or name and executes the task via that bridge.
type compositeA2AClient struct {
	a2a     agent.A2AClient
	bridges map[string]*subprocpkg.Adapter
}

func (c *compositeA2AClient) Discover(ctx context.Context, url string) (interface{}, error) {
	return c.a2a.Discover(ctx, url)
}

func (c *compositeA2AClient) Delegate(ctx context.Context, peerURL, token, task string) (agent.A2ATaskResult, error) {
	// Try A2A first.
	result, err := c.a2a.Delegate(ctx, peerURL, token, task)
	if err == nil {
		return result, nil
	}

	// Fallback: try subprocess bridges by name (peerURL may contain the bridge name).
	for name, bridge := range c.bridges {
		if strings.Contains(peerURL, name) || name == peerURL {
			output, bErr := bridge.Execute(ctx, task)
			if bErr != nil {
				return nil, fmt.Errorf("subprocess bridge %s: %w", name, bErr)
			}
			return &subprocTaskResult{output: output}, nil
		}
	}

	return nil, err
}

func (c *compositeA2AClient) GetTaskStatus(ctx context.Context, peerURL, taskID string) (string, error) {
	return c.a2a.GetTaskStatus(ctx, peerURL, taskID)
}

// subprocTaskResult implements agent.A2ATaskResult for subprocess bridge output.
type subprocTaskResult struct {
	output string
}

func (r *subprocTaskResult) GetStatus() string { return "completed" }
func (r *subprocTaskResult) GetOutput() string { return r.output }
func (r *subprocTaskResult) GetError() string  { return "" }
func (r *subprocTaskResult) GetTaskID() string { return "subprocess" }

// mcpSwarmRunnerAdapter wraps *swarm.Orchestrator so it satisfies
// mcpserverv2.SwarmRunner (which takes ctx + goal, not ctx + runID + goal
// — the MCP tool doesn't expose runID and lets the orchestrator auto-
// generate one).
type mcpSwarmRunnerAdapter struct {
	orch *swarm.Orchestrator
}

func (a *mcpSwarmRunnerAdapter) Run(ctx context.Context, goal string) (string, error) {
	if a.orch == nil {
		return "", fmt.Errorf("swarm orchestrator not configured")
	}
	// Empty runID triggers auto-generation inside Run().
	return a.orch.Run(ctx, "", goal)
}

// echoHandler returns a handler that echoes messages back.
func echoHandler(app *App) channel.MessageHandler {
	return func(ctx context.Context, env channel.Envelope) error {
		log.Printf("message from %s/%s: %s", env.Channel, env.AccountID, env.Text)

		ch, ok := app.Channels.Get(env.Channel)
		if !ok {
			return nil
		}
		reply := channel.OutgoingMessage{
			Text: fmt.Sprintf("Echo: %s\n\n(AI provider not connected yet — run `aibutler setup` to add your API key)", env.Text),
		}
		return ch.Send(ctx, env.AccountID, reply)
	}
}

// resolveLocalModelAdapter builds the small local model adapter for the
// hybrid router (configurations.models.local, e.g. "qwen3:4b" on Ollama).
// Returns nil when the local endpoint isn't reachable — the router then
// simply never routes locally, and the boot output says so once.
func resolveLocalModelAdapter(app *App, localName string) agent.ModelAdapter {
	cfg := app.Config
	// Fast-intent budget: local must be FAST in steady state (1-2s), but
	// the FIRST call may include a cold model load (Ollama loads the
	// weights into RAM, ~10-15s for a 4-12B model). 30s covers the load;
	// warm calls still complete in ~1-2s.
	timeout := 30 * time.Second
	if cfg.Options.Models.RequestTimeout > 0 {
		timeout = cfg.Options.Models.RequestTimeout
	}
	retries := 0 // no retries on the fast path — fall through to primary instead

	baseURL := model.DefaultOllamaURL
	if u := cfg.Configurations.Models.LocalBaseURL; u != "" {
		baseURL = u
		if !strings.Contains(baseURL, "/chat/completions") {
			baseURL = strings.TrimRight(baseURL, "/") + "/v1/chat/completions"
		}
	}

	// Health probe: a 2s check that Ollama (or the local endpoint) is
	// actually up before wiring the router — avoids a failed local call
	// on every device command when no local server exists.
	probeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	probe := strings.TrimSuffix(strings.Replace(baseURL, "/v1/chat/completions", "", 1), "/")
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, probe+"/api/tags", nil)
	if err != nil {
		return nil
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("hybrid router: local model %q unreachable (%v) — fast-intent routing disabled this run", localName, err)
		return nil
	}
	resp.Body.Close()

	// Pre-warm: ask Ollama to load the model now so the first fast-intent
	// call doesn't pay the ~10-15s cold-load. Best-effort — if the model
	// isn't pulled yet this fails fast and routing stays enabled anyway
	// (the first real call will load it).
	go func() {
		warmCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		warm := model.NewOpenAICompat(baseURL, "", localName, 90*time.Second, 0)
		_, _ = warm.Complete(warmCtx, []agent.Message{
			{Role: "user", Content: "ok"},
		})
		log.Printf("hybrid router: local model %q pre-warmed", localName)
	}()

	adapter := model.NewOpenAICompat(baseURL, "", localName, timeout, retries)
	pooled, _ := model.NewPooledClient(model.DefaultPoolConfig(), timeout)
	adapter.SetHTTPClient(pooled)
	adapter.SetMaxTokens(cfg.Options.Models.MaxTokens)
	adapter.SetTemperature(cfg.Options.Models.Temperature)
	log.Printf("hybrid router: fast-intent routing enabled — %q on %s", localName, baseURL)
	return adapter
}

// deliverWebchatNotice sends text to open webchat tabs, or queues it durably
// when none are connected.
func deliverWebchatNotice(ctx context.Context, app *App, text string) error {
	queue := func() error {
		if app.Notifications == nil {
			return fmt.Errorf("webchat is offline and no notification store is available")
		}
		_, err := app.Notifications.Enqueue(ctx, "webchat", "", text)
		return err
	}
	ch, ok := app.Channels.Get("webchat")
	if !ok {
		return queue()
	}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if broadcaster, ok := ch.(interface {
		Broadcast(context.Context, channel.OutgoingMessage) error
	}); ok {
		if err := broadcaster.Broadcast(sendCtx, channel.OutgoingMessage{Text: text}); err != nil {
			return queue()
		}
		return nil
	}
	return queue()
}
