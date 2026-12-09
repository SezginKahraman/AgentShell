---
type: Design
doc_kind: explanation
title: Agents, work items and the item timeline
description: How AgentShell learns which coding-agent conversation works on which work item, and tells each item's story as a timeline.
tags: [agents, work-items, timeline, hooks]
---

# Agents, work items and the item timeline

The user runs many Claude Code conversations at once, plus Cursor and Paperclip agents, each on a different Jira item. Today the only way to know who does what is to ask every conversation and to rewrite a Mermaid board in NoteDiscovery by hand (`~/projects/.claude/skills/work-tracking/SKILL.md`). AgentShell already sees every command an agent runs, but only as "Claude Code": it does not know which conversation, and it does not see the calls agents make to other MCP servers (Jenkins, Jira, GitLab, Playwright).

## Intent

Open a work item and read its story without anyone writing it: the item was in Development, conversation "HOT-38017 yatak tipi" brought up the Booking stack locally, ran unit tests and Playwright, opened MR !7840, the pipeline failed on sonarqube and was fixed, the same conversation deployed to stage through Jenkins, Jira moved the item to Testing. Across items, see which conversations are working, which are waiting for the user, and which items have gone quiet.

This is the "Work" group of the final sidebar agreed on 2026-12-09:

```
WORK          Home · Work items · Agents
ENVIRONMENT   Runs · Stacks · Services · Tasks · Tests · HTTP · Ports
MARKETPLACE   Apps · MCP servers
```

## Goals

1. Every agent conversation is a first-class record: its real title (the one in the Claude Code session list), short id, client, folder, git branch and worktree, subagents, and a live state.
2. Every tool call a conversation makes, including other MCP servers, becomes an event. Important events are milestones; the rest is summarized activity.
3. Conversations and events are linked to work items (Jira keys) automatically, with an explicit override.
4. Each work item has a timeline page in the agreed design (below), and a Work items board lists all items by phase.
5. Agents can read the same data over MCP, so a conversation can see what other conversations did on its item.

## Non-goals (v1)

- Cursor, Codex and Paperclip agents. The ingest endpoint is client-neutral, but only Claude Code hooks are installed in v1.
- Domain rules such as "the item changed a migration but has no SQL Request". The "waiting for you" signals in v1 are generic (below).
- Editing notes. The markdown notes in `~/notes/takip` stay the place for decisions; AgentShell only links to them and shows their open sections read-only.
- The Home page redesign, the Runs page merge and the sidebar regrouping. They are a separate, small UI change after this one.
- Marketplace (Apps, MCP servers).
- Reading conversation content. Only title lines of the transcript are read.

## Anti-goals

- Anything that slows or breaks a conversation when AgentShell is down or slow.
- Secrets or customer data stored in the event log.
- A second source of truth for decisions and context that competes with the markdown notes.

## Approaches considered

How AgentShell learns what each conversation does:

- **A. Claude Code hooks (chosen by the user).** A user-level hook posts every session and tool event to AgentShell. It sees all tools, including other MCP servers, Bash and edits, without changing how those servers are installed.
- **B. MCP gateway.** AgentShell proxies the other MCP servers. It sees only calls routed through it and misses Bash, edits and servers installed directly. It comes later as the Marketplace "MCP servers" shelf and adds control, not visibility.
- **C. Reading transcripts.** Richest, but it means reading whole conversations, and the file format is internal. Used only for the AI-generated title, which hooks do not send.

How Jira and GitLab state reaches the board (builder decision, see Phase 3):

- **Observed:** statuses seen in agents' own Jira and GitLab tool responses. Free, but transitions made by people or automation (Jirauto) are missed when no conversation looks.
- **Built-in read-only connectors (chosen):** Jira and GitLab REST with a token the user enters in Settings. Both APIs are generic, not Enuygun-specific.
- **AgentShell as a client of the user's MCP servers (`weg-jira`):** reuses existing auth, but couples AgentShell to each server's custom output. Revisit with the Marketplace.

## Facts this design relies on

