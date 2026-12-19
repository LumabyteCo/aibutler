---
title: Subprocess Bridges
description: Wrap external CLI tools as first-class AI Butler tools — no MCP, no A2A, just exec.
---

Subprocess bridges let AI Butler drive external command-line tools — ffmpeg, imagemagick, pandoc, yt-dlp, or any shell script — as if they were native tools. Use bridges when the tool has no MCP server and no A2A endpoint, and you want the agent to be able to call it directly.

For persistent tool servers, prefer [MCP](/ecosystem/mcp/). For full-agent delegation, prefer [A2A](/ecosystem/a2a/).

## Declaring a Bridge

Bridges live in `config.yaml` under `configurations.bridges.bridges` (keyed by name):

```yaml
configurations:
  bridges:
    bridges:
      ffmpeg-convert:
        command: "ffmpeg"
        args: ["-i", "{{input}}", "{{output}}", "-y"]
        timeout: 60s
        capabilities:
          - shell.execute

      pandoc:
        command: "pandoc"
        args: ["-f", "markdown", "-t", "html", "{task}"]
        timeout: 600s
        capabilities:
          - shell.execute
          - file.write
```

After restart, the agent sees `bridges.ffmpeg-convert` and `bridges.pandoc` in its tool registry and can call them through the normal tool-use pipeline.

## Fields

| Field | Meaning |
|---|---|
| `command` | Executable path or name on `$PATH` |
| `args` | Arguments list. Supports `{{name}}` templates for parameters the agent fills in. |
| `timeout` | Max runtime before the process is killed (Go duration format: `60s`, `5m`, etc.) |
| `capabilities` | Capabilities the bridge needs. The agent must have these granted to call it. |

## Templates

`{{name}}` placeholders in `args` are filled from the tool-call arguments the agent passes. The agent is told what placeholders exist via the bridge description, so it can fill them in correctly.

## Sandbox Integration

Bridges inherit the same sandbox as `shell.exec` — see `configurations.sandbox` for workspace-only and allow-list modes. A bridge cannot do anything `shell.exec` can't do; it just has a nicer name and a fixed template.

## Why Not Just Use `shell.exec`?

Three reasons to wrap a shell command as a bridge:

1. **Discoverability** — the agent sees a named tool with a description instead of having to know about the CLI
2. **Capability gating** — you can restrict `shell.exec` to certain commands and still allow bridges
3. **Template safety** — bridge args are built from structured parameters, not string concatenation, so the agent can't smuggle arbitrary flags

## Example: Wrap ImageMagick

```yaml
configurations:
  bridges:
    bridges:
      image-resize:
        command: "convert"
        args: ["{{input}}", "-resize", "{{size}}", "{{output}}"]
        timeout: 30s
        capabilities:
          - shell.execute
```

Now the agent can say "resize this image to 800x600" and it'll call `bridges.image-resize` with `input`, `size`, and `output` parameters.

## Related

- [A2A Protocol](/ecosystem/a2a/) — agent-level delegation over HTTP
- [MCP Server](/ecosystem/mcp/) — persistent tool servers over stdio or HTTP
- [Plugins](/features/plugins/) — in-process WASM extensions, no subprocess overhead
