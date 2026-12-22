# Worktree Runs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Start a saved launcher from another git worktree, on its own ports, while the main run and all infrastructure stay as they are.

**Architecture:** A launcher gets an optional `worktree` block. A new `Manager.StartWorktree` turns that block plus a worktree path into an ordinary `StartSpec` (cwd, moved ports, env) and calls the existing `Start`. Each such run carries a `WorktreeRun` record; the store query behind all existing start, stop, restart and stack code returns only runs without one, so main behavior does not change.

**Tech Stack:** Go, SQLite, React + TypeScript, Vitest, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-22-worktree-runs-design.md`

## Global Constraints

- Identifiers and JSON keys in English. Comments, errors, tool descriptions and UI text in Turkish. No em-dash in docs.
- AgentShell never opens a `.env` file. It may only check existence, ask git whether it is ignored, and create a symlink. No implementer or reviewer reads `.env` or `.env.*`.
- Port steps: base + 100 to base + 900. Free means `!platform.PortOpen(port, "tcp")` and not in any saved launcher's `ExpectedPorts`. Do not use `PortAvailable` for this.
- Only `driver` empty and `lifecycle_mode` managed launchers may have a `worktree` block.
- Env order, later wins: launcher env, worktree env, start parameters.
- Commits: message through `git commit -F`, files staged one by one, no AI signature or co-author line. No force push.
- Do not restart the AgentShell server or touch running services before Task 6. Never run `live-shutdown.spec.ts`.
- Go tests with `-count=1`. UI check is `npm run build`, not `tsc --noEmit`. `web/dist` is committed with UI changes.

## Review Focus

1. A worktree path with a trailing slash, a symlink, or a subdirectory: it must resolve to the worktree root, so the same worktree cannot run twice. (Task 2)
2. Two starts at the same moment: they must not get the same port step or the same `separate` value. (Task 3)
3. The launcher card and stack state while only a worktree run is active: main must show as stopped, with a working Start button. (Task 1)
4. A dangling `.env` symlink in the worktree: refuse with a clear message; do not overwrite it. (Task 2)
5. Restarting a worktree run while the main service is down: refuse, and leave the running worktree run alive. (Task 3)

## File Structure

| File | Responsibility |
|---|---|
| `internal/domain/worktree.go` (new) | Types and validation |
| `internal/store/store.go`, `internal/store/catalog.go` | Two JSON columns, main-only active query |
| `internal/runtime/worktree.go` (new) | Git checks, port and value selection, `.env` link, start, restart |
| `internal/runtime/manager.go` | `StartSpec.Worktree`, hook in `Restart` |
| `internal/httpapi/server.go`, `internal/httpapi/worktrees.go` (new) | Start options, worktree listing |
| `internal/mcpserver/types.go`, `server.go` | Tool inputs and descriptions |
| `web/src/worktreeRuns.tsx` (new) | Card rows and start dialog |

---

### Task 1: Model, storage and separation from main runs

**Files:**
- Create: `internal/domain/worktree.go`, `internal/domain/worktree_test.go`, `internal/store/worktree_test.go`
- Modify: `internal/domain/domain.go` (`CommandDefinition`, `Run`, `StartSpec`), `internal/store/store.go`, `internal/store/catalog.go:151`, `internal/httpapi/server.go` (`commandPatch`, `validateCommand`, `commandView`, `commandViewsFiltered`), `internal/runtime/manager.go` (`Start`, `externalStarted`)
- Test also: `internal/httpapi/server_test.go` or the nearest existing command view test

**Interfaces:**
- Produces:

```go
type WorktreeSpec struct {
	Ports     []WorktreePort     `json:"ports"`
	HeldPorts []int              `json:"held_ports,omitempty"`
	Separate  []WorktreeSeparate `json:"separate,omitempty"`
	Precheck  string             `json:"precheck,omitempty"`
	Upstreams []WorktreeUpstream `json:"upstreams,omitempty"`
}
type WorktreePort struct { Port int `json:"port"`; Env string `json:"env"` }
type WorktreeSeparate struct { Env string `json:"env"`; Values []string `json:"values"` }
type WorktreeUpstream struct { CommandID string `json:"command_id"`; Port int `json:"port"`; Env string `json:"env"`; Format string `json:"format"` }

