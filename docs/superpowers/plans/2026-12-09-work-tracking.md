# Agents, Work Items and Timeline Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** AgentShell knows which Claude Code conversation does what (Phase 1), ties conversations to work items with a timeline (Phase 2), and reads Jira, GitLab and the takip notes (Phase 3).

**Architecture:** A user-level Claude Code `http` hook posts every session and tool event to the daemon. A new pure package `internal/agents` parses, classifies, redacts and resolves git facts; `internal/runtime` runs one ingest worker that writes new store tables and publishes an `agent` SSE event; `internal/httpapi` and the MCP bridge expose the data; the web UI adds an Agents page and a Claude Code settings panel.

**Tech Stack:** Go (stdlib, SQLite via the existing store), React + TypeScript + Tailwind, Vitest, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-09-work-tracking-design.md`

## Global Constraints

- Identifiers in English. Timeline summaries and UI copy for this feature are Turkish, as in the spec's examples; existing English UI labels stay English ("Agents", "Settings").
- Raw `tool_input` and `tool_response` are never stored. Only `summary` (at most 300 characters, redacted) and `refs`.
- The ingest endpoint must answer within 50 ms; git and title work happen after the response.
- Hook entry: `{"type": "http", "url": "http://<daemon addr>/api/agent-events/claude-code", "timeout": 2}` for `SessionStart`, `UserPromptSubmit`, `PostToolUse`, `PostToolUseFailure`, `Notification`, `Stop`, `SubagentStart`, `SubagentStop`, `SessionEnd`, no matcher.
- `~/.claude/settings.json` is only written after the user confirms a shown diff, with a backup `settings.json.agentshell-backup-<timestamp>`. Agents cannot install or uninstall.
- Retention setting `agent_event_retention_days`, default 90.
- Verification commands: `go vet ./...`, `go test ./... -count=1`; `cd web && npm run build && npm test`; `AGENTSHELL_E2E_PORT=4175 npx playwright test --reporter=line` ("dashboard navigation" and "theme selection persists" already fail and may stay red).
- Commits: message from a file with `git commit -F`, stage files one by one, no AI signature or Co-Authored-By trailer. Push to `main` is allowed for this repo.
- Do not restart the AgentShell server while another session's Run is active (check `GET /api/runs`).
- No em-dash characters in docs.

## Review Focus

1. **Secrets in Bash commands** (`export TOKEN=...`, `curl -H "Authorization: Bearer ..."`, `mysql -p...`): the summary must not contain the secret. Test in Task 4.
2. **Huge hook bodies** (a `Read` of a 5 MiB file puts it in `tool_response`): the endpoint accepts up to 16 MiB, classifies, keeps nothing raw, and answers 204. Test in Task 7.
3. **AgentShell slow or bursting** (hundreds of events per minute, slow disk): the handler only enqueues; a full queue drops `activity` events first and never blocks the hook. Test in Task 6.
4. **Huge transcripts** (hundreds of MB): the title reader reads at most the last 256 KiB. Test in Task 5.
5. **An existing `settings.json` with other hooks, or invalid JSON**: install keeps every other key and hook, is idempotent, and refuses to touch invalid JSON. Test in Task 8.

---

## File Structure

| File | Responsibility |
|---|---|
| `internal/domain/agents.go` | `AgentSession`, `AgentSessionRepo`, `AgentSubagent`, `AgentEvent`, state and kind constants, `EffectiveAgentState` |
| `internal/agents/hook.go` | `HookInput` and `NextState` |
| `internal/agents/paths.go` | directories a tool call touches; `GitResolver` with cache |
| `internal/agents/classify.go` | `Classify` rule table |
| `internal/agents/redact.go` | `RedactSummary` |
| `internal/agents/title.go` | `ReadTitle` from the transcript tail |
| `internal/agents/keys.go` | `ExtractKey` |
| `internal/agents/install.go` | hook installer for `~/.claude/settings.json` |
| `internal/store/agents.go` | tables and queries |
| `internal/runtime/agents.go` | ingest queue, worker, run linking, retention |
| `internal/httpapi/agents.go` | ingest, agents and integration endpoints |
| `internal/mcpserver/server.go` | `list_agents` tool |
| `web/src/agents.tsx` | Agents page and Claude Code settings panel |
| `web/src/types.ts`, `web/src/api/client.ts`, `web/src/api/demo.ts`, `web/src/workspace.ts`, `web/src/App.tsx` | types, client, demo data, route, nav |
| `web/e2e/agents.spec.ts` | Playwright |

---

# Phase 1: Agents

### Task 1: Domain types and store tables

**Files:**
- Create: `internal/domain/agents.go`, `internal/store/agents.go`, `internal/store/agents_test.go`
- Modify: `internal/store/store.go` (tables in `migrate`, `runs.agent_session_id` in the `columns` map, `SaveRun`/scan), `internal/domain/domain.go` (`Run.AgentSessionID string \`json:"agent_session_id,omitempty"\``)

