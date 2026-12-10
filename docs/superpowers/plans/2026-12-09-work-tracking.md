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

# Phase 2: Work items and timeline

Spec sections: "Model" (`work_items`, `work_item_links`, `work_item_transitions`), "Work item linking", "Which items are on the board", "Phases and blocked", "Observed Jira data (Phase 2)", "Surfaces". Mockups: `.superpowers/brainstorm/79771-1796797408/content/sidebar.html` (board) and `timeline-v4.html` (item page); read both before Task 20.

**What the Phase 1 data showed (2026-12-09), and the rulings it forces**

- A conversation that only read files in `~/projects/hotel` was linked to HOT-41156, because that shared checkout happened to be on another item's branch. **Ruling:** a repo's branch and worktree count for linking only when the conversation *wrote* in that repo (see Task 17). Reads, greps and `cd` do not link.
- Conversation titles often carry the key ("HOT-38017 Misafir badge MR'ları", "… HOT-40093 alt bölge …"). **Ruling:** a key in the title is a link source, ranked right after explicit. This adds `title` to the spec's precedence list; the spec is updated in the same commit as Task 17.
- `git commit -F <file>` leaves `refs.message` empty, so commit linking had nothing to read. **Ruling:** when the message is empty, parse the `[<branch> <sha>] <subject>` line of the commit output.
- `jira_transition_issue` takes only `issue_key` and `transition_id`; the target status name is only in an earlier `jira_get_transitions` response. **Ruling:** remember that mapping per conversation for one hour; without it, record the transition with an unknown target.
- The status-to-phase map is a Phase 3 *setting*, but the Phase 2 board needs groups. **Ruling:** Phase 2 ships the default map as code (spec values); Phase 3 adds the Settings editor.

**Global constraints added for Phase 2**

- Only tracked conversations take part. Nothing in Phase 2 reads data of untracked conversations.
- The notes folder is read-only for AgentShell: file names and the first `# ` heading only, never other content (Phase 3 reads sections).
- Jira data is parsed only from agents' own `jira_get_issue`, `jira_get_transitions` and `jira_transition_issue` calls (any MCP server whose name contains `jira`). Personal fields (assignee, creator, reporter, watchers, visibility lists, comments) are never stored in Phase 2.
- MCP `tool_response` may arrive as a JSON object, a JSON string, or an array of `{"type":"text","text":...}` blocks; decoders accept all three. The real shape is confirmed in Task 21.
- Fixtures: `.superpowers/sdd/2026-12-09-work-tracking/fixtures/post_tool_use_jira_*.json` (redacted real `weg-jira` responses; personal fields removed). Copy into `internal/agents/testdata/`.
- Timeline rows read `agent_events.work_item` and `work_item_transitions` only.
- No new dependencies. English identifiers, Turkish UI copy and summaries.

**Review Focus for Phase 2**

