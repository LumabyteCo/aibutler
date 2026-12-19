---
title: Integrate an MCP Server
description: End-to-end walkthrough adding clarifyprompt-mcp v1.18 to AI Butler — install, configure, drive its 24 tools (including the Context Engine, task profiles, packs, memory and tracing) from a real chat. Screenshots captured on v1.2; workflow updated for v1.18.
---

This guide walks through wiring an external [Model Context
Protocol](https://modelcontextprotocol.io/) server into AI Butler — what
to put in your config, what the boot log looks like, and how to drive
the new tools naturally from chat. We use
[clarifyprompt-mcp v1.18](https://github.com/LumabyteCo/clarifyprompt-mcp)
as the worked example because it's a real prompt-optimization server
with a meaty surface (24 tools including a Context Engine, 8 task
profiles, knowledge packs, persistent memory, and local tracing) —
exactly the kind of ecosystem integration that shows what the AI Butler
hub is for.

:::note[Screenshots]
The screenshots below were captured on clarifyprompt-mcp **v1.2** (11
tools). The workflow is unchanged; counts and tool lists in the prose
reflect **v1.18** (24 tools), and the agent's tool prefix is now
`mcp.clarifyprompt.*`. `attack_premise` (25th tool) is in the
unreleased Phase 5 changes.
:::

By the end you'll have:

- A working MCP server registered in AI Butler's config
- All 24 of its tools merged into the agent's registry, prefixed with
  `mcp.clarifyprompt.`
- A verified end-to-end test driving the Context Engine, the optimizer,
  and the local tracer from natural language
- A reusable pattern for any other MCP server

**Total time:** about 5 minutes assuming you have
[Node.js](https://nodejs.org) installed and either a local Ollama
instance or any OpenAI-compatible LLM endpoint.

:::tip[Why MCP integration matters]
MCP is how AI Butler connects to the broader ecosystem. Every server
you add becomes part of the agent's capability set with no code
changes, no plugin marketplace, no restart loops. Drop a server into
the config, restart once, and the agent uses it like a native tool.
:::

## What's new since v1.2 (now v1.18)

This guide originally covered v1.2 (11 tools). ClarifyPrompt has since
shipped additive releases — no tool was removed or renamed — so the
same config keeps working and AI Butler discovers the new tools
automatically:

| | v1.2 | **v1.18** (+ Phase 5 unreleased) |
|---|---|---|
| Tool count | 11 | **24** (+ `attack_premise` = 25 in Phase 5) |
| Task profiles | None | **8** (`task` on optimize/ground/compose, `list_tasks`) |
| Platforms | 58+ | **63 across 7 categories**, currency-verified packs |
| Knowledge packs | None | `list_packs`, `load_knowledge_pack`, `unload_pack` |
| Critique / rewrite | None | `critique_prompt`, `ground_prompt`, `compose_prompt`, `clarify_with_user` |
| Memory | None | `memory_search`, `memory_remember`, `memory_forget`, `memory_list_facts` |
| MCP Apps panel | None | optional inline compose panel (hosts without it see the same text + structured output) |
| Resources / templates | None | categories, platform configs, packs, traces, memory facts (`clarifyprompt://…`) |
| Transports | stdio | stdio + **Streamable HTTP** (bearer auth, Host/Origin guard since 1.17) + A2A |
| Phase 5 (unreleased) | — | `attack_premise`, `stretch` flag, `judge_same_family` / `context_pressure` warnings, `verifiability` criterion, `assumptions-first` profile |

Tools that arrived after v1.2:

- **`list_tasks`** — the 8 task profiles (`vector-illustration`,
  `ocr-extraction`, `transcription`, `grounded-answer`,
  `retrieval-query-rewrite`, `agent-instructions`, `3d-asset`,
  `assumptions-first` (Phase 5))
- **`clarify_with_user`** — targeted clarifying questions; with
  `elicit: true` it can render an MCP elicitation form (AI Butler
  declines by default and the tool falls back to raw questions)
- **`compose_prompt`** — the full clarify → ground/optimize → critique
  pipeline in one call (can take minutes on local models — set
  `call_timeout: 5m`)
- **`critique_prompt`**, **`ground_prompt`**, **`attack_premise`** (Phase 5)
- **`memory_search` / `memory_remember` / `memory_forget` /
  `memory_list_facts`** and `explain_last_curation`
- **`list_packs` / `load_knowledge_pack` / `unload_pack`**

The original v1.2 additions — `inspect_context`, `list_traces`,
`get_trace`, `save_outcome` — are still here and still the quickest way
to see what the engine is thinking.

## Prerequisites

- AI Butler running locally (a build that includes the MCP client features described in [MCP compatibility](/ecosystem/mcp-compatibility/) — Streamable HTTP, resources, and `aibutler mcp watch`)
- [Node.js](https://nodejs.org) 18+ (clarifyprompt-mcp ships as an npm
  package)
- An OpenAI-compatible chat endpoint:
  - **Recommended:** [Ollama](https://ollama.com) running locally
    with any chat model (e.g. `qwen2.5:3b`, `qwen3-vl:8b`,
    `llama3.2:3b`) — fully local, zero cost
  - **Or:** OpenAI / Anthropic / any other API behind an
    OpenAI-compatible endpoint (set `LLM_API_KEY` in addition)

## Step 1 — Install clarifyprompt-mcp

Three options. Pick whichever fits your workflow:

```bash
# Option A — global npm install (fastest; installs 1.18.0 at the time of writing)
npm install -g clarifyprompt-mcp@latest
which clarifyprompt-mcp     # /usr/local/bin/clarifyprompt-mcp
```

```bash
# Option B — npx (no install; cached on first run)
# Just reference `npx -y clarifyprompt-mcp` directly in the AI Butler config.
```

```bash
# Option C — from source
git clone https://github.com/LumabyteCo/clarifyprompt-mcp.git
cd clarifyprompt-mcp
npm install && npm run build
# Reference dist/index.js with `node /path/to/clarifyprompt-mcp/dist/index.js` in the config.
```

The example below uses Option A.

## Step 2 — Add it to `~/.aibutler/config.yaml`

Edit your AI Butler config and add the server to
`configurations.mcp.servers`:

```yaml
configurations:
  mcp:
    servers:
      - name: clarifyprompt
        command: clarifyprompt-mcp
        call_timeout: 5m                         # compose_prompt can run minutes on local models
        repo: LumabyteCo/clarifyprompt-mcp       # daily upstream watch (optional)
        env:
          LLM_API_URL: "http://localhost:11434/v1"   # Ollama local
          LLM_MODEL: "llama3.2:3b"                   # any chat model you have

      # Add other MCP servers here — they all stack:
      # - name: filesystem
      #   command: npx
      #   args: ["-y", "@modelcontextprotocol/server-filesystem", "/tmp/example"]
```

### Field reference

| Field | Meaning |
|---|---|
| `name` | Unique identifier. AI Butler prefixes the server's tools with this name in the agent registry (e.g. `mcp.clarifyprompt.optimize_prompt`). |
| `command` | Executable to launch. Bare program name on `$PATH` (`clarifyprompt-mcp`, `npx`, `node`, `python`, `uvx`) or absolute path. |
| `args` | Optional CLI args passed to the executable. |
| `env` | Plain environment variables. Use this for non-secret config (URLs, model IDs, modes). |
| `vault_env` *(optional)* | Map of `vault_key → env_var_name`. AI Butler resolves the key from your vault and exposes the value as an env var. **Use this for API keys, never `env`.** |
| `transport` | `stdio` (default) or `http` (Streamable HTTP). |
| `url` | Endpoint for `transport: http`, e.g. `http://127.0.0.1:3000/mcp`. |
| `headers` / `vault_headers` | Static HTTP headers / `vault_key → header name` (value sent verbatim). |
| `bearer_token_key` | Vault key sent as `Authorization: Bearer <value>` (for ClarifyPrompt's `CLARIFYPROMPT_HTTP_TOKEN`). |
| `call_timeout` | Per-call timeout (Go duration). Raise it for `compose_prompt` on local models. |
| `repo` | GitHub `owner/name` for the daily upstream watch (`aibutler mcp watch`). |

### A note on secrets

Never paste an API key into `env`. For Anthropic / OpenAI / any
remote provider clarifyprompt should call:

```yaml
- name: clarifyprompt
  command: clarifyprompt-mcp
  env:
    LLM_API_URL: "https://api.openai.com/v1"
    LLM_MODEL: "gpt-4o-mini"
  vault_env:
    openai_api_key: LLM_API_KEY    # vault key → env var the subprocess sees
```

Set the vault key once with:

```bash
aibutler vault set openai_api_key sk-...
```

## Step 3 — Restart AI Butler

```bash
# Ctrl+C to stop, then:
aibutler start
```

Watch the boot log. You should see clarifyprompt connecting with
**24 tools** (v1.18; v1.2 in the screenshot) along with the overall MCP
server count:

![AI Butler boot log from v1.2: mcp: connected to clarifyprompt (11 tools), 1/1 servers connected, then the standard "Ready" line](/screenshots/mcp-integration/mcp-01-boot-log.png)

If you see `(0 tools)` or a connection error instead, check the
[troubleshooting](#troubleshooting) section at the bottom — most
issues are `node` not on `$PATH`, an unreachable LLM endpoint, or a
missing model.

## Step 4 — Verify the 24 tools are wired in

Open the web chat at [http://localhost:3377](http://localhost:3377) and
ask the agent to enumerate the new tool surface:

> **You:** Use the clarifyprompt MCP server and tell me: which specific
> MCP tools do you have available from the clarifyprompt server? Reply
> with a bulleted list of the exact tool names prefixed with
> `"mcp.clarifyprompt."` and a one-line description for each.

The agent walks its registry and returns the full set:

![v1.2 screenshot: agent enumerates the original 11 clarifyprompt tools (optimize_prompt, inspect_context, list_categories, list_platforms, list_modes, register_platform, update_platform, unregister_platform, list_traces, get_trace, save_outcome). v1.18 adds list_tasks, clarify_with_user, ground_prompt, critique_prompt, compose_prompt, memory tools, pack tools, explain_last_curation — and Phase 5 adds attack_premise.](/screenshots/mcp-integration/mcp-02-tool-listing.png)

Every tool the server exposes is callable by the agent under its
prefixed name (e.g. `mcp.clarifyprompt.optimize_prompt`).

## Step 5 — Drive the Context Engine end-to-end

This is where the Context Engine earns its keep. Before running an actual
optimization, you can **preview** what the engine would gather:

> **You:** Use the clarifyprompt `inspect_context` tool to PREVIEW the
> Context Bundle for this prompt — don't optimize it, just show me
> what context the engine would gather:
>
> - prompt: `"Write a TypeScript function that validates email addresses
>   and returns a typed result object"`
> - category: `"code"`
>
> Show me the full ContextBundle: detected workspace signals,
> target-model capabilities, resolved intent, and what grounding sources
> would be merged. Explain in plain language what the engine inferred
> and why.

The agent calls `mcp.clarifyprompt.inspect_context` and the engine returns a
full breakdown — analyzer output (category, intent, recommended mode,
confidence), session history, and the priority-ordered grounding stack
that *would* be merged into the system prompt:

![Context Engine inspection — analyzer output (Category=code, Intent=production-code, Recommended Mode=detailed, Confidence=Medium), session history (empty for first call), and the 7-source grounding stack: pinned instructions, project rules, active file, session few-shot, web search, workspace metadata, target-model hints, custom platform instructions, built-in syntax hints. Closing takeaway about the language mismatch the engine detected.](/screenshots/mcp-integration/mcp-04-inspect-context.png)

The interesting part: **you can see exactly what
the optimizer is reasoning about** before it spends tokens producing
the final answer. For debugging "why did it suggest THAT?",
`inspect_context` is the answer.

## Step 6 — Run the actual optimizer

Now run it for real with an image-generation prompt targeting Midjourney:

> **You:** Use the clarifyprompt `optimize_prompt` tool with these arguments:
> - `prompt`: `"a dragon flying over a castle at sunset"`
> - `category`: `"image"`
> - `platform`: `"midjourney"`
> - `mode`: `"detailed"`
>
> Show me the optimizedPrompt that comes back, plus the analysis section
> explaining the resolved intent and grounding sources used.

The agent calls the tool, the Context Engine runs through all five
passes, and you get back a full Midjourney-shaped prompt with the
analysis trail attached:

![optimize_prompt response — the Midjourney-shaped optimized prompt with --ar 16:9 and --v 6 parameters, plus the analysis section showing Resolved Intent="creative-media", Confidence, Mode Source, and the grounding sources that contributed (target-model hints, platform built-in instructions)](/screenshots/mcp-integration/mcp-05-optimize-image.png)

The agent didn't write the prompt itself — it routed your intent through
the optimizer, which routed through your local LLM via the
`LLM_API_URL` you set. Same loop works for any of the 63 supported
platforms (across 7 categories, plus custom registered platforms).

## Step 7 — Browse the categories and modes

Two read-only tools surface the platform/mode surface so users (or
the agent itself) can discover what's available:

> **You:** Call the clarifyprompt `list_categories` tool and then
> summarize the categories it returns in a clean bulleted list with
> category id and platform count. Then call `list_modes` and show me
> the available output modes.

![list_categories table (image, code, document, audio, video, chat, dev_assistant) with platform counts; list_modes output (concise, detailed, structured, step-by-step, bullet-points, technical, simple)](/screenshots/mcp-integration/mcp-03-list-categories.png)

Discoverability is part of the contract — your users don't need to
remember platform names; the agent can browse them on their behalf.

## Step 8 — See the local trace history

Every optimization writes a single JSONL line to
`~/.clarifyprompt/traces/YYYY-MM-DD.jsonl`. The `list_traces` tool
turns those into a queryable summary:

> **You:** Use the clarifyprompt `list_traces` tool to show me a
> summary of recent prompt-optimization traces from the local tracer.
> For each trace include: trace ID, intent classification, the input
> preview, target platform, and latency. Then explain in 2-3 lines
> what the local tracing feature gives me as a user (privacy,
> observability, replay).

![list_traces table — trace ID, intent, input preview, platform, latency for the optimizations we ran above. Below the table: a 3-point explanation of what tracing gives — privacy (local-only, never uploaded), observability (every optimization recorded with full bundle summary), replay (use trace ID + get_trace to re-fetch the full system prompt and output)](/screenshots/mcp-integration/mcp-06-list-traces.png)

For each trace you can fetch the full record (system prompt, output,
strategy, latency, grounding sources) with `get_trace`. And when a
user accepts, edits, or rejects a result, an IDE or agent can call
`save_outcome` — accepted results become few-shot examples for similar
future prompts in the same session.

This is the loop that makes ClarifyPrompt a context engine instead of a
one-shot rewriter: **the optimizer learns from outcomes, locally**,
without ever phoning home.

## What you can do with it now

Once clarifyprompt is wired up, the agent treats it like any native
capability. You don't have to remember tool names — just describe what
you want:

```
You:    Optimize this for Cursor: "refactor my auth code to use JWT"
Butler: <calls mcp.clarifyprompt.optimize_prompt with category=code,
         platform=cursor, mode=detailed>
        Here's the Cursor-optimized version: ...

You:    Show me what context you would have gathered before running
        that optimization.
Butler: <calls mcp.clarifyprompt.inspect_context with the same args>
        I would have detected: TypeScript project (from package.json),
        no workspace rules file, target model = Claude (high context),
        resolved intent = production-code...

You:    What did I optimize today?
Butler: <calls mcp.clarifyprompt.list_traces>
        12 optimizations today across 4 platforms — Midjourney (5),
        Cursor (4), DALL-E (2), Claude (1). Total latency: 47s.
```

The agent picks the right tool for each request. You only see chat.

## Why MCP is the right shape for this

A few things stand out about MCP integration done this way:

- **Zero AI Butler code** got written for mcp.clarifyprompt. The integration
  is pure config — drop in the server, restart, the agent has 24 new
  tools (25 with Phase 5).
- **The Context Engine runs locally.** No data leaves your machine
  except the LLM call you already make. Tracing is JSONL files in your
  home directory.
- **Same pattern, any server.** Tomorrow you can add a Filesystem MCP
  server, a GitHub MCP server, a Slack MCP server — same five-line
  config block, same tool-prefix discovery, same natural-language
  interface from chat.
- **You can swap it out.** Replace `clarifyprompt` with a different
  prompt-optimization MCP server and the agent's behavior updates
  instantly — same conversation, different backend.

This is the AI Butler ecosystem story in one demo: **integrate any MCP
server into the daily-driver chat surface in 5 minutes, with no code,
and get to use it through natural language because the agent already
knows how to dispatch tools by intent.**

## Alternative LLM models

The `clarifyprompt-mcp` server needs any OpenAI-compatible chat model.
Lightweight local options:

| Model | Size | Why use it |
|---|---|---|
| `qwen2.5:3b` | 1.9 GB | Fast, runs on any laptop |
| `qwen3-vl:8b` | 6.1 GB | Higher-quality rewrites |
| `llama3.2:3b` | 1.9 GB | Battle-tested baseline |

Or any cloud provider — set `LLM_API_URL` to their OpenAI-compatible
endpoint and `vault_env` to inject the API key:

```yaml
env:
  LLM_API_URL: "https://api.anthropic.com/v1"
  LLM_MODEL: "claude-haiku-4-5-20251001"
vault_env:
  anthropic_api_key: LLM_API_KEY
```

## Staying up to date with ClarifyPrompt

Add `repo: LumabyteCo/clarifyprompt-mcp` to the server entry (shown
above). AI Butler then:

- records a **baseline** on the first run (commit, connected server
  version, tool/resource counts, compatibility verdict);
- checks GitHub **daily** via the `mcp.upstream_watch` builtin, staying
  silent unless the commit or latest release changes;
- on change, refreshes and snapshots the live MCP surface, diffs tools,
  input properties, required fields, resources and templates, and
  notifies webchat (durable if no tab is open) with **COMPATIBLE** or
  **NEEDS ATTENTION**;
- flags when the connected `clarifyprompt-mcp` is older than the latest
  release — update it with `npm install -g clarifyprompt-mcp@latest` and
  restart.

Run the check any time:

```bash
aibutler mcp watch clarifyprompt
```

Prefer the HTTP deployment? ClarifyPrompt 1.11+ can serve MCP over
Streamable HTTP (bearer token required off-loopback since 1.17):

```yaml
- name: clarifyprompt
  transport: http
  url: http://127.0.0.1:3000/mcp
  bearer_token_key: clarifyprompt_http_token   # vault key → Authorization: Bearer <value>
  call_timeout: 5m
  repo: LumabyteCo/clarifyprompt-mcp
```

## Troubleshooting

**The agent says "I don't have access to a clarifyprompt tool."**
Check the boot log — if you see `(0 tools)` or a connection error next
to `clarifyprompt`, the server didn't start. Most common causes:

- `node` not on `$PATH` — install Node.js or use an absolute path
- `Cannot find module 'clarifyprompt-mcp'` — re-run `npm install -g`
- `ECONNREFUSED 127.0.0.1:11434` — start Ollama (`ollama serve`)
- `model "llama3.2:3b" not found` — `ollama pull llama3.2:3b` (or
  pick a model you already have via `ollama list`)
- Tool count `(0 tools)` — server started but didn't expose any tools.
  Run it standalone (`clarifyprompt-mcp`) to see its boot log.

**`optimize_prompt` returns an empty result.**
The local LLM didn't follow the expected output schema. Try a stronger
model — clarifyprompt 1.18 is more reliable on `qwen2.5:7b` or
`qwen3-vl:8b` than on tiny 3B models, especially for complex categories
like `code` or `document` and for `compose_prompt`.

**Where do traces actually live?**
`$CLARIFYPROMPT_HOME/traces/YYYY-MM-DD.jsonl`, defaulting to
`~/.clarifyprompt/traces/`. Each line is one optimization. Disable
tracing entirely with `CLARIFYPROMPT_TRACE=off` in the env block.

**How do I update?**
```bash
npm install -g clarifyprompt-mcp@latest
# Restart AI Butler so the new tool surface is picked up — or check first:
aibutler mcp watch clarifyprompt
```

## What this guide proved

You added an external MCP server. AI Butler picked up its 24 tools
without a code change. You drove the Context Engine, the optimizer,
and the local trace store — all from a chat panel — and the agent
routed each request to the right tool by intent.

That's the integration loop. The same five-line config block works
for any MCP server in the ecosystem.