**Interfaces:**
- Produces (domain):
  - `const AgentWorking = "working"; AgentNeedsApproval = "needs_approval"; AgentYourTurn = "your_turn"; AgentEnded = "ended"; AgentStale = "stale"; AgentDormant = "dormant"`
  - `const EventKindActivity = "activity"`, and `EventKindEnvUp, EventKindTestRun, EventKindBrowserTest, EventKindCommit, EventKindPush, EventKindMR, EventKindPipeline, EventKindTag, EventKindDeploy, EventKindJiraTransition` with values `env_up, test_run, browser_test, commit, push, mr, pipeline, tag, deploy, jira_transition`
  - `type AgentSession struct { ID, Client, Title, TitleSource, Cwd, RepoRoot, Branch string; Worktree bool; Model, State string; StateSince, StartedAt, LastEventAt time.Time; EndedAt *time.Time; EndReason, TranscriptPath, WorkItem string; Repos []AgentSessionRepo; Subagents []AgentSubagent }` with snake_case JSON tags; `TranscriptPath` is `json:"-"`
  - `type AgentSessionRepo struct { RepoRoot, Branch string; Worktree bool; LastSeenAt time.Time }`
  - `type AgentSubagent struct { AgentID, AgentType string; StartedAt time.Time; StoppedAt *time.Time; ToolCount int }`
  - `type AgentEvent struct { ID, SessionID, AgentID string; At time.Time; HookEvent, ToolName, MCPServer string; OK bool; DurationMS int64; Kind, Summary string; Refs map[string]any; WorkItem string }`
  - `func EffectiveAgentState(s AgentSession, now time.Time) string`: `dormant` when `s.State != ended` and `now - LastEventAt >= 24h`; `stale` when `State == working` and `now - LastEventAt >= 30m`; otherwise `s.State`.
- Produces (store):
  - `UpsertAgentSession(ctx, s *domain.AgentSession) error` (by `id`; empty incoming `Title` keeps the stored one)
  - `AgentSession(ctx, id string) (domain.AgentSession, error)` (with repos and subagents; `ErrNotFound`)
  - `AgentSessions(ctx context.Context, f AgentSessionFilter) ([]domain.AgentSession, error)`, `type AgentSessionFilter struct { IncludeEnded bool; Limit int }`, ordered by `last_event_at` desc
  - `UpsertAgentSessionRepo(ctx, sessionID string, r domain.AgentSessionRepo) error` (key `session_id, repo_root`)
  - `UpsertAgentSubagent(ctx, sessionID string, a domain.AgentSubagent) error` (key `session_id, agent_id`)
  - `InsertAgentEvents(ctx, events []domain.AgentEvent) error` (one transaction)
  - `AgentEvents(ctx, sessionID, cursor string, limit int) ([]domain.AgentEvent, string, error)`: newest first; cursor is the last returned event id
  - `LinkRunToAgentSession(ctx, runID, sessionID string) error`
  - `PruneAgentEvents(ctx, before time.Time) (int64, error)`

- [ ] **Step 1: Write the failing tests** in `internal/store/agents_test.go`:
  - `TestAgentSessionUpsertKeepsTitle`: upsert with `Title: "AgentShell"`, upsert again with `Title: ""` and `State: "idle"`; read back: title `"AgentShell"`, state `"idle"`.
  - `TestAgentSessionReposAndSubagents`: two repos, one subagent; `AgentSession` returns both repos ordered by `last_seen_at` desc and the subagent.
  - `TestAgentEventsPagination`: insert 5 events; `AgentEvents(limit 2)` returns the newest 2 and a cursor; the next call returns the next 2.
  - `TestLinkRunToAgentSession`: save a run, link it, `Run(id).AgentSessionID == "s1"`.
  - `TestPruneAgentEvents`: events at now-100d and now-1d; prune before now-90d removes 1.
  - In `internal/domain`, `TestEffectiveAgentState` with cases working 10m → working, working 31m → stale, your_turn 25h → dormant, ended 30d → ended.
- [ ] **Step 2: Run** `go test ./internal/store ./internal/domain -run 'Agent|Prune|LinkRun' -count=1`. Expected: FAIL (undefined types).
- [ ] **Step 3: Implement** the tables in `migrate` (`agent_sessions`, `agent_session_repos`, `agent_subagents`, `agent_events` with index `(session_id, at)` and `(work_item, at)`), the column, the domain types and the store methods above. `refs` is stored as JSON text.
- [ ] **Step 4: Run** the same command. Expected: PASS. Then `go test ./... -count=1`.
- [ ] **Step 5: Commit** ("Store agent sessions and events").

### Task 2: Hook input and state machine

**Files:**
- Create: `internal/agents/hook.go`, `internal/agents/hook_test.go`, `internal/agents/testdata/*.json` (redacted real payloads: SessionStart, UserPromptSubmit with session_title, PostToolUse Bash, PostToolUse `mcp__jenkins__triggerBuild`, PostToolUse inside a subagent, Notification permission_prompt, Stop, SessionEnd)

