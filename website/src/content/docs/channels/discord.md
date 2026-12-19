---
title: Discord
description: Run AI Butler as a Discord bot with mentions, DMs, and voice transcription. Beta — help us validate it.
---

:::caution[v0.1 status — beta]
The Discord adapter is **code-complete and unit-tested** but not yet validated end-to-end against active guilds with heavy message volume. If you add it to a real Discord server and hit issues, [file an issue](https://github.com/LumabyteCo/aibutler/issues) — real-world test reports are the fastest path from `beta` to `ready`.
:::

Discord integration uses the Bot API with a Gateway WebSocket connection — no public URL required.

## What You Get

- DMs and guild (server) channel messages
- Streaming responses via message edits
- File attachments (images, audio, documents)
- Voice message transcription
- Reply threading

## 1. Create the Bot

1. Open the [Discord Developer Portal](https://discord.com/developers/applications) and click **New Application**
2. Name it (e.g. "AI Butler")
3. Go to **Bot** in the sidebar → **Add Bot**
4. Under **Privileged Gateway Intents**, enable:
   - **Message Content Intent**
   - **Server Members Intent** (optional, for user lookups)
5. Copy the **Bot Token** — keep it secret

## 2. Invite the Bot to a Server

In **OAuth2** → **URL Generator**, select the scopes:

- `bot`
- `applications.commands` (optional, for slash commands later)

Bot permissions needed:

- Read Messages / View Channels
- Send Messages
- Send Messages in Threads
- Attach Files
- Read Message History
- Add Reactions

Copy the generated URL and open it in your browser to invite the bot to a server you own.

## 3. Store the Token

```bash
aibutler vault set discord_bot_token YOUR_BOT_TOKEN
```

## 4. Enable the Channel

```yaml
configurations:
  channels:
    active:
      - discord
```

## 5. Restart

```bash
aibutler run
```

Look for `channel: discord adapter registered` in the logs. The bot should show as online in your server.

## Features

| Feature | Supported |
|---------|-----------|
| Direct messages | Yes |
| Guild channels | Yes |
| Mentions (`@aibutler`) | Yes |
| File attachments | Yes |
| Voice messages | Yes (transcribed via STT) |
| Streaming replies | Yes (message edits) |
| Thread replies | Yes |
| Reactions | Read-only |
| Slash commands | Not yet |

## Troubleshooting

**Bot appears offline.** Check that `discord_bot_token` is set correctly. The bot connects via Gateway WebSocket on startup — firewall rules blocking outbound WebSocket traffic will prevent this.

**Bot sees messages but doesn't respond.** You likely haven't enabled **Message Content Intent** in the Developer Portal → Bot settings. Without it, Discord sends empty message content.

**Token leaked by accident?** Regenerate it immediately in the Developer Portal. Discord auto-invalidates tokens that appear in public GitHub commits.