type WorktreeRun struct {
	Path      string                `json:"path"`
	Branch    string                `json:"branch"`
	Ports     []WorktreeMovedPort   `json:"ports"`
	Separate  map[string]string     `json:"separate,omitempty"`
	Upstreams []WorktreeRunUpstream `json:"upstreams,omitempty"`
}
type WorktreeMovedPort struct { Base int `json:"base"`; Port int `json:"port"` }
type WorktreeRunUpstream struct { CommandID string `json:"command_id"`; Shared bool `json:"shared"`; RunID string `json:"run_id,omitempty"`; Port int `json:"port"` }

func ValidateWorktreeSpec(c CommandDefinition) error
```

- `CommandDefinition.Worktree *WorktreeSpec` (`json:"worktree,omitempty"`), `Run.Worktree *WorktreeRun` (`json:"worktree,omitempty"`), `StartSpec.Worktree *WorktreeRun`.
- `store.ActiveRunsForCommand` now returns main runs only. New: `store.ActiveWorktreeRuns(ctx, commandID string) ([]domain.Run, error)`; an empty id means all launchers.
- `store.RunsForCommand` keeps returning both kinds; it feeds the history endpoint.

- [ ] **Step 1: Write failing domain tests.** `TestValidateWorktreeSpec`, table-driven. Valid: the search-core block from the spec with three `values`. Each of these returns an error: empty `ports`; a port missing from `ExpectedPorts`; a port in both `ports` and `held_ports`; an env name that is not `[A-Za-z_][A-Za-z0-9_]*`; empty or duplicate `values`; `format` without `{port}`; an upstream pointing at the launcher itself; `driver=docker`; `lifecycle_mode=external`. A nil block is valid.
- [ ] **Step 2: Run** `go test ./internal/domain -run TestValidateWorktreeSpec -count=1`. Expected: build failure, undefined types.
- [ ] **Step 3: Implement** the types and `ValidateWorktreeSpec`; call it from `validateCommand`; add `Worktree *domain.WorktreeSpec` to `commandPatch`. In a patch, a block with an empty `ports` list clears the setting; omitting the field keeps it. Run the test again: PASS.
- [ ] **Step 4: Write failing store tests.**
  - `TestWorktreeFieldsRoundTrip`: a command with a block and a run with a `WorktreeRun` read back equal; both are nil when unset.
  - `TestActiveRunsForCommandExcludesWorktreeRuns`: with one main and one worktree run active on the same command, `ActiveRunsForCommand` returns only main, `ActiveWorktreeRuns` only the worktree one, `RunsForCommand` both.
  - `TestApplyCatalogKeepsWorktreeSpec`: re-applying a catalog command without the block leaves the stored block in place.
- [ ] **Step 5: Implement storage.** Column `worktree TEXT NOT NULL DEFAULT ''` on `commands` and `runs` (via the `columns` map), empty text for nil, following `dockerJSON`/`decodeDockerSpec`. Update every `commandCols` and `runCols` placeholder list. `ActiveRunsForCommand` adds `AND worktree=''`. In `catalog.go`, leave `worktree` out of the `ON CONFLICT` update, as `visible_in` already is. `externalStarted` skips runs with a worktree. `Start` copies `spec.Worktree` to the run.
- [ ] **Step 6: Write a failing view test** `TestCommandViewIgnoresWorktreeRuns`: only a worktree run is active; `GET /api/commands/{id}` and the list both give `status` "stopped" and no `active_run_id`.
- [ ] **Step 7: Implement** by skipping runs with `Worktree != nil` in `commandView` and `commandViewsFiltered`. Run `go vet ./... && go test ./... -count=1`. Expected: PASS.
- [ ] **Step 8: Commit** `Store worktree settings and keep worktree runs out of main run queries`.

### Task 2: Worktree resolution, port choice and .env link

**Files:**
- Create: `internal/runtime/worktree.go`, `internal/runtime/worktree_test.go`

**Interfaces:**
- Consumes: Task 1 types.
- Produces:

```go
var ErrWorktree = errors.New("worktree başlatılamadı") // HTTP 409; asıl sebep %w ile sarılır

