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

1. Every conversation the user chooses to track (`/agentshell:track`) is a first-class record: its real title (the one in the Claude Code session list), short id, client, folder, git branch and worktree, subagents, and a live state.
2. Every tool call a conversation makes, including other MCP servers, becomes an event. Important events are milestones; the rest is summarized activity.
3. Conversations and events are linked to work items (Jira keys) automatically, with an explicit override.
4. Each work item has a timeline page in the agreed design (below), and a Work items board lists all items by phase.
5. Agents can read the same data over MCP, so a conversation can see what other conversations did on its item.

## Non-goals (v1)

- Cursor, Codex and Paperclip agents. The ingest endpoint is client-neutral, but only Claude Code hooks are installed in v1.
- Domain rules such as "the item changed a migration but has no SQL Request". The "waiting for you" signals in v1 are generic (below).
- Writing back to the markdown notes. Since Phase 2b AgentShell is the place for each item's state (user decision, 2026-12-09); conversations bring items over from the notes one at a time when the user asks.
- The Home page redesign, the Runs page merge and the sidebar regrouping. They are a separate, small UI change after this one.
- Marketplace (Apps, MCP servers).
- Storing conversation content. Since Phase 2c the chat page reads a transcript on demand and shows it; AgentShell's database still keeps no message text.

## Anti-goals

- Anything that slows or breaks a conversation when AgentShell is down or slow.
- Secrets or customer data stored in the event log.
- Two live sources for an item's state. The board never reads the notes.

## Approaches considered

How AgentShell learns what each conversation does:

- **A. Claude Code hooks (chosen by the user).** A user-level hook posts every session and tool event to AgentShell. It sees all tools, including other MCP servers, Bash and edits, without changing how those servers are installed.
- **B. MCP gateway.** AgentShell proxies the other MCP servers. It sees only calls routed through it and misses Bash, edits and servers installed directly. It comes later as the Marketplace "MCP servers" shelf and adds control, not visibility.
- **C. Reading transcripts.** Richest, but it means reading whole conversations, and the file format is internal. Used only for the AI-generated title, which hooks do not send.

How the hooks reach Claude Code (decided in the Phase 1 live test, 2026-12-09):

- **Hooks written into `~/.claude/settings.json` (dropped).** Worked, but minutes after install the file was rewritten byte-identical to its pre-install content while long-running conversations were open, and every hook was gone.
- **macOS managed settings, `/Library/Application Support/ClaudeCode/` (rejected).** Claude Code never writes there, but the folder holds the company's IT security policy (`managed-settings.json` with deny rules and guardrail hooks). Adding a file next to it could change how managed sources combine, and every teammate has the same file.
- **Claude Code plugin plus repair (chosen by the user).** AgentShell ships a plugin with the hooks and the `/agentshell:track` command, installed with Claude Code's own `claude plugin` CLI. A rewrite of `settings.json` can drop the plugin's `enabledPlugins` entry too; AgentShell restores it with `claude plugin enable` when the user turned repair on.

Which conversations are recorded (user decision, 2026-12-09): only the ones the user tracks with `/agentshell:track`. Recording every conversation was noise.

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
- `~/.claude/settings.json` can be rewritten to an older copy while conversations started before a change are open (seen at 11:15 on 2026-12-09 with Claude Code 2.1.227). The cause is not documented.
- Plugin hooks accept `type: "http"` with the same shape as settings hooks. Plugin enablement lives in `settings.json` `enabledPlugins`; installs live in `~/.claude/plugins/installed_plugins.json` and `known_marketplaces.json`, which the rewrite does not touch.
- A conversation started while the `enabledPlugins` entry is missing does not load the plugin. `claude plugin enable agentshell@agentshell-local --scope user` puts the entry back without touching other keys, and conversations started afterwards load the plugin. Conversations already open do not pick up a newly enabled plugin in 2.1.227.
- `${CLAUDE_SESSION_ID}` is substituted in plugin command text. A shell step in a plugin command is not executed directly (see Tracking a conversation).
- `SessionStart` in this build has no `model` field (observed payloads: `session_id`, `transcript_path`, `cwd`, `scratchpad_dir`, `hook_event_name`, `source`, and on resume `session_title` and cost hints). The model is read from the transcript tail together with the title: the `model` of the last assistant message. Redacted real payloads are the test fixtures.

