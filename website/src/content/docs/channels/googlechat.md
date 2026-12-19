---
title: Google Chat
description: Deploy AI Butler as a Google Chat bot via the Chat API with Cards v2 rich responses. Beta — help us validate it.
---

:::caution[v0.1 status — beta]
The Google Chat adapter is **code-complete and unit-tested** but not yet validated end-to-end against real Google Workspace tenants. If you deploy it and hit issues, [file an issue](https://github.com/LumabyteCo/aibutler/issues) — real-world test reports are the fastest path from `beta` to `ready`.
:::

## What You Get

- Direct messages and space mentions
- Cards v2 rich responses (buttons, sections, decorated text)
- Works in Google Workspace tenants (not consumer Gmail)
- Inherits Workspace authentication and admin controls

## 1. Create a Google Cloud project

1. Go to the [Google Cloud Console](https://console.cloud.google.com/)
2. Create a new project (or select an existing one)
3. Enable the **Google Chat API**:
   - **APIs & Services → Library** → search for "Google Chat API" → **Enable**

## 2. Create a service account

1. **IAM & Admin → Service Accounts → Create Service Account**
2. Name: `aibutler-chat` (or any label)
3. Skip the optional role grants
4. After creation, click the account → **Keys → Add Key → JSON**
5. Save the downloaded key file securely

## 3. Configure the Chat bot

1. In the Cloud Console, go to **Google Chat API → Configuration**
2. Fill in:
   - **Application name**: `AI Butler`
   - **Avatar URL**: optional icon
   - **Description**: one-line bot description
   - **Functionality**: check both `Receive 1:1 messages` and `Join spaces and group conversations`
   - **Connection settings → App URL**: `https://your-host/webhook/googlechat`
3. Under **Permissions**, choose who can install the bot (your whole domain, a specific OU, or individuals)
4. Save

## 4. Store Credentials

```bash
# Store the service account JSON in the vault
aibutler vault set googlechat_service_account_json "$(cat path/to/key.json)"
```

## 5. Enable the Channel

```yaml
configurations:
  channels:
    active:
      - googlechat
```

## 6. Install and Restart

```bash
aibutler run
```

Then add the bot to a Google Chat space from the Workspace admin console or the **+ New chat** menu in Google Chat.

## Features

| Feature | Supported |
|---|---|
| 1:1 DMs | Yes |
| Group spaces | Yes (@mentions required) |
| Cards v2 rich replies | Yes |
| File attachments | Yes (download only) |
| Voice messages | No |
| Streaming replies | No (Google Chat is edit-based) |
| SSO | Inherited from Workspace |

## Troubleshooting

**Bot doesn't appear in the spaces menu.** Your Workspace admin may need to approve the bot in the admin console (**Apps → Google Workspace Marketplace apps**).

**HTTP 401 Unauthorized.** The service account JSON is wrong or expired. Regenerate the key and re-store it in the vault.

**Messages received but no reply.** Google Chat requires the bot's app URL to respond within 30 seconds. If your model is slow, consider switching to a faster model for Google Chat or enable response streaming (v0.2).

## Related

- [Channel Overview](/channels/overview/)
- [Google Chat API docs](https://developers.google.com/chat)