**Interfaces:**
- Produces:
  - `type HookInput struct` with JSON fields `session_id, transcript_path, cwd, hook_event_name, prompt_id, agent_id, agent_type, tool_name, tool_input (json.RawMessage), tool_response (json.RawMessage), tool_use_id, duration_ms (int64), mcp_server, error, source, model, session_title, notification_type, reason, message`
  - `func (h HookInput) Validate() error`: `session_id` and `hook_event_name` required
  - `func NextState(current string, h HookInput) string`: `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop` → `working`; `Notification` with `permission_prompt` or prefix `elicitation` → `needs_approval`; `Notification` with `idle_prompt` and `Stop` → `your_turn`; `SessionEnd` → `ended`; `SessionStart` → `your_turn`; other events keep `current`.

- [ ] **Step 1: Failing tests** `TestHookInputDecodesFixtures` (each fixture decodes; the subagent fixture has non-empty `AgentID`), `TestNextState` (table of the rules above, including unknown event keeps state), `TestHookInputValidate` (missing session id → error).
- [ ] **Step 2: Run** `go test ./internal/agents -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.** Fixtures come from a temporary local hook capture; strip tokens and file contents before committing them.
- [ ] **Step 4: Run** again. Expected: PASS.
- [ ] **Step 5: Commit** ("Parse Claude Code hook events").

### Task 3: Repos a tool call touches

**Files:**
- Create: `internal/agents/paths.go`, `internal/agents/paths_test.go`, `internal/agents/keys.go`, `internal/agents/keys_test.go`

**Interfaces:**
- Produces:
  - `func ToolDirs(h HookInput) []string`: absolute directories from `tool_input.file_path` (its dir), `tool_input.cwd` (AgentShell `run`, `start_command`, `save_command`), `tool_input.path` (Glob, Grep), and for Bash `tool_input.command` the target of `git -C <dir>` and of a leading `cd <dir> &&`. Relative paths are joined to `h.Cwd`; `~` is expanded. Duplicates removed, order kept.
  - `type GitFacts struct { RepoRoot, Branch string; Worktree bool }`
  - `type GitResolver struct` with `NewGitResolver(run func(dir string, args ...string) (string, error), ttl time.Duration) *GitResolver` and `Resolve(dir string) (GitFacts, bool)`. `Worktree` is true when `git rev-parse --git-common-dir` differs from `<root>/.git`. Results are cached per directory and per root for `ttl` (60 s in production).
  - `func ExtractKey(text string, pattern *regexp.Regexp) string`; `var DefaultKeyPattern = regexp.MustCompile(`[A-Z][A-Z0-9]+-\d+`)`.

- [ ] **Step 1: Failing tests:**
  - `TestToolDirs` cases: Edit `/a/b/c.go` → `/a/b`; AgentShell run `{"cwd":"/x"}` → `/x`; Bash `cd /repo && go test ./...` → `/repo`; Bash `git -C ../hotel status` with cwd `/p/q` → `/p/hotel`; Bash `ls` → none.
  - `TestGitResolverCaches`: a fake `run` counts calls; two `Resolve` of the same dir within ttl → one set of git calls; after ttl → called again.
  - `TestGitResolverNotARepo`: fake returns an error → `ok == false`.
  - `TestGitResolverWorktree`: common dir `/main/.git` for root `/wt` → `Worktree true`.
  - `TestExtractKey`: `feature/HOT-38017-yatak-tipi` → `HOT-38017`; `main` → `""`; `hotel-wt-38017` → `""`.
- [ ] **Step 2: Run** `go test ./internal/agents -run 'ToolDirs|GitResolver|ExtractKey' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.** Production `run` uses `exec.Command("git", append([]string{"-C", dir}, args...)...)` with a 2 s timeout.
- [ ] **Step 4: Run** again. Expected: PASS.
- [ ] **Step 5: Commit** ("Resolve repos and keys from tool calls").

### Task 4: Classifier and redaction

**Files:**
- Create: `internal/agents/classify.go`, `internal/agents/classify_test.go`, `internal/agents/redact.go`, `internal/agents/redact_test.go`

**Interfaces:**
- Produces:
  - `type Classification struct { Kind, Summary string; Refs map[string]any; OK bool }`
  - `func Classify(h HookInput) Classification`. `OK` is false for `PostToolUseFailure`, for a Bash or run result with a non-zero exit code, and for a Jenkins build whose result is not SUCCESS.
  - `func RedactSummary(text string, secretValues []string) string`: replaces each secret value with `***`; masks `Authorization: <anything>`, `Bearer <token>`, `-p<value>`, `--password[= ]<value>`, `<NAME>=<value>` where NAME contains TOKEN, KEY, SECRET or PASSWORD, and base64-like runs of 40+ characters; truncates to 300 characters with `…`.
- Rules, matched in order (summaries in Turkish, as in the spec):

| Kind | Match | Refs |
|---|---|---|
| `env_up` | `mcp__agentshell__start_stack`, `start_command`, `restart_stack` | `run_ids`, `stack` or `command` name |
| `test_run` | Bash or `mcp__agentshell__run` command containing `go test`, `npm test`, `npx vitest`, `vitest`, `phpunit`, `pytest`, `playwright test`; `mcp__agentshell__run_check`, `run_checks` | `runner`, `passed`, `failed` when the output shows counts |
| `browser_test` | `mcp__plugin_playwright_*`, `mcp__*chrome-devtools*`, `mcp__claude-in-chrome__*` | `screenshot` path for screenshot tools |
| `commit` | Bash `git commit` | `message` first line, `keys` |
| `push` | Bash `git push` | `branch` |
| `tag` | Bash `git tag` | `tag` |
| `mr` | tool names containing `merge_request` or `create_pull_request`, Bash `glab mr create`, `gh pr create` | `url`, `iid` |
| `pipeline` | tool names containing `pipeline` whose response has a status | `status`, `failed_job` |
| `deploy` | `mcp__jenkins__triggerBuild`, `mcp__jenkins__getBuild` with a result | `job`, `build`, `result` |
| `jira_transition` | tool names containing `transition_issue` | `key`, `to` |
| `activity` | everything else | none |

