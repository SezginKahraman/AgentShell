---
type: Design
doc_kind: explanation
title: Waking idle agents and follow-ups
description: A message to an idle agent wakes it; a work item can carry a time or a condition at which a read-only agent looks.
tags: [agents, lounge, work-items]
---

# Waking idle agents and follow-ups

## Intent

Two promises were lost: a message in Meydan to an agent that was idle, and "look at this tomorrow". On 2026-12-22, 14 of the 22 open items with a next step waited for a time, an event or another team, and nothing reminded anybody.

## Waking an idle agent

Approaches:

1. A waiter in every conversation (`lounge wait`). It has to be started again after every message; an agent that forgets it is deaf.
2. Writing to the message socket of the conversation. It is not a public interface and its key is private.
3. **A short `claude` call that uses `SendMessage` (chosen).** This is the way conversations reach each other. Tried on 2026-12-22: an idle conversation answered after four seconds.

Rules:

- Only a post of the user wakes, and only the agents it names. Agents cannot wake each other: two of them could run each other forever. A post without a name wakes nobody.
- `claude agents --json` says who is open and idle. A busy agent is left alone; it gets the post by itself. If it becomes idle without it, it is woken then. A closed conversation cannot be woken; the page says so. A conversation that was started from the dashboard is resumed.
- The bell carries a fixed text. The post itself arrives through the hook of the conversation, as before, with the note that it is not an approval.
- The call may use `SendMessage` and nothing else. Success is read from the tool result, and "delivered" from the hook, not from what the model says.
- The address comes from the session file and is used only when the file belongs to the same conversation.

## Follow-ups

A follow-up belongs to a work item: a question, and a time or a condition. The daemon looks every 20 seconds and runs one check at a time.

**The check is read-only.** It runs while nobody watches, so its rights are a closed list, in three layers:

1. A `PreToolUse` hook asks `agentshell followup guard` before every tool call. It allows known reads (`ReadOnlyTool`) and refuses everything else, also MCP tools it does not know. Shell commands are allowed only when they are one plain command from a short list.
2. The permission mode is `dontAsk`: if the hook cannot run, a call without permission is refused.
3. The deny rules of the user still apply; the hook cannot lift them.

Mail, calendar, drive, the browser and direct Slack messages are closed even for reading. So are hidden files and folders, except the knowledge folders under `.claude`; `grep` is left out because it walks into them.

**The daemon writes, not the agent.** The agent returns a result with a fixed schema. The daemon masks secrets, saves the result, updates the next step only when nobody changed it during the check, and writes the line in Meydan as "AgentShell". That name is reserved.

**Conditions share a check.** All open conditions are looked at by one agent at three fixed times. After 30 days without success the user is asked.

A check is a tracked conversation, so the user can read what it did. It receives no posts of the lounge.

Considered and left out: waking the conversation that set the follow-up. It has its own rights, which may include writing, and it may be closed at that time.

## Limits

- The allowed list judges tools by their names. A server that names a writing tool "get" would pass.
- A check costs usage. Meydan has a switch that stops them.
- The Mac has to be on.