type WorktreeInfo struct { Path string `json:"path"`; Branch string `json:"branch"`; Main bool `json:"main"` }

func (m *Manager) Worktrees(ctx context.Context, commandID string) ([]WorktreeInfo, error)
func resolveWorktree(git gitRunner, launcherCwd, path string) (WorktreeInfo, string, error) // ikinci değer çalışma dizini
func pickWorktreePorts(ports []domain.WorktreePort, reserved map[int]bool, open func(int) bool) ([]domain.WorktreeMovedPort, error)
func pickSeparate(specs []domain.WorktreeSeparate, active []domain.Run) (map[string]string, error)
func linkEnvFile(git gitRunner, mainRoot, worktreeRoot string) error
```

`gitRunner` is `func(dir string, args ...string) (string, error)`, from `Config.AgentGit` or `agents.NewExecGitRunner()`.

- [ ] **Step 1: Write failing tests** with real temporary git repos (`git init`, one commit, `git worktree add`):
  - `TestResolveWorktree`: the root, a trailing slash, a symlink and a subdirectory all give the same `Path`. The main checkout gives `Main: true`. A detached HEAD gives the short commit as `Branch`. Another repo, a missing path and a plain directory give errors. When the launcher `cwd` is `<main>/svc`, the working directory is `<worktree>/svc`.
  - `TestPickWorktreePorts`: 8081 gives 8181; with 8181 open or reserved it gives 8281; two ports move by the same step; all nine steps blocked gives an error naming the port.
  - `TestPickSeparate`: takes the first value no active run holds; none left gives an error with the launcher limit.
  - `TestLinkEnvFile`: creates a symlink to the main file when `.env` is ignored; leaves an existing file unchanged; does nothing if main has none; errors if `.env` is not ignored; errors on a dangling symlink and leaves it; does nothing when both roots are the same.
- [ ] **Step 2: Run** `go test ./internal/runtime -run 'Worktree|Separate|EnvFile' -count=1`. Expected: build failure.
- [ ] **Step 3: Implement.** Same repo means equal resolved `git rev-parse --git-common-dir`. `Worktrees` parses `git worktree list --porcelain`, main first, and skips entries marked `prunable`. Use `os.Lstat` for the link check and `git check-ignore -q .env` in the worktree.
- [ ] **Step 4: Run** the same command. Expected: PASS.
- [ ] **Step 5: Commit** `Resolve worktrees and choose ports for worktree runs`.

### Task 3: Start, stop and restart

**Files:**
- Modify: `internal/runtime/worktree.go`, `internal/runtime/manager.go` (`Restart`, before the active run is stopped)
- Test: `internal/runtime/worktree_test.go`

**Interfaces:**
- Consumes: Task 2 helpers.
- Produces:

```go
type WorktreeStart struct {
	Path       string
	Upstreams  map[string]string // launcher kimliği -> run kimliği
	Parameters map[string]string
}
func (m *Manager) StartWorktree(ctx context.Context, commandID string, in WorktreeStart) (*domain.Run, error)
```

Order inside `StartWorktree`: load launcher, require the block, resolve the worktree, run the precheck, then under `commandMu`: already-active check, held ports, upstreams, ports, `separate`, `.env` link, `Start`. The precheck runs outside the lock because it can take seconds.

- [ ] **Step 1: Write failing tests.** Launchers are small shell commands; use a listener opened by the test for held ports.
  - `TestStartWorktreeRunsBesideMain`: main keeps its run id; the new run has the worktree as `Cwd`, the moved port in `ExpectedPorts` with the original name, and prints the port env, the `separate` value and a non-empty `AGENTSHELL_BIN_DIR`. The held port is not in `ExpectedPorts`.
  - `TestStartWorktreeTwiceReturnsExistingRun`: the second call returns `ErrAlreadyRunning` and the same run, whatever the launcher's concurrency policy. A different worktree starts.
  - `TestStartWorktreeConcurrentStartsGetDistinctPorts`: two goroutines, two worktrees, different ports and `separate` values.
  - `TestStartWorktreeRefusals`: no block; held port not listening (message contains "önce ana servisi başlat"); precheck exits 1 (message contains its output); upstream run stopped, of another launcher, or not a worktree run; upstream launcher not in the block. Each leaves no new run and no `.env` link.
  - `TestStartWorktreeUpstream`: with a chosen upstream on 2322, `GATEWAY_ADDRESS` is `localhost:2322` and the record has `Shared: false`. With none chosen, the env is not set and the record has `Shared: true, Port: 2222`.
  - `TestMainActionsLeaveWorktreeRunAlone`: `StopCommand`, `RestartCommand`, `StopStack` and `StartStack` do not change the worktree run.
  - `TestRestartWorktreeRun`: same ports, env and `Worktree` record. With the held port closed, or the directory deleted, restart returns an error and the old run is still active.
- [ ] **Step 2: Run** `go test ./internal/runtime -run 'Worktree|MainActions' -count=1`. Expected: build failure.
- [ ] **Step 3: Implement.** Build directory: `<DataDir>/worktree-bin/<commandID>/<first 12 hex of sha256(path)>`, mode 0700. The env goes in `StartSpec.Env`, so it is stored and survives restart. Label: `<launcher> · <branch>`. The precheck runs as `/bin/sh -lc` in the worktree with a 60 second timeout; include at most the last 2000 characters of its output. A port taken between choice and bind fails the run in the normal way; add no retry.
- [ ] **Step 4: Run** `go test ./internal/runtime -count=1 -race`. Expected: PASS.
- [ ] **Step 5: Commit** `Start and restart launchers from a worktree`.

### Task 4: HTTP and MCP

**Files:**
- Create: `internal/httpapi/worktrees.go`, `internal/httpapi/worktrees_test.go`
- Modify: `internal/httpapi/server.go` (`actionOptions`, command `start` case, `fail` mapping), `internal/mcpserver/types.go`, `internal/mcpserver/server.go`, the matching MCP tests

**Interfaces:**
- Consumes: `StartWorktree`, `Worktrees`.
- Produces:
  - `POST /api/commands/{id}/start` accepts `worktree` (string) and `upstreams` (object). `upstreams` without `worktree` is a 400.
  - `GET /api/commands/{id}/worktrees` returns `[{path, branch, main, run?}]`, where `run` is the active worktree run.
  - MCP `start_command` gains `worktree`, `upstreams`; `save_command` and `update_command` gain the `worktree` block. New read-only tool `list_worktrees` with `id`.

- [ ] **Step 1: Write failing tests.**
  - `TestStartCommandFromWorktree`: 201 with `worktree.path`, `worktree.branch`, `worktree.ports`, `worktree.upstreams`; a second call is 409 with `run`; a refusal is 409 with the Turkish reason in `error`; a relative path is 400.
  - `TestListWorktrees`: main first, active run attached.
  - MCP: `start_command` forwards both fields; a relative `worktree` fails validation; `update_command` forwards the block.
- [ ] **Step 2: Run** `go test ./internal/httpapi ./internal/mcpserver -run 'Worktree|StartCommand' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement.** Append this to the `start_command` description: "worktree verilirse servis o git worktree'sinden, kaydırılmış portta, ana Run'a dokunmadan başlar; adres yanıttaki worktree.ports alanındadır. Veritabanı, Redis indeksi ve kuyruklar ana servisle ortaktır. Bu Run stop_run ve restart_run ile yönetilir."
- [ ] **Step 4: Run** `go test ./... -count=1`. Expected: PASS.
- [ ] **Step 5: Commit** `Expose worktree starts over HTTP and MCP`.