## Model

New tables. All timestamps UTC.

**`agent_sessions`**

- `id` (the client's session id), `client` (`claude-code`), `title`, `title_source` (`custom`, `ai`, `none`)
- `cwd`, `repo_root`, `branch`, `worktree` (true when `repo_root` is a linked worktree)
- `model`, `state`, `state_since`, `started_at`, `last_event_at`, `ended_at`, `end_reason`
- `transcript_path` (kept only to re-read titles)
- `tracked` (bool), `tracked_at`, `untracked_at`

A row is created only when the user tracks the conversation. Sessions recorded before opt-in existed are migrated once to untracked, with their history kept (user decision, 2026-12-09).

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

0. drops the event at once, before any queueing, git or title work, when its `session_id` has no row or the row is not `tracked`. Nothing about untracked conversations is stored or logged; only the received and ignored counters move. Subagent events carry the parent's `session_id` and follow its tracking.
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
2. **title**: the first key in the conversation's title (a custom or AI title such as "HOT-38017 Misafir badge MR'ları").
3. **branch**: the key in the branch of the repo the conversation wrote in last whose branch (or worktree folder) carries a key; written repos without a key are skipped.
4. **worktree**: the key in that repo's worktree folder name.
5. **commit**: the key in the conversation's latest commit message (the subject line of the `git commit` output when the message was passed with `-F`).
6. **mention**: the key the conversation read or transitioned in Jira most in the last hour. Weak; shown with a "tahmini" mark.

A repo's branch and worktree count only when the conversation wrote in that repo. A conversation writes in a repo when it edits a file inside it (`Edit`, `Write`, `NotebookEdit`), runs `git commit`, `push`, `checkout`, `switch`, `merge`, `rebase`, `cherry-pick`, `tag` or `worktree add` there, or opens a merge request from it. Reading files, searching, `cd` and `git status` do not link: a shared checkout that happens to be on someone else's branch must not pull a reading conversation onto that item.

A conversation with no key is listed under "Maddesiz chat'ler" on the board.

**Roll-up to the parent.** Branches and commits carry the BE task key, while many board items are epics. When a linked key's parent (epic, or parent of a sub-task) is on the board, the conversation and its events appear on the parent's page and board row, with the child key shown next to the conversation. Parent keys come from observed Jira reads in Phase 2 and from the connector in Phase 3. (Builder decision.)

**Explicit links reach back.** When a conversation is linked explicitly, its earlier events that had no item are re-attributed to that item: `agent_events.work_item` is updated for that session where it is empty. Events already attributed to another item keep it. The timeline reads the `work_item` column only. (Builder decision.)

**Scope.** Agents and work items are global. The workspace selector filters them by mapping each session's repo roots to project `root_path`s; a session that touched no project root shows under All Workspaces only. (Builder decision.)

## Phases

**Phase 1: Agents.** Hook ingest, sessions, subagents, events, classifier, run linking, Agents page. The board does not exist yet; events already carry `work_item` from branch and worktree.

**Phase 1b: Opt-in tracking and the plugin.** `/agentshell:track` and `/agentshell:untrack`, the tracking gate in the ingest, the embedded plugin with install, repair and uninstall, removal of the `settings.json` hook installer, and the gaps found in the Phase 1 live test (model missing on `SessionStart`, a test runner matched inside quoted text, browser calls to a local API counted as `browser_test`).

**Phase 2: Work items and timeline.** `work_items`, links, transitions (observed only), the item page and the board, MCP tools. Item status comes from what agents observed plus manual edits.

**Phase 2b: Item record.** Each item carries its own state (durum, sıradaki, blokaj, links, açık konular, details), written by conversations through MCP and by the user on the item page. Every change is a row on the item's timeline. The board no longer reads the notes; conversations bring items in one at a time. A conversation tracked again links to its title key at once.

**Phase 2c: Conversations on the web.** One chat page: read a tracked conversation's messages, start a new conversation from the board or an item ("Yeni sohbet"), continue it, approve its tool calls and stop it. AgentShell runs Claude Code itself (Remote Control is disabled by company policy). See "Conversations on the web". (The former 2c and 2d were merged on 2026-12-09: reading and sending share one page.)

**Phase 3: Connectors (dropped for Jira, 2026-12-10: conversations keep Jira state fresh; GitLab undecided).** Read-only Jira and GitLab connectors in Settings (base URL, token as a secret, never shown again). For every item on the board they fetch status, assignee, due, epic and the changelog every 5 minutes, and MR state and pipelines for MRs seen in events. Transitions by people and automation appear on the timeline.

Each phase ships on its own and is useful alone.

## Surfaces

**HTTP API**

- `POST /api/agent-events/claude-code`
- `GET /api/agents`, `GET /api/agents/{id}`, `GET /api/agents/{id}/events?cursor=`
- `GET /api/work-items`, `GET /api/work-items/{key}`, `GET /api/work-items/{key}/timeline?cursor=`
- `PUT /api/agents/{id}/work-item {key}` (explicit link), `PUT /api/work-items/{key}` (manual fields)
- `GET /api/integrations/claude-code` (plugin status), `POST .../install`, `POST .../uninstall`, `PUT .../repair {enabled}`
- `POST /api/agents/{id}/track`, `POST /api/agents/{id}/untrack` (used by the track mechanism and by the Agents page to untrack)

**MCP** (for agents)

- `list_agents`: who works on what now.
- `list_work_items`, `get_work_item(key)`: status, linked conversations, last milestones.
- `get_work_item_timeline(key, limit)`: milestones only.
- `link_work_item(key)`: links the calling conversation. The bridge does not know its session id, so the call is matched through the `PostToolUse` event of this same call, which carries `session_id` and `tool_input.key`.

**Dashboard**

- **Agents page.** One row per conversation: color dot, title, client, short id, folder and branch, state, last activity, linked item; subagents nested. Filters: active, waiting for you, ended.
- **Work items board.** Agreed mockup `sidebar.html`: groups Bloklu, Geliştirme · Code Review, Testing, UAT · Canlıda, Maddesiz chat'ler. Each row: key and title, last milestone, phase bar, conversation dots with state, "waiting for you" text. The sidebar badge counts items waiting for the user.
- **Item page.** Agreed mockup `timeline-v4.html`: header with Jira status, assignee and due; phase bar with time in each phase; one row per conversation (title, client, short id, branch, state); the timeline grouped by day, newest first. A conversation's rows have its color bar and show its title only when the speaker changes. Jira and GitLab transitions are blue with a dotted bar. Clicking a conversation filters the timeline to it.
- **Settings › Claude Code.** Plugin status (see Claude Code plugin), Install, Uninstall, the repair toggle and its log.

"Waiting for you" in v1: a linked conversation in `needs_approval`; a failed `deploy` or `test_run` that is the item's latest milestone of its kind; a blocked item (below); an open item whose conversations have all been `dormant` for 2 days. The mockups' domain texts ("SQL Request açılmadı", "Done'u PM çekecek") are illustration only; v1 shows the generic reason.

**Which items are on the board (user decision, 2026-12-09).**

- Every item a conversation or the user wrote (source `manual`, Phase 2b). Before Phase 2b the notes in `~/notes/takip/maddeler` were items too; that was dropped (user decision, 2026-12-09).
- Every key a conversation is linked to (after roll-up) is an item while the conversation is not `dormant`, or until the user hides it.
- Phase 3 adds a Jira query, by default "assigned to me and not Done" (setting `work_item_jql`).
- Done items are not dropped: they move to a collapsed "Tamamlananlar" group at the bottom of the board and stay there for 30 days.

**Phases and blocked.** Board groups come from a status-to-phase map in Settings (`work_item_phase_map`), seeded with the HOT workflow names seen in the notes and Jira: Development and In Progress map to Geliştirme; Code Review to Code Review; Testing to Testing; UAT, Ready for Deployment, Control and W4D to UAT; Done and Closed to Canlı. Unknown names fall back to the status category. An item is blocked when it is flagged in Jira or has an open "is blocked by" link (Phase 3), or when the user marks it; the reason shown is the blocking issue's key and summary, or the user's text. Moving an item to "Canlıda" when it is live but not Done needs a production deploy signal and is out of scope for v1. (Builder decision; names to be checked against the Jira workflow during Phase 3.)

**Observed Jira data (Phase 2).** Only two things are parsed from agents' Jira tool calls: the target status in transition tool inputs, and `key`, `summary`, `status`, `parent` from issue reads when those fields are present as JSON. Fixtures are recorded from the `weg-jira` server on this machine. Anything else waits for the Phase 3 connector. (Builder decision.)

## Item record (Phase 2b)

The user wants AgentShell to replace the Takip Panosu notes, not mirror them (user decision, 2026-12-09). The flow: the user tracks a conversation, asks it to "reflect the item's current state", and the conversation writes the state into AgentShell; later the item page shows the whole journey and who or what blocks it.

**Fields on `work_items`** (all optional text, Markdown allowed):

| Field | Meaning (UI label) |
|---|---|
| `status_note` | Durum: one or two sentences on where the item stands |
| `next_step` | Sıradaki: what happens next |
| `blocked_by` | Kim blokluyor: an issue key, a person's role or a team (no personal names required; free text) |
| `open_points` | Açık konular: a Markdown list |
| `details` | Ayrıntılar: free Markdown for anything else (test environments, tables) |

`blocked` and `blocked_reason` already exist. `blocked_by` non-empty implies `blocked`.

**`work_item_refs`**: `key`, `url`, `label`, `kind` (`jira`, `mr`, `build`, `env`, `snippet`, `doc`, `other`), `note` ("ne işe yarıyor"), `added_at`, `session_id` (empty when the user added it). Unique on (`key`, `url`); writing the same URL updates label, kind and note. A local file path is allowed as `url` and shown as text, not a link.

**`work_item_updates`**: `id`, `key`, `at`, `session_id` (empty for the user), `source` (`agent`, `user`), `changes` (JSON list of `{field, before, after}`, each value cut to 300 characters), `summary` (one line). One row per write that changed something; a write that changes nothing adds no row.

**Who writes.**

- MCP `update_work_item(key, title?, status_note?, next_step?, blocked?, blocked_reason?, blocked_by?, open_points?, details?, add_refs?, remove_refs?)`. Missing arguments leave the field as is; an empty string clears it. It creates the item when the key is new (source `manual`). It is open to any conversation. The update row is written by the call with an empty `session_id`; the tool's response carries `update_id`, and the runtime sets the row's `session_id` from the `PostToolUse` event of the same call (tracked conversations only). When that conversation is tracked and has no work item, the call also links it explicitly to the key. The event becomes milestone kind `item_update` with the update's summary.
- The item page: every field and the links are editable by the user (`PUT /api/work-items/{key}`, `source = user`). A "+ Madde" action on the board creates an item from a key and title.
- `get_work_item` returns all fields and refs, so a conversation reads the current state before it writes.

**Timeline.** Update rows join the item timeline. An agent row carries its conversation's color and title like events; a user row shows "Sen"; The summary names the changed fields ("Durum, Sıradaki güncellendi"); the row expands to the before and after texts.

**Board.** Membership: every item with source `manual` that is not hidden (Done items 30 days in "Tamamlananlar", as before), plus keys linked by active conversations as today. A card shows the item's `status_note` (first line) and, in "Bloklu", `blocked_by`.

**No import from notes (user decision, 2026-12-09).** The board does not read the notes at all, and there is no bulk import. The user asks a conversation to bring an item in ("bunu AgentShell'e al"); the conversation reads the note itself and writes it with `update_work_item`. The tool's description says so. An observed item becomes `manual` when a conversation or the user writes its record, so it stays on the board. The notes scanner and the `in_notes` membership are removed; the `in_notes` and `note_name` columns stay unused.

**Tracking fix.** `/agentshell:track` on a conversation that already has a row recomputes its link at once (title key first), without waiting for a tool call.

**Not in 2b.** Editing items over MCP from untracked conversations is allowed but not attributed on the timeline beyond "Bir sohbet". Comments, assignees and due dates wait for Phase 3.

## Conversations on the web (Phase 2c)

The user wants to manage conversations from AgentShell like from Claude Code: open a new one from the board with a Jira link, follow it, answer it, approve its steps, and see the item it writes (user request, 2026-12-09). "Yeni sohbet" replaces "+ Madde" as the board's main action; a small "Madde ekle" link stays.

**Facts (probed on Claude Code 2.1.227, 2026-12-09; docs at code.claude.com/docs/en/headless, agent-sdk/user-input, sessions).**

- `claude -p --input-format stream-json --output-format stream-json --verbose --permission-prompt-tool stdio` stays alive across turns until stdin closes. Input line: `{"type":"user","message":{"role":"user","content":"<text>"}}`. Output lines: `system` (`init` each turn, hook lines), `assistant` (one content block per line: text, thinking, `tool_use`), `user` (tool results), `stream_event` (with `--include-partial-messages`), `result` (`total_cost_usd`, `is_error`, `terminal_reason`). Every line carries `session_id`.
- Interrupt: `{"type":"control_request","request_id":"<id>","request":{"subtype":"interrupt"}}`; the turn ends with `terminal_reason: aborted_streaming`, the process stays usable.
- Permission: the CLI writes `control_request` with `subtype: can_use_tool` (`tool_name`, `input`, `description`, `tool_use_id`, `permission_suggestions`); AgentShell answers `control_response` `{"behavior":"allow","updatedInput":...}` or `{"behavior":"deny","message":...}`. It may wait indefinitely. `AskUserQuestion` arrives the same way.
- `--session-id <uuid>` starts a conversation with that id; `-p --resume <id>` appends to the same transcript. Two writers on one conversation can lose messages; VS Code warns when a conversation is open elsewhere.
- Without `--bare`, `-p` loads the user's plugins (the agentshell hooks), MCP servers, skills, commands and CLAUDE.md. A first turn carries about 190k tokens of tool context in this setup; later turns are cached. `total_cost_usd` is an API-price estimate; the user is on a subscription, so AgentShell shows no cost (user decision, 2026-12-10).
- The transcript format is internal and can change on any release. Stable enough: `type`, `uuid`, `parentUuid`, `isSidechain`, `timestamp`, `message.role`, `message.content` blocks. Everything else is best-effort.
- The `claude` on PATH is 2.1.227; VS Code's bundled CLI is newer (2.1.32x). Whether a headless conversation shows up in the VS Code extension's history is not verified.

**Runner.** A conversation started or continued from the web runs as one `claude` process per conversation, spawned by AgentShell in the chosen folder with the flags above plus `--session-id` (new) or `--resume` (existing), `--model` and `--permission-mode` (`default`, `acceptEdits`, `plan`) when chosen, and `-n <title>`. The process is recorded as a Run (kind `chat`) so it is visible like any other. It stays alive between turns and is closed after 30 minutes without a turn; the next message respawns it with `--resume`. AgentShell keeps no message text: the live view comes from stdout, history from the transcript. The `claude` binary path is a setting (`claude_cli_path`, default from PATH); Settings shows its version.

**Tracking and linking.** A conversation started from the web is tracked from the start (AgentShell writes the tracked row before the first hook arrives). Started from an item page, it is explicitly linked to that item. Its title is the first line of the first message, cut to 80 characters, unless the user typed one.

**Approvals.** A `can_use_tool` request becomes a pending approval on the chat page (tool name, the redacted input summary the classifier would write, the full input behind "ayrıntı"), with "İzin ver" and "Reddet" (optional reason). It counts as "waiting for you" on the board and the sidebar badge. `AskUserQuestion` shows its options and sends the chosen answers. "Always allow" suggestions are not offered in this phase. Pending approvals live in memory; if AgentShell restarts, the process is gone and the turn is lost (shown as "AgentShell yeniden başladı, tur yarım kaldı").

**Reading a conversation.** `GET /api/agents/{id}/messages?before=&limit=` reads the conversation's transcript (the path recorded from hooks), newest page first, at most 512 KiB per page: user and assistant text, `tool_use` as one line (name and a short input), tool results collapsed with their first lines, sidechain (subagent) lines folded under their tool call, compaction shown as a divider. Unknown line types are skipped. Text is rendered as Markdown with the existing safe renderer. Only tracked conversations and conversations run from the web can be read.

**One writer.** The composer is enabled when AgentShell runs the conversation, or when the conversation is `ended` or `dormant`. For a conversation active elsewhere (VS Code), the page shows "Bu sohbet VS Code'da açık görünüyor" and the composer stays disabled until the user clicks "Yine de buradan yaz".

**Who can drive.** Starting, continuing, stopping and approving are dashboard-only: the endpoints require an `Origin` header of the dashboard (`http://127.0.0.1:<port>` or `http://localhost:<port>`), a matching `Host`, and refuse requests carrying `X-AgentShell-MCP-Client`. There are no MCP tools for them; an agent cannot start a conversation or approve another conversation's steps. Reading messages is also dashboard-only.

**Surfaces.**

- `GET /api/agents/{id}/messages`, `POST /api/chats` (`{cwd, prompt, model?, permission_mode?, title?, work_item?}`), `POST /api/chats/{id}/messages` (`{text}`), `POST /api/chats/{id}/interrupt`, `POST /api/chats/{id}/approvals/{request_id}` (`{behavior, message?, answers?}`), `GET /api/chats/{id}/events` (server-sent events: assistant blocks, tool results, approvals, result, process state).
- Chat page `/agents/{id}`: header (title, folder, branch, model, state, Durdur), messages, pending approvals inline, composer. Agents rows and item page conversation rows open it.
- "Yeni sohbet" dialog: folder (recent repos of tracked conversations, `~/projects` subfolders, free path), model, permission mode, first message; from an item page the key is prefilled into the message and linked.

**Errors.** CLI missing or not executable: the dialog says so and links Settings. The process exits with an error: the chat shows the last stderr lines and "Tekrar dene" (resume). `result.is_error`: shown as a red row with `terminal_reason`.

## Item phase decided with the user (2026-12-10)

Jira often lags the work (an item is coded while Jira still says Backlog). The user decided: AgentShell does not move items by itself, and there is no built-in Jira connector; conversations keep Jira state fresh and ask the user.

- `work_items.phase` (optional): `todo`, `development`, `review`, `testing`, `uat`, `live` or empty. When set, the board uses it; otherwise the phase comes from the Jira status. The card and the item page show both when they differ ("AgentShell: Geliştirme · Jira: Backlog").
- `update_work_item` takes `phase`; the item page has a phase selector for the user.
- Conversations read the issue with `jira_get_issue` when they start work on an item and before they write its record, so the observed status stays fresh.
- When a conversation's own work suggests a new phase (code started, MR opened, stage or prod deploy), it asks the user whether to move the Jira status and which AgentShell phase to set, and changes nothing without a yes. Epics never go to Done (CLAUDE.md).
- Layout: under Bağlantılar, Yolculuk on the left and Aktivite on the right.

## Sprints, dates and status mapping (2026-12-10)

- **Sprints are calendar months** (user decision). AgentShell generates them ("Aralık 2026" = 1 to 31 December, local time); Settings lists them and lets the user rename one or change its dates. The board and the item list filter by "Bu sprint", a past sprint, or "Tümü". An item belongs to a sprint when its work interval overlaps the month: start is `started_at`, else the earliest real signal (first Jira transition, first conversation activity, first seen); close is Jira Done, else the live date, else open (an open item belongs to every month from its start). Record edits, `jira_status` observations, ref/step edits and other `work_item_updates` rows do not count by themselves, and neither do Jira transitions observed today with an unknown real date. A closed item still belongs to a month in which a linked conversation really worked on it (tool activity, not AgentShell or Jira bookkeeping calls) or in which it went live. Cards show "bu sprintte başladı / bitti / bloklandı".
- **Item dates:** `started_at` (first entry into development or later), `done_at` (first entry into live or Jira Done), blocked periods (from blocker updates and blocked_by refs: start, end). Derived from transitions, phase updates and blocker updates; a conversation may set `started_at` and `done_at` explicitly through `update_work_item` when history is incomplete (an explicit value wins). `get_work_item` returns the dates, the blocked periods and the phase history; `list_work_items` filters by sprint, phase and date range.
- **Status mapping:** "Doğrulamaya Hazır" maps to UAT (live, Done by Jirauto). The status → phase map is editable in Settings (`work_item_phase_map`), seeded with the built-in names. A status name missing from the map shows a visible "Bilinmeyen statü: X · eşle" chip on the card and item page, linking to that setting.
- **Unknown status:** `update_work_item` on an item whose Jira status is empty answers with a warning "Jira durumu bilinmiyor, jira_get_issue(<KEY>) çağır". The board's "Durum bilinmiyor" card says "Bu madde için Jira hiç okunmadı" and offers "Jira'yı oku": for a web-run, idle conversation it sends that request; otherwise it copies the request text for the user to paste.
- **Journey from links:** when no MR or deploy event was seen, Yolculuk uses the item's links (`mr`, `build`, `env` kinds) instead of saying "görülmedi".

## Item steps and the full network (2026-12-10)

- **Steps:** an item can carry its own ordered plan, separate from the Jira phase bar (user request: "SQL Request 1, then the deployment, then SQL Request 2; we are at the deployment"). `work_item_steps`: `key`, `id`, `position`, `title`, `status` (`todo`, `current`, `done`, `skipped`, `blocked`), optional `url`, `note`, `done_at`. `update_work_item` takes `steps` (the whole ordered list, replacing it) and `step` (`{id or title, status}` to move one step); every change is an update row ("Adımlar"). The item page shows the steps as a stepper under the phase bar with the current one highlighted; the board card shows "Adım 2/3 · Deployment"; Yolculuk shows the current step. Agents write steps when the user describes the plan and move them as the work goes, asking before marking a step done that they did not do themselves.
- **Full network:** the Bağlantılar graph shows every node (no "+N ilişkili" collapse) and supports zoom (buttons, Ctrl or Cmd + wheel, pinch), pan (drag, scroll) and "Sığdır" (fit). Large graphs start fitted.
- **Activity height:** Aktivite always has the same height as Yolculuk when they sit side by side, even with few rows.

## Tracking a conversation

**Automatic tracking (user decision, 2026-12-22).** With the setting "Yeni sohbetleri kendiliğinden takibe al" on (off by default), a conversation without a decision is tracked at its first event after Claude Code has written where it was opened (`entrypoint` in the transcript). One-off SDK calls (`sdk-...`, for example `claude -p`) are not tracked. `/agentshell:untrack` is remembered, also across restarts and resumes; `/agentshell:track` takes the conversation back. This replaces the rule below that only a command starts tracking, while the setting is on.

- `/agentshell:track` in a conversation tracks it from that moment; `/agentshell:untrack` stops. Earlier history of the conversation is not backfilled. Untracking keeps the recorded history; tracking again resumes on the same row.
- Registration does not depend on the model. Typing the command fires `UserPromptSubmit` with `prompt` equal to `/agentshell:track` (or `/agentshell:untrack`) and the conversation's `session_id` (observed 2026-12-09). The ingest compares the trimmed prompt with these two strings, and with them followed by a space and arguments, before the tracking gate; any other prompt is neither read further nor stored.
- Rejected: a shell step in the command file (`!` followed by a command in backticks). In plugin commands Claude Code turns it into an instruction for the model ("run this first") instead of running it, so registration would depend on the model.
- Tracking creates the row from that same event (`cwd`, `transcript_path`, `session_title`), so the conversation shows on the Agents page before its next tool call. The hook's response tells the conversation the result, if Claude Code adds an `http` hook response to the context for `UserPromptSubmit` (builder checks): "AgentShell: bu sohbet takibe alındı · <short id>". The command file asks the model to repeat AgentShell's note in one line and, when there is none, to say AgentShell could not be reached.
- The Agents page empty state tells the user to type `/agentshell:track` in a conversation. There is no list of untracked conversations.

## Claude Code plugin

AgentShell embeds a plugin and writes it, as a local marketplace, to `~/.agentshell/claude-plugin/`:

- marketplace `agentshell-local` with one plugin `agentshell`, version equal to the AgentShell version;
- `hooks/hooks.json`: for `SessionStart`, `UserPromptSubmit`, `PostToolUse`, `PostToolUseFailure`, `Notification`, `Stop`, `SubagentStart`, `SubagentStop` and `SessionEnd`, with no matcher, `{"type": "http", "url": "http://127.0.0.1:<port>/api/agent-events/claude-code", "timeout": 2}`; the port comes from the runtime config;
- `commands/track.md` and `commands/untrack.md`.

**Install** (Settings › Claude Code, after the user confirms a summary of what changes): AgentShell writes the plugin folder, then runs `claude plugin marketplace add <dir>` and `claude plugin install agentshell@agentshell-local --scope user` as visible AgentShell runs. AgentShell never writes `~/.claude/settings.json` itself; Claude Code's CLI does. If old AgentShell hook entries from the earlier installer are still in `settings.json`, Settings shows them with the existing diff and removal (confirm first), so events are not doubled.

**Repair** (a toggle the user turns on, offered at install, default off until confirmed): AgentShell watches `~/.claude/settings.json`. When the `enabledPlugins` entry `agentshell@agentshell-local` is missing while the plugin is installed, it runs `claude plugin enable agentshell@agentshell-local --scope user` after a 2 s debounce, at most once a minute, and records each repair in Settings (time, result). An entry that is present and `false` means the user disabled the plugin on purpose and is never repaired. Known gap: a conversation started between a rewrite and the repair runs without the plugin until it is restarted.

**Uninstall**: `claude plugin uninstall agentshell@agentshell-local` and `claude plugin marketplace remove agentshell-local`, and repair turns off. **Port change**: the plugin folder is rewritten with a higher version and Settings offers `claude plugin update`.

**Status** in Settings: CLI found (and version), plugin installed, enabled, outdated, repair on, last repair, events received in the last hour, conversations tracked. When the `claude` CLI is not on PATH, Settings says so and offers nothing else. Agents cannot install, uninstall, enable or change repair; there is no MCP tool for the plugin.

## Errors

| Situation | Behavior |
|---|---|
| AgentShell down | Hooks fail open; the conversation is not slowed beyond a refused connection. Events of that period are lost; the session resumes on the next event. |
| Event for an untracked session | Dropped before any work; counted only. |
| `settings.json` rewritten, plugin entry gone | Repair re-enables it if the user turned repair on; otherwise Settings shows "disabled" with an enable button. |
| `claude` CLI missing | Settings explains; install, repair and uninstall are unavailable. |
| Transcript missing or unreadable | Title stays empty; UI shows short id and folder. |
| Transcript format changed | Same as missing; logged once per session. |
| `cwd` is not a git repo | No branch, worktree or commit linking; explicit links still work. |
| Disk critical | Ingest drops activity events and keeps milestones and state changes. |
| Event burst (hundreds per minute) | One insert per event, batched in one transaction every 200 ms. |

## Verification

- Go tests with recorded hook payloads (fixtures from this machine, redacted): session lifecycle, subagents, each classifier rule, redaction, linking precedence, run linking, retention.
- Plugin tests on a temporary `HOME` with a fake `claude` CLI: plugin folder content and port, install and uninstall command lines, repair fires on a missing entry and not on `false`, debounce and rate limit.
- Tracking tests: events of an untracked session store nothing; track, untrack and track again; subagent events follow the parent.
- Live (Phase 1b): install from Settings, track one conversation and leave another untracked, overwrite `settings.json` with an older copy, confirm the repair and that a conversation opened afterwards loads the plugin.
- Playwright on the demo data: Agents page, board groups, item page filtering by conversation.
- Live: install the hook, run two conversations on different items, bring up a stack, run tests and a Playwright session, open an MR on a scratch branch, and compare the timeline with what happened.

## Left to the builder

- Exact summary wording per kind, within the examples above.
- Color assignment for conversations (stable per session id).
- Batching and indexing details of the event store.
- Whether `browser_test` grouping uses 10 minutes or tool-call gaps.