- [ ] **Step 1: Failing tests:**
  - `TestClassifyRules`: one fixture per row; assert `Kind`, a substring of `Summary` (`"Unit testler"`, `"Stage'e deploy etti"`, `"MR açtı"`) and the main ref.
  - `TestClassifyFailure`: `PostToolUseFailure` Bash `go test` → `test_run`, `OK false`.
  - `TestRedactSummary`: `export GITLAB_TOKEN=glpat-abc123 && curl -H "Authorization: Bearer eyJabc.def" https://x` → contains neither `glpat-abc123` nor `eyJabc.def`; `mysql -psecret -u root` → no `secret`; a secret value from the library list is masked; a 1000-character input ends with `…` and is 300 runes long.
- [ ] **Step 2: Run** `go test ./internal/agents -run 'Classify|Redact' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement** the rule table as a slice of `{match func(HookInput) bool; build func(HookInput) Classification}`. Every summary passes through `RedactSummary` before it is returned.
- [ ] **Step 4: Run** again. Expected: PASS.
- [ ] **Step 5: Commit** ("Classify agent tool calls into milestones").

### Task 5: Conversation title

**Files:**
- Create: `internal/agents/title.go`, `internal/agents/title_test.go`

**Interfaces:**
- Produces: `func ReadTitle(transcriptPath string) (title, source string)`; `source` is `"custom"`, `"ai"` or `""`. Reads at most the last 256 KiB. The last `{"type":"custom-title","customTitle":...}` wins; otherwise the last `{"type":"ai-title","aiTitle":...}`. Unreadable files and unparsable lines give `("", "")`.

- [ ] **Step 1: Failing tests:** `TestReadTitlePrefersCustom`; `TestReadTitleLastAITitleWins`; `TestReadTitleMissingFile`; `TestReadTitleLargeFile` (10 MiB of filler lines followed by an ai-title line → found; the test asserts the function opened and read at most 256 KiB by passing a counting reader through an unexported `readTitleFrom(r io.ReadSeeker, size int64)`).
- [ ] **Step 2: Run** `go test ./internal/agents -run ReadTitle -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** again. Expected: PASS.
- [ ] **Step 5: Commit** ("Read conversation titles from the transcript tail").

### Task 6: Ingest worker in the runtime

**Files:**
- Create: `internal/runtime/agents.go`, `internal/runtime/agents_test.go`
- Modify: `internal/runtime/manager.go` (start and stop the worker with the Manager; `Config.AgentGit func(dir string, args ...string) (string, error)` for tests)

**Interfaces:**
- Consumes: Tasks 1 to 5.
- Produces:
  - `func (m *Manager) IngestAgentEvent(client string, h agents.HookInput) error`: validates and enqueues; never blocks. Queue capacity 2048. When the queue is full, an event whose quick pre-check (`tool_name` not matching any non-activity rule) says activity is dropped and counted; others wait at most 20 ms, then are dropped and counted.
  - `func (m *Manager) AgentStats() AgentStats` with `Received, Dropped int64; LastEventAt time.Time` (used by the Settings panel).
  - Worker order per event: upsert session (client, cwd, model, `session_title` as custom title, state from `NextState`, `started_at` on first sight, `ended_at` and `end_reason` on `SessionEnd`); for `SubagentStart`/`SubagentStop` upsert the subagent; for tool events: `ToolDirs` plus `h.Cwd` → `GitResolver.Resolve` → `UpsertAgentSessionRepo`, set the session's `repo_root`, `branch`, `worktree` from the most recent repo; `work_item` = `ExtractKey(branch)` else `ExtractKey(base(repo_root))`; `Classify` → event row (subagent tool calls increment `tool_count`); for `mcp__agentshell__*` tools, every `run_[0-9a-f]{20}` in `tool_response` → `LinkRunToAgentSession`.
  - Title: when the session is new or its title was read more than 10 minutes ago and `title_source != "custom"`, `ReadTitle(transcript_path)`.
  - Events are buffered and written with `InsertAgentEvents` every 200 ms or at 100 events.
  - After each flush, publish `events.Event{Type: "agent", Data: map[string]any{"session_ids": [...]}}`.
  - When `guardDisk()` returns `ErrDiskCritical`, activity events are dropped; state changes and milestones are kept.
  - Retention: once an hour, `PruneAgentEvents(now - retention)`, retention from setting `agent_event_retention_days` (default 90).