### Task 5: Dashboard

**Files:**
- Create: `web/src/worktreeRuns.tsx`, `web/src/worktreeRuns.test.tsx`, `web/e2e/worktree-runs.spec.ts` (demo mode)
- Modify: `web/src/types.ts`, `web/src/api/` (type, http, demo), `web/src/App.tsx` (`CommandCard`, the run lookup at line 2271, dialog state), `web/dist`

**Interfaces:**
- Consumes: Task 4 endpoints.
- Produces: `WorktreeRunRows({ command, runs, commands, onStop, onRestart, busy })`, `WorktreeStartDialog({ command, commands, runs, api, close, started })`, api methods `listWorktrees(commandID)` and `startCommandFromWorktree(commandID, { worktree, upstreams })`.

- [ ] **Step 1: Write failing component tests.**
  - A card with a `worktree` block shows "Worktree'den başlat"; one without does not.
  - An active worktree run renders its branch, `:8181`, Durdur and Yeniden başlat, which call the run actions, not the command actions.
  - An upstream row reads "gateway: ortak (:2222)" or "gateway: <branch> (:2322)". It reads "gateway: kapalı" when no active run of that launcher has that moved port, so a restarted upstream with a new run id still counts as up.
  - The dialog lists worktrees by branch, disables one that already runs, offers active upstream runs, shows the server's error text, and contains "Veritabanı, Redis indeksi ve kuyruklar ana servisle ortaktır."
