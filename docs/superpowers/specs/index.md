---
type: Index
doc_kind: reference
title: Design specs
description: Approved architecture explanations for AgentShell features.
tags: [docs, design]
timestamp: 2026-08-17T14:15:00Z
---

# Design specs

- [Stack prerequisites](2026-08-17-stack-prerequisites-design.md) — stack-to-stack start dependencies.
- [Stack environments](2026-08-21-stack-environments-design.md) — workspace named environments for stacks.
- [HTTP collections](2026-08-21-http-collections-design.md) — Postman-like request catalog bound to a stack.
- [UI workspace context](2026-08-21-ui-workspace-context-design.md) — Project as Slack-style dashboard context, independent of MCP root.
- [Ownership versus visibility](2026-09-16-workspace-visibility-design.md) — `project_id` owner vs `visible_in` shortcuts; focus workspaces cannot own launchers.
- [Environment secret keys](2026-08-31-environment-secret-keys-design.md) — Mark library keys secret so MCP and last_result show `***`.
- [HTTP response history](2026-12-08-http-history-design.md): last N responses per request, any two compared in the compare view.
- [Docker driver](2026-12-08-docker-driver-design.md): compose creates containers, AgentShell reads state, health and events from the Docker Engine API.
- [Agents, work items and timeline](2026-12-09-work-tracking-design.md): Claude Code hooks tell which conversation does what; work items get a timeline.
- [Worktree runs](2026-12-22-worktree-runs-design.md): start a saved launcher from another git worktree on its own ports, with shared infrastructure.
- [Lounge and sidebar](2026-12-22-lounge-design.md): a shared chat where every agent has a nickname, and a shorter sidebar.
- [Known errors](2026-12-22-known-errors-design.md): a failed run or command shows the recorded fix of an error that was solved before.
- [Waking idle agents and follow-ups](2026-12-23-wake-and-follow-ups-design.md): a named idle agent is woken; a work item can carry a time or condition for a read-only check.
- [Flows](2026-12-31-flows-design.md): the model of every watcher step can be changed, and agents build new flows over MCP.
- [Usage, search, cleanup, shared events](2026-12-31-usage-search-cleanup-design.md): what each chat and watcher uses, one search over chats and Meydan, deletion of old runs, one event stream for all tabs.