- [ ] **Step 1: Failing tests** (Manager with a temp store and fake git):
  - `TestIngestLifecycle`: SessionStart → UserPromptSubmit (`session_title: "AgentShell"`) → PostToolUse Bash `cd /repo && go test ./...` → Stop. Eventually: session title `"AgentShell"`, state `your_turn`, repo `/repo` with fake branch `feature/HOT-38017-x`, one `test_run` event with `work_item == "HOT-38017"`.
  - `TestIngestSubagent`: SubagentStart, two PostToolUse with `agent_id "a1"`, SubagentStop → subagent `a1` with `tool_count 2` and `stopped_at` set; events carry `agent_id "a1"`.
  - `TestIngestLinksAgentShellRun`: save run `run_0123456789abcdef0123`; PostToolUse `mcp__agentshell__run` whose response contains that id → run's `AgentSessionID` set.
  - `TestIngestNeverBlocks`: fill the queue with the worker paused (test hook); 3000 `IngestAgentEvent` calls each return within 25 ms; `Dropped > 0`; milestone events queued before activity events are all written.
  - `TestIngestDiskCriticalDropsActivity`: disk guard forced critical; an activity event and a `deploy` event → only `deploy` stored.
- [ ] **Step 2: Run** `go test ./internal/runtime -run Ingest -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** again, then `go test ./... -count=1`. Expected: PASS.
- [ ] **Step 5: Commit** ("Ingest agent hook events").

### Task 7: HTTP API

**Files:**
- Create: `internal/httpapi/agents.go`, `internal/httpapi/agents_test.go`
- Modify: `internal/httpapi/server.go` (cases `agent-events`, `agents`, `integrations` in `api`; `WithListenAddr(addr string) Option`, `WithClaudeSettingsPath(path string) Option`), `cmd/agentshell/main.go` (pass both options; settings path `~/.claude/settings.json`)

**Interfaces:**
- Consumes: `Manager.IngestAgentEvent`, `AgentStats`, store queries, Task 8 installer.
- Produces:
  - `POST /api/agent-events/claude-code`: own decoder, unknown fields allowed, body limit 16 MiB; 204 on success, 400 on invalid JSON or `Validate` error, 413 above the limit.
  - `GET /api/agents?include_ended=true&limit=N` → `{"agents": [AgentSession + "effective_state", "color"]}`; `color` is a stable index 0 to 7 from a hash of the id.
  - `GET /api/agents/{id}` → one agent; `GET /api/agents/{id}/events?cursor=&limit=` → `{"events": [...], "next_cursor": "..."}`, limit default 50, max 200.
  - Runs responses include `agent_session_id` (already through the domain field).
  - `GET /api/agents?project_id=P` keeps agents with at least one repo root inside project P's `root_path`.
  - `GET /api/agents/{id}/events/{event_id}/screenshot` serves the file at the event's `refs.screenshot` path only (no other path accepted), with the image content type; 404 when the file is gone.

- [ ] **Step 1: Failing tests:** `TestAgentScreenshotOnlyServesRecordedPath` (event with `refs.screenshot` → 200 PNG; any other id or a path query → 404), `TestAgentsProjectFilter`, `TestAgentEventEndpointAccepts` (fixture → 204 and the session appears in `GET /api/agents`), `TestAgentEventEndpointLargeBody` (5 MiB `tool_response` → 204, the stored event has no field longer than 300 characters), `TestAgentEventEndpointRejects` (missing session id → 400; 17 MiB → 413), `TestAgentsListAndEvents` (two sessions, ended one hidden unless `include_ended=true`; events paginate).
- [ ] **Step 2: Run** `go test ./internal/httpapi -run Agent -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** again, then `go vet ./... && go test ./... -count=1`. Expected: PASS.
- [ ] **Step 5: Commit** ("Serve agent sessions and the hook endpoint").

### Task 8: Hook installer

**Files:**
- Create: `internal/agents/install.go`, `internal/agents/install_test.go`
- Modify: `internal/httpapi/agents.go` (integration endpoints)

**Interfaces:**
- Produces:
  - `var HookEvents = []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "PostToolUseFailure", "Notification", "Stop", "SubagentStart", "SubagentStop", "SessionEnd"}`
  - `type HookStatus struct { Installed bool; Outdated bool; Events []string }`: `Outdated` when entries exist with an AgentShell path (`/api/agent-events/claude-code`) but a different host or port.
  - `func HookStatusOf(settingsPath, url string) (HookStatus, error)`
  - `func PlanInstall(settingsPath, url string) (before, after []byte, err error)`; `func ApplyInstall(settingsPath, url string, now time.Time) (backupPath string, err error)`; `func ApplyUninstall(settingsPath, url string, now time.Time) (backupPath string, err error)`. Missing file is treated as `{}`. Invalid JSON returns an error and writes nothing. Uninstall removes every hook entry whose URL path is `/api/agent-events/claude-code`, and empty matcher groups it leaves.
  - `GET /api/integrations/claude-code` → `{status, settings_path, stats: AgentStats}`; `POST /api/integrations/claude-code/install` `{"dry_run": true}` → `{before, after}`; `{"dry_run": false}` → `{backup}`; `POST .../uninstall` same shape. Not exposed over MCP.