- [ ] **Step 2: Run** `npm test -- worktreeRuns` in `web/`. Expected: FAIL.
- [ ] **Step 3: Implement** with `pageKit.tsx` and `ui.ts`. The lookup at `App.tsx:2271` must skip worktree runs, so a launcher opens its main run. Add one worktree run to the demo data.
- [ ] **Step 4: Run** `npm test && npm run build && npx playwright test worktree-runs`. Expected: PASS. Look at the card in light and dark, at desktop and 390 px width.
- [ ] **Step 5: Commit** source and `web/dist`: `Show and start worktree runs on the launcher card`.

### Task 6: Configure the three launchers and verify live

Done by the session owner, not a subagent: it changes the user's catalog and restarts the server.

**Files:**
- Modify: `docs/environments.md` (env order), `docs/superpowers/specs/2026-12-22-worktree-runs-design.md` (status), `docs/log.md`
- Create: `docs/how-to/worktree-runs.md`, and link it from `docs/index.md`

- [ ] **Step 1: Find three free Redis databases.** Get `INFO keyspace` and the configured database count from the local Redis, without reading `.env` or putting the password on a command line. If it needs a password, the user runs it. Ask the user to confirm that no local service is configured to use the three chosen numbers; an empty database is not proof.
- [ ] **Step 2: Restart the server** with the new binary, only if no other session has a non-docker run active. Use the known procedure, then check Vault and start "Arama (minimum)".
- [ ] **Step 3: Save a copy of the three launcher definitions** in the scratchpad, then update each. Build path: `${AGENTSHELL_BIN_DIR:-/Users/sezgin.kahraman/projects/scripts/.run/bin}`.

| Launcher | ports | held_ports | separate | precheck | upstreams |
|---|---|---|---|---|---|
| search-core | 8081 `HTTP_PORT` | 6161 | `REDIS_CACHE_DB`, step 1 values | none | gateway 2222 `GATEWAY_ADDRESS`, `localhost:{port}` |
| gateway | 2222 `GATEWAY_LISTEN_PORT` | 6060 | none | `go list -deps .` | none |
| funnel | 8083 `HTTP_PORT` | none | none | `go list -deps ./cmd` | none |

The precheck pipes `/usr/local/go/bin/go list -deps <pkg>` to `grep -q provider-adapter/providermock` and on failure prints "Bu dalın provider-adapter sürümünde mock yok; gerçek tedarikçiye gidebilir." and exits 1. On 2026-12-22 this accepted the main gateway, the main funnel and `gateway-hot-41976-v127`, and rejected `hotel-funnel-HOT-40658-compass`.

- [ ] **Step 4: Restart main** through "Arama (minimum)" and confirm it is ready with the changed commands.
- [ ] **Step 5: Run the spec's eight acceptance checks** and record the result of each. Search requests use the hotel ids with local data (3085, 4596, 5572). For check 2, first confirm that `cache=false` really reaches the gateway; if it does not, correct the spec and tell the user. For check 7, confirm that no process was started.
- [ ] **Step 6: Stop the worktree runs started here**, write the docs, and commit `Document worktree runs`.
- [ ] **Step 7: Push** `main`, and report the acceptance results, including anything that failed.