1. **Shared checkout** (two conversations read in `~/projects/hotel` on someone else's branch): neither is linked by branch; the one that commits is. Test in Task 17.
2. **A note renamed or moved to `arsiv`** while AgentShell runs: the item leaves the board on the next scan; its links and timeline stay reachable by key. Test in Task 16.
3. **Jira responses in all three shapes, or not JSON at all** (truncated text, an error string): nothing is stored, no panic. Test in Task 18.
4. **A long-lived item with thousands of events**: the timeline pages by cursor and the board query stays one round trip per request, not per item. Test in Task 19.
5. **A conversation moving between items** (title key changes, then an explicit link, then cleared): link time ranges close and open correctly and old events keep their item. Test in Task 17.

### Task 16: Work item store and board membership

**Files:** `internal/domain/workitems.go` (new), `internal/store/store.go`, `internal/store/workitems.go` (new, + tests), `internal/workitems/notes.go` (new, + tests), `internal/workitems/phase.go` (new, + tests)

**Interfaces:**
- Tables:
  - `work_items`: `key` PK, `title`, `title_source` (`note`, `observed`, `manual`), `status`, `status_category` (`todo`, `in_progress`, `done`, empty), `issue_type`, `parent_key`, `priority`, `blocked` bool, `blocked_reason`, `hidden` bool, `in_notes` bool, `note_name`, `source` (`observed`, `manual`, `note`), `status_changed_at`, `updated_at`.
  - `work_item_links`: `id`, `session_id`, `key`, `source` (`explicit`, `title`, `branch`, `worktree`, `commit`, `mention`), `from`, `to` (null while open). One open link per session.
  - `work_item_transitions`: `id`, `key`, `at`, `from_status`, `to_status`, `actor` (conversation short id or empty), `source` (`observed`, `manual`).
- Store: `UpsertWorkItem`, `WorkItem(key)`, `WorkItems(filter)`, `SetWorkItemNotes(keys map[string]string /*key→note name*/)` (sets `in_notes` for these, clears it for the rest), `InsertWorkItemTransition`, `WorkItemTransitions(key)`, `OpenWorkItemLink(sessionID, key, source, at)` (closes the previous open link), `CurrentWorkItemLink(sessionID)`, `WorkItemLinks(key)`.
- `workitems.ScanNotes(dir string) (map[string]NoteItem, error)`: files `<KEY> <words>.md` directly in `dir` (subfolders such as `arsiv` ignored); key by `agents.DefaultKeyPattern` at the start of the name; title from the first line starting `# ` with the leading key and a `·` separator removed, else the words of the file name. Reads at most the first 4 KiB of each file.
- A scanner goroutine re-scans when the folder's mtime changes, checked every 60 s. Setting `work_notes_dir`, default `~/notes/takip/maddeler`; a missing folder means no note items and no error.
- `workitems.PhaseOf(status, category string) Phase` with the spec's default map: Development, In Development, In Progress → `development`; Code Review → `review`; Testing → `testing`; UAT, Ready for Deployment, Control, W4D → `uat`; Done, Closed → `live`; unknown → by category (`todo` → `todo`, `in_progress` → `development`, `done` → `live`). Plus `blocked` from the item flag.
- `workitems.Board(now)` membership: items with `in_notes`, plus keys with an open link from a tracked, non-dormant session, minus `hidden`; items in `live`/done stay in "Tamamlananlar" for 30 days after `status_changed_at`.

- [ ] **Step 1: Failing tests:** `TestScanNotesTakesKeyAndHeading` (fixture folder with `HOT-38017 Yatak Tipi ve Adedi.md` whose first heading is `# HOT-38017 · Otelde yatak tipi ve adedi seçimi (Wegsuite)` → title "Otelde yatak tipi ve adedi seçimi (Wegsuite)"; `PoC Simplify.md` ignored; `arsiv/HOT-1 X.md` ignored); `TestScanNotesRenameAndArchive`; `TestPhaseOfDefaultMap`; `TestBoardMembership` (note item, linked item, hidden item, done item 29 and 31 days old); `TestOpenLinkClosesPrevious`.
- [ ] **Step 2: Run** `go test ./internal/store ./internal/workitems -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** again. Expected: PASS.

### Task 17: Link resolver

**Files:** `internal/workitems/links.go` (new, + tests), `internal/runtime/agents.go` (+ tests), `internal/agents/classify.go` (commit subject), `internal/store/agents.go` (`agent_session_repos.wrote_at`), `docs/superpowers/specs/2026-12-09-work-tracking-design.md` (precedence list: add `title`, add the "wrote in the repo" rule)

**Interfaces:**
- `agent_session_repos` gains `wrote_at`. A tool call *writes* in a repo when it is `Edit`, `Write` or `NotebookEdit` with a `file_path` inside it, or a Bash / AgentShell `run` whose command, in the resolved repo, runs `git commit|push|checkout|switch|merge|rebase|cherry-pick|tag|worktree add`, or the event kind is `commit`, `push`, `tag` or `mr`.
- `workitems.Resolve(in ResolveInput) (key, source string)`, pure. `ResolveInput{Explicit string; Title string; Repos []RepoFact /*root, branch, worktree folder, wroteAt, lastSeenAt*/; LastCommitMessage string; JiraReads map[string]int /*last hour*/}`. Precedence: explicit, title, branch of the most recently *written* repo, its worktree folder, last commit message, mention (most read key in the last hour, ties by most recent). Empty when nothing matches.
- Runtime: after each processed event, recompute; when the result differs from `CurrentWorkItemLink`, `OpenWorkItemLink`. `agent_sessions.work_item` mirrors the open link; new events take it. `session.WorkItem = workItemFor(focus)` is removed.
- Explicit links: `SetExplicitWorkItem(sessionID, key)` opens an explicit link and runs `UPDATE agent_events SET work_item=? WHERE session_id=? AND work_item=''`; key `""` clears explicit and falls back to the resolver.
- Classifier: for `commit` with an empty message, read the subject from `^\[(\S+) [0-9a-f]+\] (.*)$` in the output.
- Mention links show "tahmini" in the UI (`source == "mention"`).

- [ ] **Step 1: Failing tests:** `TestResolvePrecedence` (table, one row per source); `TestSharedCheckoutReadDoesNotLink` (Read in a repo on `feature/HOT-41156-x` → no link; Edit there → HOT-41156); `TestTitleKeyWins` (title "HOT-38017 Misafir badge" and a written repo on HOT-40499 → HOT-38017); `TestExplicitReattributesEmptyEvents` (events with `""` move, events with another key stay); `TestLinkRangesAcrossChanges`; `TestCommitSubjectFromOutput` (`[feature/HOT-1-x a1b2c3d] HOT-1: fix` → message "HOT-1: fix").
- [ ] **Step 2: Run** `go test ./internal/... -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement**, and update the spec's precedence list in the same change.
- [ ] **Step 4: Run** again. Expected: PASS.

### Task 18: Observed Jira data

**Files:** `internal/workitems/jira.go` (new, + tests), `internal/agents/classify.go` (`jira_transition` summary), `internal/runtime/agents.go` (+ tests)

**Interfaces:**
- `workitems.ParseJiraIssue(resp json.RawMessage) (JiraIssue, bool)`: `key`, `fields.summary`, `fields.status` (string, or object with `name`), `fields.issuetype` (string or object), `fields.parent.key` with `fields.parent.fields.summary`, `.status.name`, `.status.statusCategory.key`, `.issuetype.name`. Category keys map `new` → `todo`, `indeterminate` → `in_progress`, `done` → `done`. Nothing else is read.
- `workitems.ParseJiraTransitions(resp) map[string]JiraStatus` (`transition id` → `to.name`, `to.statusCategory.key`).
- Runtime, for tracked sessions only: `jira_get_issue` upserts the issue and its parent with `source = observed` (title, status, category, issue type, parent key); a status change also inserts a transition (`actor` empty: observed, not caused by this conversation). `jira_get_transitions` stores the map in memory per session for one hour. `jira_transition_issue` with `ok` inserts a transition with `actor` = conversation short id and `to` from the map (or empty), updates the item status when known, and the event becomes kind `jira_transition` with summary "Jira: <from> → <to>" or "Jira geçişi yapıldı" when unknown.
- Every `jira_get_issue` read also feeds the mention counter used by Task 17.
- An item with `title_source = note` keeps its note title; observed titles fill only empty or observed titles.

- [ ] **Step 1: Failing tests** with the three fixtures, each in all three response shapes (object, JSON string, content blocks): `TestParseJiraIssueAndParent`, `TestParseJiraTransitions`, `TestTransitionUsesRememberedMap`, `TestTransitionWithoutMapIsUnknown`, `TestJiraGarbageStoresNothing` (plain text, truncated JSON, `{"error":...}`), `TestNoPersonalFieldsStored` (assignee name from the original response appears nowhere in the DB).
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run.** Expected: PASS.

### Task 19: Work item API and MCP tools

**Files:** `internal/httpapi/workitems.go` (new, + tests), `internal/httpapi/server.go`, `internal/store/workitems.go`, `internal/mcpserver/*` (+ tests), `internal/runtime/agents.go` (`link_work_item` matching)

**Interfaces:**
- `GET /api/work-items?project_id=` → `{groups: [{id, label, items: [BoardItem]}], unlinked: [AgentView]}`. Groups in order: `blocked` "Bloklu", `development` "Geliştirme · Code Review" (development and review), `testing` "Testing", `uat` "UAT · Canlıda", `todo` "Yapılacak", `done` "Tamamlananlar" (collapsed in UI). `BoardItem{key, title, status, phase, parent_key, children []string, last_milestone {at, summary, kind, ok}, conversations [{id, title, short_id, state, color, child_key}], waiting_reason, quiet_since}`. Roll-up: a linked key whose `parent_key` is on the board shows under the parent with `child_key`. One store query per request for items and one for open links plus last milestones, not per item.
- `GET /api/work-items/{key}` → item, conversations (with subagents and branch), phase durations from transitions.
- `GET /api/work-items/{key}/timeline?cursor=&session=&limit=` → newest first: events with `work_item` in {key, children} and transitions of those keys, merged by time, cursor `(at, id)`.
- `PUT /api/agents/{id}/work-item {"key": "HOT-1" | ""}` (explicit link or clear); `PUT /api/work-items/{key}` `{blocked?, blocked_reason?, hidden?, title?}` (`title` sets `title_source = manual`).
- Waiting reasons (v1, generic): a linked conversation in `needs_approval` → "Onay bekleyen chat"; latest `deploy` or `test_run` of the item failed → "Son test düştü" / "Son deploy düştü"; `blocked` → the reason text; open item whose conversations are all dormant for 2 days → "2 gündür sessiz". The sidebar badge counts items with a reason.
- Setting `work_item_url_template` (default empty; example `https://jira.example.com/browse/{key}`); when set, the API returns `url` per item.
- MCP: `list_work_items` (board summary), `get_work_item(key)`, `get_work_item_timeline(key, limit)` (milestones and transitions only, no activity), `link_work_item(key)`. The bridge does not know its session, so `link_work_item` only answers "Bağlantı isteği alındı; bu sohbet AgentShell'de takipteyse maddeye bağlanır." and the ingest makes the explicit link from the same call's `PostToolUse` (`tool_name` ends with `__link_work_item`, server contains `agentshell`, `tool_input.key`).

- [ ] **Step 1: Failing tests:** `TestBoardGroupsAndRollUp`, `TestBoardQueryCount` (100 items, bounded query count), `TestTimelineMergesTransitionsAndPages`, `TestTimelineSessionFilter`, `TestExplicitLinkEndpoint`, `TestWaitingReasons`, `TestLinkWorkItemFromPostToolUse` (tracked links; untracked does nothing), MCP tool tests against a fake daemon.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run.** Expected: PASS.

### Task 20: Work items board and item page

**Files:** `web/src/workitems.tsx` (new), `web/src/workitems.test.tsx` (new), `web/e2e/workitems.spec.ts` (new), `web/src/types.ts`, `web/src/api/client.ts`, `web/src/api/demo.ts`, `web/src/workspace.ts` (`AppPage` gains `'work-items'`), `web/src/App.tsx` (nav "Work items" right before Agents with the waiting count; routes), `web/src/agents.tsx` (drawer "Maddeye bağla"), `web/dist`

**Interfaces:**
- Board, as `sidebar.html`: groups with counts; each row: key and title, last milestone with relative time, conversation dots with state, the orange waiting text; "Maddesiz chat'ler" at the bottom with "maddeye bağla"; "Tamamlananlar" collapsed. Clicking a row opens the item page.
- Item page, as `timeline-v4.html`: header (key · title, status, "Jira'da aç" when `url`); phase bar with time spent in each phase; one row per conversation (title, client, short id, repo · branch, state, subagents nested; clicking filters the timeline, clicking again clears); timeline grouped by day ("Bugün", "Dün", date), newest first, each conversation's rows with its color bar and its title only when the speaker changes; transitions blue with a dotted bar; consecutive activity collapsed into one line ("Başladı · 126 okuma ve düzenleme", expandable "göster"); child-key rows show the child key.
- "Maddeye bağla": a small dialog with a key input, suggestions from board items, and "Bağlantıyı kaldır" when explicit.
- Demo data matching the two mockups (HOT-38017 with three conversations and the listed milestones; board with the five groups).

- [ ] **Step 1: Failing tests:** Vitest (group order and counts, speaker change shows title once, activity collapsing, transition styling class, conversation filter toggles, phase bar durations); Playwright (nav shows Work items with the waiting count; board → item page; filtering by a conversation; "maddeye bağla" moves a conversation out of "Maddesiz chat'ler" in demo).
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `npm run build`, `npm test`, Playwright. Expected: PASS except the two known failures.

### Task 21: Live verification (Phase 2)

- [ ] **Step 1:** Rebuild and restart when no other session's Run is active.
- [ ] **Step 2:** Board shows the notes' items with their headings, and tracked conversations under the right items (title key, a written repo's branch), with the shared-checkout conversation not mislinked.
- [ ] **Step 3:** In a tracked conversation: read a Jira issue, list transitions; confirm the item's status, parent and the observed shape of MCP `tool_response`. Do not transition a real issue for testing without the user's explicit request.
- [ ] **Step 4:** "Maddeye bağla" from the board re-attributes earlier events; `link_work_item` from a conversation links it.
- [ ] **Step 5:** Item page of an item with real activity matches what happened; report gaps with redacted fixtures.