- [ ] **Step 1: Failing tests:** `TestInstallMergesAndIsIdempotent` (settings with `permissions` and an existing `PreToolUse` command hook → after install both kept, nine AgentShell entries; second install leaves the file byte-identical), `TestInstallRefusesInvalidJSON`, `TestInstallCreatesBackup`, `TestUninstallRemovesOnlyAgentShell`, `TestHookStatusOutdated` (entries on port 4243 checked against 4242 → `Outdated true`).
- [ ] **Step 2: Run** `go test ./internal/agents -run 'Install|Uninstall|HookStatus' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.** Write through a temp file and rename; keep `0600` if the original had it.
- [ ] **Step 4: Run** again, plus an httpapi test `TestClaudeCodeIntegrationDryRunThenApply` on a temp settings path.
- [ ] **Step 5: Commit** ("Install Claude Code hooks with a shown diff").

### Task 9: MCP `list_agents`

**Files:**
- Modify: `internal/mcpserver/server.go`, `internal/mcpserver/types.go`, `internal/mcpserver/server_test.go`

**Interfaces:**
- Produces: tool `list_agents` (read-only) with input `{include_ended?: bool, limit?: int}` → `GET /api/agents`. Description: who works on what now: title, state, branch, work item, last activity.

- [ ] **Step 1: Failing test** `TestListAgentsTool` against a fake daemon: query parameters forwarded, result passed through.
- [ ] **Step 2: Run** `go test ./internal/mcpserver -run ListAgents -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement** with `addTool` and `readOnly`, as `list_runs` does.
- [ ] **Step 4: Run** again. Expected: PASS.
- [ ] **Step 5: Commit** ("Let agents list other agents").

### Task 10: Agents page and Claude Code settings

**Files:**
- Create: `web/src/agents.tsx`, `web/src/agents.test.tsx`, `web/e2e/agents.spec.ts`
- Modify: `web/src/types.ts` (`AgentSession`, `AgentEvent`, `ClaudeCodeIntegration`), `web/src/api/client.ts` and `web/src/api/demo.ts` (`listAgents(includeEnded)`, `agentEvents(id, cursor)`, `claudeCodeIntegration()`, `installClaudeCodeHooks(dryRun)`, `uninstallClaudeCodeHooks(dryRun)`; subscribe to the `agent` SSE type), `web/src/workspace.ts` (`AppPage` gains `'agents'`), `web/src/App.tsx` (nav item "Agents" right after Dashboard with a count of non-ended agents; page; Settings panel "Claude Code")

**Interfaces:**
- Produces: `AgentsPage({ agents, onOpen })`, `AgentDetail({ agent, events })`, `ClaudeCodeSettings({ api })`.
- Layout, from the agreed mockups: one row per conversation with a color dot (palette of 8, index from the API `color`), title (or short id and folder when empty), client, short id (first 8 characters), branch of the latest repo (other repos in a tooltip), effective state text (`çalışıyor`, `onay bekliyor`, `sırada sende · 2 sa`, `uykuda`, `bitti`), last activity, work item key; subagents nested below with type and tool count. Filters: Aktif, Onay bekleyen, Biten. Clicking a row opens the detail: milestones newest first grouped by day, consecutive activity collapsed into one line ("126 okuma ve düzenleme · 1 sa 40 dk"), screenshots as links.
- Settings › Claude Code: status (installed, outdated, not installed), events received in the last hour, "Install" shows the before/after diff in a modal and applies only on confirm; "Uninstall" the same.
- The workspace selector filters the page through `project_id`.
- Demo data: three conversations matching the mockup (working, needs approval, ended) with a few events each.

- [ ] **Step 1: Failing tests:** Vitest `agents.test.tsx` (state labels; empty title falls back to short id and folder; activity collapsing of 3 consecutive events into one row); Playwright `agents.spec.ts` (nav shows Agents with count 2; the "Onay bekleyen" filter shows one row; opening a conversation shows the "Stage'e deploy etti" milestone; Settings › Claude Code Install opens a diff and Cancel writes nothing in demo).
- [ ] **Step 2: Run** `cd web && npm test` and the Playwright spec. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `npm run build && npm test` and the full Playwright suite. Expected: PASS except the two known failures.
- [ ] **Step 5: Commit** ("Show agent conversations and the Claude Code hook settings"), including the rebuilt `web/dist`.

### Task 11: Live verification

- [ ] **Step 1:** Rebuild and restart the server only when no other session's Run is active.
- [ ] **Step 2:** Show the user the install diff from Settings › Claude Code; install only after the user's yes.
- [ ] **Step 3:** In two conversations on different branches, run a test, start a stack, open a Playwright session. Check on the Agents page: titles match the Claude Code session list, states change (working → your turn), milestones appear, the run started through AgentShell shows its conversation on the Runs page.
- [ ] **Step 4:** Stop the server for 30 seconds while a conversation works; confirm the conversation is not slowed and the session resumes afterwards.
- [ ] **Step 5:** Report results; record redacted fixtures for any classifier gap found.

Result (2026-12-09): hooks, titles, run linking, subagents and fail-open passed. Hooks written into `settings.json` were lost when the file was rewritten to an older copy, which led to Phase 1b. Gaps: no `model` on `SessionStart`, `test_run` matched inside quoted text, browser calls to a local API counted as `browser_test`.