From the Claude Code hooks reference (https://code.claude.com/docs/en/hooks.md):

- Every hook input has `session_id`, `transcript_path`, `cwd`, `hook_event_name`, optional `prompt_id`, and `agent_id` plus `agent_type` when the call happens inside a subagent.
- `PostToolUse` adds `tool_name`, `tool_input`, `tool_response`, `tool_use_id`, optional `duration_ms`, and `mcp_server` for MCP tools (`mcp__<server>__<tool>`, plugins `mcp__plugin_<plugin>_<server>__<tool>`). `PostToolUseFailure` has `error` instead of a response.
- `SessionStart` has `source` (startup, resume, clear, compact, fork), `model`, and `session_title` when the user set a custom title. `UserPromptSubmit` also carries `session_title`. AI-generated titles are not sent.
- `Notification` has `notification_type` (permission_prompt, idle_prompt, ...). `Stop` fires when a turn ends. `SubagentStart` and `SubagentStop` carry `agent_id` and `agent_type`. `SessionEnd` has `reason`.
- An `http` hook POSTs the input JSON. Connection errors, timeouts and non-2xx responses are non-blocking (fail open). `~/.claude/settings.json` hooks apply to all projects and to the VS Code extension.

Observed on this machine:

- Transcripts `~/.claude/projects/<dir>/<session_id>.jsonl` contain lines `{"type":"custom-title","customTitle":...}` and `{"type":"ai-title","aiTitle":...}`, rewritten over time, plus `pr-link` lines. The last value wins.
- Each conversation is its own `claude` process, and the AgentShell MCP bridge is its child.

## Model

New tables. All timestamps UTC.

**`agent_sessions`**

- `id` (the client's session id), `client` (`claude-code`), `title`, `title_source` (`custom`, `ai`, `none`)
- `cwd`, `repo_root`, `branch`, `worktree` (true when `repo_root` is a linked worktree)
- `model`, `state`, `state_since`, `started_at`, `last_event_at`, `ended_at`, `end_reason`
- `transcript_path` (kept only to re-read titles)

State machine:

| State | Entered on |
|---|---|
| `working` | `UserPromptSubmit`, any tool event |
| `needs_approval` | `Notification` with `permission_prompt` or an `elicitation_*` type: the conversation is blocked on the user |
| `your_turn` | `Stop`, or `Notification` with `idle_prompt`: the turn is done and the next prompt is the user's |
| `ended` | `SessionEnd` |
| `stale` | no event for 30 minutes while `working` (computed, not stored) |
| `dormant` | no event for 24 hours in any state other than `ended` (computed). Covers windows closed without `SessionEnd`. |

Only `needs_approval` counts as "waiting for you" in badges. `your_turn` is shown as a state ("sırada sende · 2 sa") but does not raise the badge, otherwise every finished conversation would. (Builder decision.)

**`agent_subagents`**: `session_id`, `agent_id`, `agent_type`, `started_at`, `stopped_at`, `tool_count`.

**`agent_events`**

- `id`, `session_id`, `agent_id` (empty for the main thread), `at`, `hook_event`
- `tool_name`, `mcp_server`, `ok` (bool), `duration_ms`
- `kind`: a milestone kind or `activity`
- `summary`: one redacted line, at most 300 characters
- `refs`: JSON with extracted references (run ids, MR iid and project, build number, tag, test counts, screenshot paths, Jira keys)
- `work_item`: the linked key at the time of the event, may be empty

Raw `tool_input` and `tool_response` are never stored. The classifier reads them in memory and keeps only `summary` and `refs`.

**`work_items`**: `key`, `title`, `status`, `status_category` (todo, in_progress, done), `phase` (board group), `assignee`, `due`, `epic`, `priority`, `source` (`observed`, `jira`, `manual`), `synced_at`.

**`work_item_links`**: `session_id`, `key`, `source` (`explicit`, `branch`, `worktree`, `commit`, `mention`), `from`, `to`. A conversation can move between items; each link is a time range.

**`work_item_transitions`**: `key`, `at`, `from_status`, `to_status`, `actor`, `source` (`observed`, `jira`). Feeds the phase bar and the blue rows of the timeline.

**Retention.** Events older than 90 days are pruned; a setting changes it (`agent_event_retention_days`). Sessions, links and transitions are kept.

## Ingest

`POST /api/agent-events/claude-code` accepts one hook input. It:

1. upserts the session (cwd, model, title from `session_title`),
2. resolves git facts for a new or changed `cwd` (`git rev-parse --show-toplevel`, `--abbrev-ref HEAD`, `--git-common-dir`), cached per cwd for 60 s,
3. updates the state machine and subagents,
4. classifies tool events and stores one `agent_events` row,
5. resolves the work item link,
6. publishes an `agent` SSE event,
7. answers `204` within 50 ms; git and title work runs after the response.

Titles: `session_title` from the hook wins. Otherwise the last `ai-title` line of `transcript_path`, read from the end of the file only when the session is new or every 10 minutes while it is active. When nothing is found, the title is empty and the UI shows the short id and folder.

The endpoint listens on the existing loopback server only. A malformed body returns 400 and is logged; it never affects the conversation because hooks fail open.

**Linking AgentShell runs.** When the tool is an AgentShell MCP tool (`mcp__agentshell__run`, `start_command`, `start_stack`, ...), the run ids in `tool_response` are written to a new `runs.agent_session_id` column. The Runs page and the timeline then show the conversation that started each run, not just "Claude Code".

## Classifier

A table of rules in code, matched in order on `tool_name` and, for Bash and AgentShell `run`, on the command line. Each rule yields a `kind`, a summary template and refs. Anything unmatched is `activity`.

| Kind | Matches | Summary example |
|---|---|---|
| `env_up` | `start_stack`, `start_command` of a service, ready | Lokal ortamı kaldırdı: Booking / Funnel hazır |
| `test_run` | `go test`, `npm test`, `vitest`, `phpunit`, `pytest`, `playwright test`, `run_check(s)` | Unit testler ✓ · go test 412 |
| `browser_test` | `mcp__plugin_playwright_*` and `mcp__*chrome-devtools*` calls, grouped per 10-minute burst | Tarayıcıda test: 14 adım · 3 ekran görüntüsü |
| `commit` | `git commit` | Commit: HOT-38017 ... |
| `push` | `git push` | Push: feature/HOT-38017 |
| `mr` | GitLab or GitHub MR/PR create, merge, `pr-link` | MR açtı: hotel !7840 |
| `pipeline` | CI status reads that report failed or passed | Pipeline sonarqube'da düştü |
| `tag` | `git tag` + push of a tag | Stage tag v16.3.42-stage |
| `deploy` | `mcp__jenkins__triggerBuild`, Jenkins build results | Stage'e deploy etti: #1288 ✓ |
| `jira_transition` | Jira transition tools | Jira: Development → Code Review |
| `jira_read` | Jira issue reads: updates `work_items` as `observed` | (activity, not shown alone) |

Test results come from the exit code and, where cheap, from counts in the output. Screenshot paths from browser tools go into `refs` and appear as thumbnails served through a read-only file endpoint limited to the paths recorded in `refs`.

**Activity.** Consecutive `activity` events of one conversation collapse into one timeline row: "126 okuma ve düzenleme · 1 sa 40 dk", expandable.

**Redaction.** Summaries pass through the library secret keys (as HTTP history does) and a pattern filter for tokens, passwords, `Authorization` headers and long base64 strings. Bash summaries keep the command name and the first arguments, never environment assignments.

## Work item linking

**Repos a conversation touches.** Most conversations here start in `~/projects`, which is not a repo, and one conversation often works in several repos. The hook `cwd` is therefore only one input. The repo and branch are also derived from each tool call: `file_path` of Read, Edit and Write; the `cwd` argument of AgentShell `run`, `start_command` and `save_command`; `git -C <dir>` and a leading `cd <dir>` in Bash. Each resolved repo is added to the session's `agent_session_repos` (`session_id`, `repo_root`, `branch`, `worktree`, `last_seen_at`). The git cache is per repo root, not per cwd. The Agents page shows the most recent repo and branch and lists the others on hover. (Builder decision.)

Keys match `[A-Z][A-Z0-9]+-\d+` (setting `work_item_key_pattern`). Precedence, highest first:

1. **explicit**: linked from the dashboard ("Maddeye bağla") or by the agent with MCP `link_work_item`. Stays until changed.
2. **branch**: the key in the branch of the repo the conversation touched last.
3. **worktree**: the key in that repo's worktree folder name.
4. **commit**: the key in the conversation's latest commit message.
5. **mention**: the key the conversation read or transitioned in Jira most in the last hour. Weak; shown with a "tahmini" mark.

A conversation with no key is listed under "Maddesiz chat'ler" on the board.

**Roll-up to the parent.** Branches and commits carry the BE task key, while many board items are epics. When a linked key's parent (epic, or parent of a sub-task) is on the board, the conversation and its events appear on the parent's page and board row, with the child key shown next to the conversation. Parent keys come from observed Jira reads in Phase 2 and from the connector in Phase 3. (Builder decision.)

**Explicit links reach back.** When a conversation is linked explicitly, its earlier events that had no item are re-attributed to that item: `agent_events.work_item` is updated for that session where it is empty. Events already attributed to another item keep it. The timeline reads the `work_item` column only. (Builder decision.)

**Scope.** Agents and work items are global. The workspace selector filters them by mapping each session's repo roots to project `root_path`s; a session that touched no project root shows under All Workspaces only. (Builder decision.)

## Phases

**Phase 1: Agents.** Hook ingest, sessions, subagents, events, classifier, run linking, hook installer, Agents page. The board does not exist yet; events already carry `work_item` from branch and worktree.

**Phase 2: Work items and timeline.** `work_items`, links, transitions (observed only), the item page and the board, MCP tools. Item status comes from what agents observed plus manual edits.

**Phase 3: Connectors and notes.** Read-only Jira and GitLab connectors in Settings (base URL, token as a secret, never shown again). For every item on the board they fetch status, assignee, due, epic and the changelog every 5 minutes, and MR state and pipelines for MRs seen in events. Transitions by people and automation appear on the timeline. The item page shows the open sections ("Açık konular", "Fark", "Sıradaki") of `~/notes/takip/maddeler/<KEY> *.md` read-only with a link to NoteDiscovery (setting `work_notes_dir`).

Each phase ships on its own and is useful alone.

## Surfaces

**HTTP API**

- `POST /api/agent-events/claude-code`
- `GET /api/agents`, `GET /api/agents/{id}`, `GET /api/agents/{id}/events?cursor=`
- `GET /api/work-items`, `GET /api/work-items/{key}`, `GET /api/work-items/{key}/timeline?cursor=`
- `PUT /api/agents/{id}/work-item {key}` (explicit link), `PUT /api/work-items/{key}` (manual fields)
- `GET /api/integrations/claude-code`, `POST .../install`, `POST .../uninstall`

**MCP** (for agents)

- `list_agents`: who works on what now.
- `list_work_items`, `get_work_item(key)`: status, linked conversations, last milestones.
- `get_work_item_timeline(key, limit)`: milestones only.
- `link_work_item(key)`: links the calling conversation. The bridge does not know its session id, so the call is matched through the `PostToolUse` event of this same call, which carries `session_id` and `tool_input.key`.

**Dashboard**

- **Agents page.** One row per conversation: color dot, title, client, short id, folder and branch, state, last activity, linked item; subagents nested. Filters: active, waiting for you, ended.
- **Work items board.** Agreed mockup `sidebar.html`: groups Bloklu, Geliştirme · Code Review, Testing, UAT · Canlıda, Maddesiz chat'ler. Each row: key and title, last milestone, phase bar, conversation dots with state, "waiting for you" text. The sidebar badge counts items waiting for the user.
- **Item page.** Agreed mockup `timeline-v4.html`: header with Jira status, assignee and due; phase bar with time in each phase; one row per conversation (title, client, short id, branch, state); the timeline grouped by day, newest first. A conversation's rows have its color bar and show its title only when the speaker changes. Jira and GitLab transitions are blue with a dotted bar. Clicking a conversation filters the timeline to it.
- **Settings › Claude Code.** Hook status (installed, events received in the last hour), Install and Uninstall.

"Waiting for you" in v1: a linked conversation in `needs_approval`; a failed `deploy` or `test_run` that is the item's latest milestone of its kind; a blocked item (below); an open item whose conversations have all been `dormant` for 2 days. The mockups' domain texts ("SQL Request açılmadı", "Done'u PM çekecek") are illustration only; v1 shows the generic reason.

**Which items are on the board (user decision, 2026-12-09).**

- Every note in `work_notes_dir/maddeler` (today `~/notes/takip/maddeler`, the items of the user's Takip Panosu) is an item, keyed by the key at the start of its file name. Moving a note to `arsiv` removes the item.
- Every key a conversation is linked to (after roll-up) is an item while the conversation is not `dormant`, or until the user hides it.
- Phase 3 adds a Jira query, by default "assigned to me and not Done" (setting `work_item_jql`).
- Done items are not dropped: they move to a collapsed "Tamamlananlar" group at the bottom of the board and stay there for 30 days.

**Phases and blocked.** Board groups come from a status-to-phase map in Settings (`work_item_phase_map`), seeded with the HOT workflow names seen in the notes and Jira: Development and In Progress map to Geliştirme; Code Review to Code Review; Testing to Testing; UAT, Ready for Deployment, Control and W4D to UAT; Done and Closed to Canlı. Unknown names fall back to the status category. An item is blocked when it is flagged in Jira or has an open "is blocked by" link (Phase 3), or when the user marks it; the reason shown is the blocking issue's key and summary, or the user's text. Moving an item to "Canlıda" when it is live but not Done needs a production deploy signal and is out of scope for v1. (Builder decision; names to be checked against the Jira workflow during Phase 3.)

**Observed Jira data (Phase 2).** Only two things are parsed from agents' Jira tool calls: the target status in transition tool inputs, and `key`, `summary`, `status`, `parent` from issue reads when those fields are present as JSON. Fixtures are recorded from the `weg-jira` server on this machine. Anything else waits for the Phase 3 connector. (Builder decision.)

## Hook installer

Install merges one entry per event into `~/.claude/settings.json` and never rewrites other keys:

```json
{"type": "http", "url": "http://127.0.0.1:4242/api/agent-events/claude-code", "timeout": 2}
```

for `SessionStart`, `UserPromptSubmit`, `PostToolUse`, `PostToolUseFailure`, `Notification`, `Stop`, `SubagentStart`, `SubagentStop` and `SessionEnd`, with no matcher. Before writing, the installer saves `settings.json.agentshell-backup-<timestamp>` and shows the diff in the dashboard; the user confirms. Uninstall removes exactly the entries whose URL is AgentShell's. Agents can read the hook status over MCP but cannot install or uninstall.

The port comes from the runtime config. If it changes, Settings shows the hook as outdated with a reinstall button.

## Errors

| Situation | Behavior |
|---|---|
| AgentShell down | Hooks fail open; the conversation is not slowed beyond a refused connection. Events of that period are lost; the session resumes on the next event. |
| Event for an unknown session | Session created from that event. |
| Transcript missing or unreadable | Title stays empty; UI shows short id and folder. |
| Transcript format changed | Same as missing; logged once per session. |
| `cwd` is not a git repo | No branch, worktree or commit linking; explicit links still work. |
| Disk critical | Ingest drops activity events and keeps milestones and state changes. |
| Event burst (hundreds per minute) | One insert per event, batched in one transaction every 200 ms. |

## Verification

- Go tests with recorded hook payloads (fixtures from this machine, redacted): session lifecycle, subagents, each classifier rule, redaction, linking precedence, run linking, retention.
- Installer tests on a temporary `HOME`: merge, idempotent reinstall, uninstall, backup.
- Playwright on the demo data: Agents page, board groups, item page filtering by conversation.
- Live: install the hook, run two conversations on different items, bring up a stack, run tests and a Playwright session, open an MR on a scratch branch, and compare the timeline with what happened.

## Left to the builder

- Exact summary wording per kind, within the examples above.
- Color assignment for conversations (stable per session id).
- Batching and indexing details of the event store.
- Whether `browser_test` grouping uses 10 minutes or tool-call gaps.