# Phase 2b: Item record

Spec section "Item record (Phase 2b)". Global Constraints above apply. Additional constraints:

- Item text fields are stored as given (Markdown); the web renders Markdown without raw HTML (no `dangerouslySetInnerHTML` on agent or note text).
- `update_work_item` never stores personal data it did not receive as an argument; nothing from Jira is copied into the new fields automatically.
- The notes directory is only read, never written, and only by the import and the existing scanner.
- Review Focus additions: (6) a conversation writes the same text twice: no second update row; (7) import run twice: second run changes nothing; (8) a note without frontmatter, without "Linkler" or with a malformed table imports what it can and reports the rest; (9) a field cleared with "" shows as a change from text to empty; (10) a re-tracked conversation with a key in its title links within the track call.

### Task 22: Item record store and the re-track link fix

**Files:** `internal/store/store.go` (columns, two tables), `internal/store/workitems.go` (+ tests), `internal/domain/workitems.go`, `internal/runtime/agents.go` (+ tests)

**Interfaces:**
- Columns on `work_items`: `status_note`, `next_step`, `blocked_by`, `open_points`, `details` (TEXT NOT NULL DEFAULT '').
- Tables `work_item_refs` and `work_item_updates` as in the spec.
- `domain.WorkItemRef{Key, URL, Label, Kind, Note, AddedAt, SessionID}`, `domain.WorkItemFieldChange{Field, Before, After}`, `domain.WorkItemUpdate{ID, Key, At, SessionID, Source, Changes, Summary}`.
- `domain.WorkItemRecordPatch` with pointer fields for title, status_note, next_step, blocked, blocked_reason, blocked_by, open_points, details, plus `AddRefs []WorkItemRef`, `RemoveRefs []string` (URLs).
- `Store.ApplyWorkItemRecord(ctx, key string, patch WorkItemRecordPatch, source, sessionID string, at time.Time) (domain.WorkItemUpdate, changed bool, err error)`: one transaction; creates the item with source `manual` when absent (`imported` when source is `import`); computes changes against stored values; for source `import` only fills empty fields; writes one update row only when something changed; summary "<Alanlar> güncellendi" with Turkish labels (Başlık, Durum, Sıradaki, Blokaj, Kim blokluyor, Açık konular, Ayrıntılar, Linkler); `blocked_by` non-empty sets `blocked`.
- `Store.WorkItemRefs(ctx, key)`, `Store.WorkItemUpdates(ctx, key, before time.Time, limit int)`, `Store.SetWorkItemUpdateSession(ctx, id int64, sessionID string)` (only when the row's session is empty).
- Runtime: a track command for an existing session calls `recompute` immediately after the tracked set changes.

- [ ] **Step 1: Failing tests:** `TestApplyRecordCreatesItemAndUpdate`, `TestApplyRecordNoChangeNoRow`, `TestApplyRecordClearField`, `TestApplyRecordRefsUpsertAndRemove`, `TestImportSourceFillsOnlyEmpty`, `TestBlockedByImpliesBlocked`, `TestRetrackLinksTitleKeyAtOnce` (session with title "HOT-38017 x", untracked, then track command: `work_item` is HOT-38017 before any tool event).
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go vet ./... && go test ./... -count=1`. Expected: PASS.

### Task 23: API, MCP `update_work_item`, attribution and timeline

**Files:** `internal/httpapi/workitems.go` (+ tests), `internal/mcpserver` (tool + tests), `internal/agents/classify.go` (+ tests), `internal/runtime/links.go` or `agents.go` (+ tests), `internal/store/workitems.go` (timeline merge)

**Interfaces:**
- `GET /api/work-items/{key}` adds `record` (the five fields), `refs`, and `updates` (latest 20).
- `PUT /api/work-items/{key}` accepts the record fields, `add_refs`, `remove_refs` alongside the existing manual fields; writes with source `user`.
- `POST /api/work-items {key, title}` creates a manual item (409 when it exists and is not hidden; a hidden one is unhidden). Key format as the existing resolver accepts.
- MCP `update_work_item` with the spec's arguments; returns the item's record, refs and `update_id` (0 when nothing changed) as JSON text. Description in Turkish tells the agent to call `get_work_item` first and to write short Turkish texts.
- `get_work_item` includes record and refs.
- Ingest: a successful `PostToolUse` of `mcp__agentshell__update_work_item` in a tracked session reads `update_id` from `tool_response` (object, JSON string or content blocks), calls `SetWorkItemUpdateSession`, and, when the session has no work item, links it explicitly to `tool_input.key`. The event's kind is `item_update` and its summary the update's summary.
- Timeline (`GET .../timeline`): update rows merged by time with events and transitions, as entries `{type: "update", at, session (id, title, color) or null, source, summary, changes}`; the `session` filter applies to them.

- [ ] **Step 1: Failing tests:** `TestPutRecordWritesUserUpdate`, `TestPostWorkItemCreates`, `TestMCPUpdateWorkItemReturnsUpdateID`, `TestUpdateEventAttributesSession`, `TestUpdateEventLinksUnlinkedSession`, `TestUpdateEventUntrackedIgnored`, `TestTimelineMergesUpdates`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** Go verification. Expected: PASS.

### Task 24: Import from notes and board membership

**Files:** `internal/workitems/importnotes.go` (+ tests with fixtures copied from two real notes, redacted), `internal/httpapi/workitems.go`, `internal/workitems/board.go`, `internal/store/workboard.go`, `cmd/agentshell/main.go` (scanner gated)

**Interfaces:**
- `workitems.ParseNoteRecord(name string, body []byte) (key string, patch domain.WorkItemRecordPatch, warnings []string)` following the spec's import rules; warnings in Turkish name what was skipped.
- `POST /api/work-items/import-notes`: `{"dry_run": true}` returns `[{key, title, fields: [...], refs: n, warnings: [...]}]`; `{"confirm": true}` applies with source `import` and sets `work_notes_import_done`. Neither writes the notes.
- Board membership per spec: items with source `manual` or `imported`, not hidden; notes membership only while `work_notes_import_done` is unset. Card adds `status_note` first line and `blocked_by`.

- [ ] **Step 1: Failing tests:** `TestParseNoteRecordFull`, `TestParseNoteRecordNoLinks`, `TestParseNoteRecordMalformedTable`, `TestImportTwiceNoChange`, `TestBoardAfterImportIgnoresNotes`, `TestDryRunWritesNothing`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** Go verification. Expected: PASS.

### Task 25: Item page record, editing, board and import UI

**Files:** `web/src/workitems.tsx`, `web/src/api/{types,client,demoWork}.ts`, `web/e2e/workitems.spec.ts`, Settings › Claude Code or the board header for import, `web/dist`

**Interfaces / behavior:**
- Item page, under the header: "Durum", "Sıradaki", "Kim blokluyor" (with reason), "Linkler" table (label as link, kind, "ne işe yarıyor"; local paths as code text), "Açık konular", "Ayrıntılar" (Markdown, no raw HTML). Each section has "Düzenle" (textarea, Kaydet / Vazgeç); links have add and remove. Empty sections show a one-line hint: "Sohbetten 'maddenin güncel halini AgentShell'e yaz' diyebilirsin."
- Timeline shows update rows per spec, expandable to before/after.
- Board: "+ Madde" (key, title); cards show the Durum line; Bloklu cards show "Kim blokluyor".
- Import: board header button "Notlardan içe al" while `work_notes_import_done` is unset: dry-run list in a dialog, then "İçe al". Hidden after import.
- Demo data covers record, refs and updates.

- [ ] **Step 1: Failing tests** (vitest for Markdown rendering without raw HTML and the update row; Playwright: edit Durum and see it on the timeline; import dialog in demo).
- [ ] **Step 2: Implement.**
- [ ] **Step 3: Run** web verification and Playwright. Expected: PASS except the two known failures.

### Task 26: Live verification (Phase 2b)

- [ ] **Step 1:** Rebuild and restart when no other session's Run is active.
- [ ] **Step 2:** Dry-run then import the notes with the user's OK; spot-check three items against their notes.
- [ ] **Step 3:** The user re-tracks a conversation with a key in its title: linked at once.
- [ ] **Step 4:** The user asks that conversation to write the item's current state: fields, refs and an attributed update row appear; the board card shows the Durum line.
- [ ] **Step 5:** The user edits a field on the item page: "Sen" row on the timeline.

# Phase 2c: Conversations on the web

Spec section "Conversations on the web (Phase 2c)". Global Constraints apply. Additional constraints:

- No message text is stored in AgentShell's database or logs; stdout lines are parsed in memory and forwarded to the page.
- Chat endpoints are dashboard-only (Origin, Host, no `X-AgentShell-MCP-Client`); no MCP tool starts, continues, stops, approves or reads a conversation.
- The runner never passes the user's prompt on the command line (it goes over stdin), never adds `--dangerously-skip-permissions` or `bypassPermissions`, and never writes settings files.
- Tolerate unknown and missing fields in stream-json and transcript lines; skip, do not fail.
- Tests never spawn the real `claude`: the runner takes the binary path from config, tests use a fake script that speaks the protocol from recorded lines.
- Review Focus additions: (11) AgentShell restarts with a pending approval: the page shows the turn as lost, nothing hangs; (12) a 200 MB transcript: the reader reads only the requested page; (13) the user sends while a turn is running: the message is queued to stdin, not dropped; (14) a cross-origin page posts to /api/chats: 403; (15) two "Yeni sohbet" clicks in quick succession create two conversations, not one process with two ids.

### Task 27: Transcript reader and messages endpoint

**Files:** `internal/agents/transcript.go` (+ tests, synthetic fixtures in `testdata/transcripts/`), `internal/httpapi/agents.go` (+ tests)

**Interfaces:**
- `agents.ReadTranscriptPage(path string, before string, limit int) (TranscriptPage, error)`: `before` is an opaque cursor (byte offset); reads backwards at most 512 KiB; returns `Messages []TranscriptMessage{UUID, ParentUUID, At, Role ("user", "assistant", "tool", "divider"), Text, Tool *ToolCall{ID, Name, InputSummary, Input json.RawMessage (cut to 8 KiB)}, Result *ToolResult{ToolUseID, Preview (first 20 lines, 4 KiB), IsError}, Sidechain bool}` oldest first within the page, and `Next` cursor or empty.
- Tool use and its result are paired by id within the page; a result whose call is on an earlier page still renders alone.
- `GET /api/agents/{id}/messages?before=&limit=` (limit default 50, max 200), dashboard-only guard (shared helper used by Task 28), 404 when the session is not tracked and not web-run, 409 when the transcript is missing.

- [ ] **Step 1: Failing tests:** `TestTranscriptPairsToolCalls`, `TestTranscriptSkipsUnknownLines`, `TestTranscriptPagesBackwards`, `TestTranscriptHugeFileReadsOnePage`, `TestTranscriptSidechainFolded`, `TestTranscriptCompactDivider`, `TestMessagesEndpointGuards` (cross-origin 403, MCP header 403, untracked 404).
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** Go verification. Expected: PASS.

### Task 28: Chat runner

**Files:** `internal/chat/runner.go`, `internal/chat/protocol.go` (+ tests with `testdata/fake-claude.sh` replaying recorded lines), `internal/runtime` wiring (Run kind `chat`, tracked row, explicit link), `internal/httpapi/chats.go` (+ tests), `cmd/agentshell/main.go`, setting `claude_cli_path`

**Interfaces:**
- `chat.Runner` with `Start(ctx, StartSpec{Cwd, Prompt, Model, PermissionMode, Title, WorkItem}) (sessionID string, error)`, `Send(sessionID, text) error`, `Interrupt(sessionID) error`, `Decide(sessionID, requestID string, d Decision{Behavior, Message, Answers}) error`, `Subscribe(sessionID) (<-chan Event, func())`, `State(sessionID) State{Running, PendingApprovals, LastError, CostUSD}`.
- Process: flags per spec; prompt over stdin; one process per session; idle close after 30 minutes; `Send` to a closed session respawns with `--resume`; a send during a running turn is written to stdin at once.
- Events forwarded: assistant text and tool_use blocks, tool results (preview), `can_use_tool` (as `approval` with request id, tool, input summary via the classifier's redaction, full input cut to 8 KiB), `result` (cost, is_error, terminal_reason), process state changes, stderr tail on exit.
- Start writes the agent session row as tracked (title, cwd, client `claude-code`) before spawning, and the explicit link when `WorkItem` is set.
- HTTP per spec, all dashboard-only; `GET /api/chats/{id}/events` is SSE using the existing SSE helper.
- Pending approvals count as "waiting for you" (board and badge).

- [ ] **Step 1: Failing tests:** `TestStartSpawnsWithSessionIDAndStdinPrompt`, `TestSendWhileRunningQueues`, `TestResumeAfterIdleClose`, `TestInterruptSendsControlRequest`, `TestApprovalRoundTrip`, `TestAskUserQuestionAnswers`, `TestProcessExitReportsStderr`, `TestStartMarksTrackedAndLinks`, `TestChatEndpointsGuards`, `TestTwoStartsTwoSessions`, `TestNoBypassFlags`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** Go verification with -race on `internal/chat` and `internal/runtime`. Expected: PASS.

### Task 29: Chat page and "Yeni sohbet"

**Files:** `web/src/chat.tsx` (new), `web/src/workitems.tsx`, `web/src/agents.tsx`, `web/src/api/*`, `web/src/App.tsx` (route `/agents/{id}`), Settings › Claude Code (CLI path and version), `web/e2e/chat.spec.ts`, demo data, `web/dist`

**Behavior:** per spec "Surfaces": header, message list (Markdown, tool calls as collapsed rows, subagent lines folded, dividers), older pages on scroll-up, live events appended, pending approvals inline with "İzin ver" / "Reddet" and AskUserQuestion options, composer with the one-writer rule ("Bu sohbet VS Code'da açık görünüyor", "Yine de buradan yaz"), Durdur during a turn, cost so far. "Yeni sohbet" dialog on the board header (main action) and item page; "Madde ekle" stays as a small link. Agents rows and item conversation rows open the chat page.

- [ ] **Step 1: Failing tests** (vitest: message rendering, approval buttons send the decision, composer disabled for an active VS Code conversation; Playwright demo: start a chat, approve, see the result row).
- [ ] **Step 2: Implement.**
- [ ] **Step 3: Run** web verification and Playwright. Expected: PASS except the two known failures.

### Task 30: Live verification (Phase 2c)

- [ ] **Step 1:** Rebuild and restart when no other session's Run is active. Settings shows the CLI version; recommend updating `claude` if it is older than VS Code's.
- [ ] **Step 2:** The user opens a tracked VS Code conversation's chat page: messages match the conversation; composer disabled while it is open.
- [ ] **Step 3:** The user starts "Yeni sohbet" from the board with a Jira key: the conversation appears tracked, approvals show as buttons, Durdur works, the conversation writes the item with `update_work_item` and the item lands on the board.
- [ ] **Step 4:** Idle close and resume: send a message after the process closed.

# Design catch-up (2026-12-10)

The Wingie redesign (d336a1b..79e2dd7) brought the look but not most of the content layer of the 23 design screens (copied to `.superpowers/sdd/2026-12-09-work-tracking/design/`). Gap list: `.superpowers/sdd/2026-12-09-work-tracking/design-gaps.md`. New UI uses `web/src/pageKit.tsx` and `web/src/ui.ts`. User's priorities: the item's Bağlantılar network, links list limit, long prose into tooltips, stack start order as a graph, Tests "Run now" placement.

### Task 31: First wave (UI only)

`InfoTip` (ⓘ, focus and Esc close, `aria-describedby`) and moving long descriptions on stacks, services, tests and item empty states into it; `CollapsibleList` (first 5, "Tümünü göster (N)") for Linkler and other long lists; Tests "Run now" in the header actions next to Edit; Kart view: 5 equal columns as in the design, no overflow at 1440 px; board header: "Yeni sohbet" primary, "Madde ekle" secondary; item page: the blocker band only on blocked items.

### Task 32: Stack graph

`GraphCanvas` (layered layout, SVG edges, node cards) and the stack start order as a graph per `StackGraph.dc.html` from `depends_on`, `wait_for`, `wait_timeout_ms`, `depends_on_stacks`. UI only.

### Task 33: Bağlantılar, Yolculuk, Hatırlatma yaz

Data per design-gaps.md "Bağlantılar diyagramı: veri modeli önerisi": `work_item_refs` gains `relation` (`blocked_by`, `blocks`, `related`, `source`; default `related`), `owner`, `since`, `status`, `title`; kinds `analysis`, `external`; url-less refs get a stable `ref_id`. `update_work_item` and the item PUT carry them; existing refs migrate (`doc` with a local path → `source`, others `related`). The item page draws the network with `GraphCanvas` (chat and sources left, item center, blockers and related right), the Yolculuk panel, and the blocked banner with owner and since. "Hatırlatma yaz" builds a Turkish draft from the blocker's owner, since and note and copies it to the clipboard; it sends nothing. The work-tracking skill and the tool description tell agents to record blockers with relation, owner and since. Deploy events gain `env` and `version` refs when the classifier can tell.

# Phase 3: Connectors (task level)

1. **Jira connector.** Settings: base URL, token as a secret; every 5 minutes status, assignee, due, epic, parent, flag, "is blocked by" links and changelog for board items; JQL `work_item_jql` default "assigned to me and not Done".
2. **GitLab connector.** MR state, approvals and pipelines for MRs seen in events.
3. **Phase map and blocked.** `work_item_phase_map` setting seeded with HOT statuses; blocked reason from the blocking issue or the user's text.