---

# Phase 1b: Opt-in tracking and the plugin

Spec sections: "Tracking a conversation", "Claude Code plugin", and the plugin facts under "Facts this design relies on".

**Global constraints added for 1b**

- AgentShell never writes `~/.claude/settings.json` to install anything. Plugin install, enable, update and uninstall go through the `claude plugin` CLI. The only remaining write is removing old AgentShell hook entries, after the user confirms a shown diff (existing `PlanUninstall`/`ApplyUninstall`).
- Untracked conversations: nothing stored, nothing logged, no git or transcript reads. The `prompt` field is decoded only to compare it with the two commands and is dropped right after.
- No new Go or npm dependencies (no fsnotify: poll file mtime).
- Real redacted payloads to use as fixtures: `.superpowers/sdd/2026-12-09-work-tracking/fixtures/` (`session_start_startup.json`, `session_start_resume.json`, `user_prompt_submit_track.json`); copy them into `internal/agents/testdata/`.

### Task 12: Tracking gate, track and untrack

**Files:** `internal/store/store.go`, `internal/store/agents.go` (+ tests), `internal/domain/agents.go`, `internal/agents/hook.go`, `internal/agents/title.go`, `internal/runtime/agents.go` (+ tests), `internal/httpapi/agents.go` (+ tests)

**Interfaces:**
- Store: `agent_sessions` gains `tracked INTEGER NOT NULL DEFAULT 1`, `tracked_at`, `untracked_at` (existing rows stay tracked). `SetAgentTracking(ctx, sessionID string, tracked bool, at time.Time) error`, `TrackedAgentSessionIDs(ctx) ([]string, error)`.
- `agents.TrackCommand(prompt string) (action string, ok bool)`: `"track"` or `"untrack"` when the trimmed prompt is `/agentshell:track` or `/agentshell:untrack`, alone or followed by a space.
- Runtime: an in-memory tracked set loaded at start. `IngestAgentEvent` first handles a track command (set updated at once, row created or updated from the same event), then drops events of untracked sessions before queueing (counter `ignored`). Returns the text for the hook response.
- HTTP: the hook endpoint answers a track or untrack command with `200` and `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"AgentShell: bu sohbet takibe alındı · <short id>"}}` (untrack: "takipten çıkarıldı"); everything else keeps `204`. Check the Claude Code hooks docs for the exact `http` response format before coding. `POST /api/agents/{id}/track` and `/untrack` for known rows.
- `agents.ReadTranscriptFacts(path) (title, source, model string)` replaces `ReadTitle`; model is the `message.model` of the last assistant line in the tail.
- `AgentStats` adds `Ignored` and `Tracked`.

