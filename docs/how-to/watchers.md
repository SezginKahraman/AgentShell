---
type: How-to
doc_kind: how-to
title: Run a read-only watcher
description: Ask a short-lived, read-only agent from a script and keep the script running with AgentShell.
tags: [agents, automation]
timestamp: 2026-12-30T12:00:00Z
---

# Run a read-only watcher

A watcher is a script that looks at something every few minutes. Each round asks a fresh agent, so there is no chat that grows until it has to be compacted.

## Ask one question

```bash
agentshell ask -schema result.json -model haiku -effort low < prompt.txt
```

The prompt comes from stdin and the JSON answer that matches the schema goes to stdout. The exit code is not zero when the agent fails or runs out of time.

| Flag | Default | Meaning |
|---|---|---|
| `-schema` | required | JSON schema file of the answer |
| `-model`, `-effort` | `haiku`, `low` | Model and thinking level |
| `-cwd` | current folder | Folder the agent starts in; its `CLAUDE.md` is read |
| `-timeout` | `5m` | Longest run |
| `-title` | `Nöbetçi` | Name of the process |
| `-light` | off | Leaves out plugins and local MCP servers and keeps the claude.ai connectors (Slack); about a third of the cost for a short look |
| `-private` | off | Also allows reading the user's own Slack conversations |

The agent can only read. Every tool call goes through the same gate as follow-up checks: files, `git` reads, Jira, logs and metrics are allowed; writing, sending and private services are refused. The conversation is not saved, so it does not show up in the agent list.

## Show it in the lounge

A watcher can write its state after each round. The lounge then lists it under **Nöbetçiler** at the right, one row per watcher: a problem or running work if there is any, otherwise what it found last today. Press the row to see all its findings. A watcher that stays silent for longer than `every_seconds` plus five minutes is shown as possibly stopped.

```http
PUT /api/watchers
{"name": "alerts", "title": "Alerts", "live": true, "every_seconds": 180, "looked_at": "2026-12-30T12:00:00Z",
 "working": ["Checking the 5xx alert"], "error": "",
 "notes": [{"at": "2026-12-30T11:50:00Z", "text": "5xx alert: real problem", "detail": "Two pods restarted.", "tone": "bad", "url": "https://example.com"}]}
```

`tone` is `bad`, `good`, `unsure` or empty. The newest note comes first and 15 notes are kept. The state lives in memory, so a watcher writes it again after AgentShell restarts. Only the dashboard gets the list; agents that read the lounge do not.

A watcher can also send its `steps`: `[{"id": "look", "title": "Reads the channel", "model": "haiku", "effort": "low", "open": false}]`. They appear on the **Akışlar** page, where the user picks the model of each one and adds steps after those with `"open": true`. `when` and `result` are short texts for both ends of its row there ("every 3 minutes", "a draft for your approval"). Read the choice with `GET /api/flows/NAME` before every call ([how-to](flows.md)).

## Post and draft under its own name

Set `AGENTSHELL_WATCHER` to the name of the watcher before calling `agentshell lounge …`. Its messages then carry its title (for example `Alerts_nöbetçisi`) instead of the name of a chat. A watcher has no chat to wake, so an answer to such a message goes to nobody.

A Slack card that the watcher opened with `lounge reply add` stays its own:

- **Düzelttir** goes to the watcher: `GET /api/lounge/wait?replies=1&session=watcher:NAME` returns the wanted changes. The watcher says that it waits for them with `"revises": true` in its state. Without it, or when the watcher has stopped, the request goes to the chat that waits with `lounge wait -replies`, as before. Approvals and refusals always go to that chat.
- `lounge reply status ID` tells the state of the card, and `lounge reply withdraw -waiting ID REASON` closes it only when the user has not decided yet.

`agentshell lounge post -news -item HOT-1 "text"` writes something that moves a piece of work, such as the answer to a question. It shows in the lounge and wakes the chat that waits with `lounge wait -replies`, once. Only a watcher can do this: chats cannot wake each other.

When a watcher's news is taken by the chat that waits for it, the news leaves the lounge and is kept under [Bakılanlar](lounge.md#put-finished-talks-away-bakılanlar). A watcher puts its other finished messages away with `agentshell lounge done ID...`.

## Keep it running

Save the script as a service launcher and add the tag `autostart`. AgentShell starts every service with this tag when the server starts. Tasks and launchers that ask for input are skipped, and one that is already running is not started twice.