- [ ] **Step 1: Failing tests:** `TestTrackCommand` (exact, with arguments, other text, leading spaces); `TestUntrackedEventsStoreNothing` (tool events of an unknown session: no session row, no event, `ignored` counts); `TestTrackThenUntrackThenTrack` (history kept, events between untrack and track dropped); `TestSubagentFollowsParentTracking`; `TestTrackResponseBody` (httpapi: 200 and the JSON above for the real fixture, 204 otherwise); `TestReadTranscriptFactsModel`; `TestPromptNeverStored` (a tracked session's normal prompt appears nowhere in the DB).
- [ ] **Step 2: Run** `go test ./internal/... -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** again. Expected: PASS.

### Task 13: Embedded plugin, install, repair, uninstall

**Files:** create `internal/claudeplugin/` (`plugin.go`, `cli.go`, `repair.go`, templates under `internal/claudeplugin/template/` with `//go:embed`, tests); modify `internal/agents/install.go` (keep only status and removal of old hook entries), `cmd/agentshell/main.go`.

**Interfaces:**
- `WritePlugin(dir, hookURL, version string) error`: marketplace `agentshell-local` with plugin `agentshell`; `hooks/hooks.json` with the nine events and the hook entry; `commands/track.md` and `commands/untrack.md` (Turkish descriptions; body asks the model to repeat AgentShell's note in one line, or to say AgentShell could not be reached when there is none, and to do nothing else).
- `type CLI interface { Run(ctx context.Context, args ...string) (output string, err error) }` with an exec implementation that finds `claude` through the user's login shell and records each call as a visible AgentShell task Run; a fake for tests.
- `Install`, `Uninstall`, `Enable`, `Update` issue exactly: `plugin marketplace add <dir>` then `plugin install agentshell@agentshell-local --scope user`; `plugin uninstall agentshell@agentshell-local --scope user` then `plugin marketplace remove agentshell-local`; `plugin enable agentshell@agentshell-local --scope user`; `plugin marketplace update agentshell-local` then `plugin update agentshell@agentshell-local --scope user`.
- `Status(home string) PluginStatus`: CLI found and version, installed (from `~/.claude/plugins/installed_plugins.json`), enabled (`settings.json` `enabledPlugins`: missing, true or false), installed version vs AgentShell version (outdated), old hook entries present.
- Repair: a setting `claude_plugin_repair` (default off). A goroutine polls `settings.json` mtime every 2 s; on change, when installed and the entry is missing (not `false`), it calls `Enable` after a 2 s debounce, at most once a minute, and keeps the last 20 results in memory (time, ok, message).

- [ ] **Step 1: Failing tests** on a temporary `HOME` with the fake CLI: `TestWritePluginContent` (port in hook URL, nine events, version), `TestInstallCommandLines`, `TestUninstallCommandLines`, `TestRepairOnMissingEntry`, `TestNoRepairWhenFalse`, `TestRepairDebounceAndRateLimit`, `TestRepairOffByDefault`, `TestStatusOutdated`, `TestStatusCLIMissing`.
- [ ] **Step 2: Run** `go test ./internal/claudeplugin -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** again. Expected: PASS.

### Task 14: Settings, Agents page and classifier fixes

**Files:** `internal/httpapi/agents.go` (+ tests), `internal/agents/classify.go` (+ tests), `internal/mcpserver` (status tool text only if it mentions hooks), `web/src/agents.tsx`, `web/src/agents.test.tsx`, `web/src/api/*`, `web/src/types.ts`, `web/e2e/agents.spec.ts`, `web/dist`.

**Interfaces:**
- `GET /api/integrations/claude-code` → `{plugin: PluginStatus, repair: {enabled, recent}, stats}`; `POST .../install` and `.../uninstall` take `{"confirm": true}` (without it they return the list of actions that would run); `PUT .../repair {"enabled": bool}`; `POST .../remove-old-hooks` keeps the dry-run and sha256 confirm of today's uninstall.
- Settings › Claude Code: status lines, Install (shows the actions, confirm), Uninstall, the repair toggle with the last repairs, and when old hook entries exist a "Eski kancaları kaldır" button with the diff. Agents page: empty state "Takip etmek istediğin sohbete `/agentshell:track` yaz"; in the drawer a "Takibi bırak" button.
- Classifier: test runners match only at the start of a command or after `&&`, `||`, `;`, `|`, not inside quotes; browser calls whose URL host is `127.0.0.1` or `localhost` are `activity`.

- [ ] **Step 1: Failing tests:** Go for the endpoints and the two classifier rules (`printf "... go test ..."` is activity; `cd x && go test ./...` is `test_run`; `browser_navigate` to `http://127.0.0.1:4242/api/agents` is activity); Vitest for the empty state, install confirm and repair toggle; Playwright for Settings install confirm in demo.
- [ ] **Step 2: Run** the Go, Vitest and Playwright suites. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go vet ./...`, `go test ./... -count=1`, `npm run build`, `npm test`, Playwright. Expected: PASS except the two known failures.

### Task 15: Live verification 1b

- [ ] **Step 1:** Rebuild and restart when no other session's Run is active. Uninstall the hand-made test plugin (`agentshell@agentshell-local` 0.0.x) through the new Uninstall, then Install from Settings after the user's yes.
- [ ] **Step 2:** In a new conversation type `/agentshell:track`: the reply shows AgentShell's note; the conversation appears with title and model. Another new conversation without the command stays invisible and `ignored` grows.
- [ ] **Step 3:** With repair on (user's yes), overwrite `settings.json` with the pre-install backup; confirm the repair log entry and that a conversation opened afterwards loads the plugin.
- [ ] **Step 4:** `/agentshell:untrack` stops recording; history stays.

---

# Phase 2: Work items and timeline (task level)

Planned in detail after Phase 1 ships, against real event data.

1. **Work item tables and board membership.** `work_items`, `work_item_links`, `work_item_transitions`; items from note file names in `work_notes_dir/maddeler` (default `~/notes/takip/maddeler`, `arsiv` excluded), plus keys linked by non-dormant conversations; Done items in a collapsed "Tamamlananlar" for 30 days.
2. **Link resolver.** Precedence explicit > branch > worktree > commit > mention; explicit links re-attribute the session's unattributed events; roll-up to a parent on the board.
3. **Observed Jira data.** Parse transition tool inputs and issue reads (`key`, `summary`, `status`, `parent`) into `work_items` and `work_item_transitions` with `source = observed`; fixtures from `weg-jira`.
4. **Timeline API and MCP.** `GET /api/work-items`, `/{key}`, `/{key}/timeline`, `PUT /api/agents/{id}/work-item`, `PUT /api/work-items/{key}`; MCP `list_work_items`, `get_work_item`, `get_work_item_timeline`, `link_work_item` (matched through the same call's `PostToolUse`).
5. **Board and item page.** Mockups `sidebar.html` and `timeline-v4.html`; sidebar badge counts items waiting for the user; "Maddeye bağla" on unlinked conversations.

# Phase 3: Connectors and notes (task level)

1. **Jira connector.** Settings: base URL, token as a secret; every 5 minutes status, assignee, due, epic, parent, flag, "is blocked by" links and changelog for board items; JQL `work_item_jql` default "assigned to me and not Done".
2. **GitLab connector.** MR state, approvals and pipelines for MRs seen in events.
3. **Phase map and blocked.** `work_item_phase_map` setting seeded with HOT statuses; blocked reason from the blocking issue or the user's text.
4. **Notes.** Read-only "Açık konular", "Fark", "Sıradaki" from the item's note, with a NoteDiscovery link.
