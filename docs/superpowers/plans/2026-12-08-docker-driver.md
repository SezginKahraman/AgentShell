# Docker Driver Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Docker launchers whose card, stack readiness and lifecycle follow what the Docker Engine reports, created by compose and managed through the Engine API.

**Architecture:** A new stdlib-only `internal/dockerapi` package talks to the Engine API over the Unix socket and wraps the `docker compose` CLI for creation and config. `internal/runtime` gains a docker driver: one long-lived Run per docker launcher, whose status comes from container inspection and one Runtime-wide event stream. `httpapi`, `mcpserver` and the web UI expose the new fields, compose import and conversion.

**Tech Stack:** Go 1.25 stdlib (`net/http` over a Unix socket, `os/exec`), SQLite through the existing store, React + Tailwind v4 + lucide-react.

**Spec:** `docs/superpowers/specs/2026-12-08-docker-driver-design.md`

## Global Constraints

- No new Go module dependency. The Engine API client uses the stdlib only.
- No new npm dependency.
- Identifiers are in English. Code comments are in Turkish. User-facing and API error strings follow the repo's existing English style.
- All commands run through the AgentShell MCP (`run` + `get_logs`), never the native terminal.
- Implementers do not commit, push, restart the daemon on :4242 or change the live catalog. Each "Commit" step below is done by the reviewer after verification.
- Verification per task: `go build ./...`, `go vet ./...`, `go test ./... -count=1`. For web tasks also `npm run build` (not `tsc --noEmit`), `npm test`, and Playwright with `AGENTSHELL_E2E_PORT=4175 npx playwright test --reporter=line`. "dashboard navigation" (dashboard.spec.ts:4) and "theme selection persists" (:369) already fail and must not change.
- Socket discovery order: `DOCKER_HOST` (`unix://` only), `~/.orbstack/run/docker.sock`, `~/.docker/run/docker.sock`, `/var/run/docker.sock`. The first socket that answers `GET /_ping` wins.
- Docker binary lookup: `PATH`, then `~/.orbstack/bin/docker`.
- Stop timeout `t=10`. Restart grace `30s`. Maximum entries in `compose_services` or `containers`: 32.
- Unreachable message: `Docker is not reachable (tried <comma-separated paths>)`.

## Review Focus

1. **Docker goes away mid-session (OrbStack quit).** Active docker Runs become `unknown` with "Docker is not reachable". No Run is marked "stopped outside AgentShell", and a resync runs when Docker answers. Pinned in Task 5.
2. **`docker compose down` removes the containers of an active Run.** The `destroy` event closes the Run as failed with "container X was removed outside AgentShell", and adoption does not loop. Pinned in Task 5.
3. **Two checkouts of the same compose file run under different project names.** A launcher must match only its own `compose_project`, never a container that merely has the same service name. Pinned in Task 4.
4. **A container created with `tty: true`.** Its log stream has no multiplex header and must be copied raw, not demultiplexed into garbage. Pinned in Task 2.
5. **Stack "Start missing" after a stack stop that kept a `keep` member.** The kept member reports `already_running` and the stack continues instead of failing. Pinned in Task 7.

---

## File Structure

| File | Responsibility |
|---|---|
| `internal/domain/docker.go` (new) | `DockerSpec`, `ContainerState`, validation, run-state derivation, conversion parser |
| `internal/domain/domain.go` | `Driver` and `Docker` on `CommandDefinition`; `Containers` and `DockerNote` on `Run` |
| `internal/store/store.go` | Columns and save/scan for the new fields |
| `internal/dockerapi/client.go` (new) | Socket discovery and the Engine API client |
| `internal/dockerapi/logs.go` (new) | Log stream demultiplexing |
| `internal/dockerapi/compose.go` (new) | Binary lookup, `compose config` and `compose up` arguments |
| `internal/dockerapi/dockertest/server.go` (new) | Fake Engine API on a Unix socket, for tests in every package |
| `internal/runtime/docker.go` (new) | Docker driver: start, stop, restart, recreate, log followers |
| `internal/runtime/docker_watch.go` (new) | Event stream, resync, adoption, restart grace, reachability |
| `internal/runtime/manager.go` | Dispatch to the driver; `reconcile` and `observe` skip docker Runs |
| `internal/httpapi/docker.go` (new) | `/api/docker/*` routes, recreate and convert handlers |
| `internal/httpapi/server.go`, `catalog.go` | Command validation, command view, stack validation, catalog fields |
| `internal/mcpserver/types.go`, `server.go` | Tool fields and `inspect_compose` |
| `web/src/types.ts`, `web/src/dockerLauncher.tsx` (new), `web/src/App.tsx`, `web/src/api/*` | Card, import, convert and demo |

---

### Task 1: Domain model and store

**Files:**
- Create: `internal/domain/docker.go`, `internal/domain/docker_test.go`
- Modify: `internal/domain/domain.go` (`CommandDefinition` near line 234, `Run` near line 100)
- Modify: `internal/store/store.go` (`ensureColumn` map near line 121, `commandCols` near line 624, `runCols` near line 278, `SaveCommand`, `scanCommand`, `SaveRun`, `UpdateRunObservation`, run scan)
- Test: `internal/store/store_test.go`

**Interfaces:**
- Produces:
  - `const DriverDocker = "docker"`, `DockerStopPolicyStop = "stop"`, `DockerStopPolicyKeep = "keep"`, `DockerRestartGrace = 30 * time.Second`, `MaxDockerMembers = 32`
  - `type DockerSpec struct { ComposeFiles, ComposeProfiles []string; ComposeProject string; ComposeServices, Containers []string; StopPolicy string }`, with JSON tags `compose_files`, `compose_profiles`, `compose_project`, `compose_services`, `containers` and `stop_policy`, all `omitempty`
  - `CommandDefinition.Driver string` (`json:"driver,omitempty"`), `CommandDefinition.Docker *DockerSpec` (`json:"docker,omitempty"`)
  - `type ContainerState struct { ID, Name, Service, State, Health string; ExitCode, RestartCount int; RestartPolicy, HealthLog string; Ports []int; DiedAt *time.Time }`, with snake_case JSON tags. `State` is one of `created|running|restarting|paused|exited|dead|removed`. `Health` is one of `healthy|starting|unhealthy|none`.
  - `Run.Containers []ContainerState` (`json:"containers,omitempty"`), `Run.DockerNote string` (`json:"docker_note,omitempty"`)
  - `func NormalizeDockerSpec(spec *DockerSpec)`: trims entries, drops empty ones and defaults `StopPolicy` to `stop`
  - `func ValidateDockerCommand(c CommandDefinition) error`
  - `func (s DockerSpec) MemberKeys() []string`: returns `service:<project>/<name>` or `container:<name>`, used for overlap checks

- [ ] **Step 1: Write failing table tests `TestValidateDockerCommand`.** One case per rule:
  - Both `compose_services` and `containers` set → error `set exactly one of compose_services or containers`.
  - Neither set → the same error.
  - 33 services → `at most 32 entries`.
  - Name `"bad name"` → `invalid name "bad name"`. Names must match `^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`.
  - `stop_policy: "never"` → `stop_policy must be stop or keep`.
  - Non-empty `StopCommand` → `stop_command and restart_command are not used by the docker driver`.
  - Non-empty `RestartCommand` → the same error.
  - `Driver: "docker"` with `Docker == nil` → `docker block is required for the docker driver`.
  - A valid compose case and a valid containers case pass.
- [ ] **Step 2: Run it.** `go test ./internal/domain -run TestValidateDockerCommand -count=1` fails to compile.
- [ ] **Step 3: Implement the types and functions above** in `internal/domain/docker.go`, and add the fields to `domain.go`.
- [ ] **Step 4: Write a failing store round-trip test `TestSaveCommandDockerRoundTrip`.** Save a command with `Driver: "docker"` and a full `DockerSpec`, and a run with two `ContainerState` entries and a `DockerNote`. Reload both and assert deep equality.
- [ ] **Step 5: Add store columns.**
  - `commands`: `driver TEXT NOT NULL DEFAULT ''` and `docker TEXT NOT NULL DEFAULT ''`. Store the JSON of `*DockerSpec`; an empty string means nil.
  - `runs`: `containers TEXT NOT NULL DEFAULT '[]'` and `docker_note TEXT NOT NULL DEFAULT ''`.
  - Thread the fields through save and scan, and through `UpdateRunObservation`.
- [ ] **Step 6: Verify.** `go test ./internal/domain ./internal/store -count=1` passes.
- [ ] **Step 7: Commit.** "Add the docker driver model".

### Task 2: Engine API client and fake server

**Files:**
- Create: `internal/dockerapi/client.go`, `internal/dockerapi/logs.go`, `internal/dockerapi/client_test.go`, `internal/dockerapi/dockertest/server.go`

**Interfaces:**
- Consumes: `domain.ContainerState`
- Produces:
  - `func Discover(ctx context.Context, getenv func(string) string, home string) (socket string, tried []string, err error)`
  - `func New(socket string) *Client`
  - `func (c *Client) Ping(ctx context.Context) error`
  - `func (c *Client) List(ctx context.Context, labels map[string]string, names []string) ([]ContainerInfo, error)`: always `all=1`. Label filters are ANDed. `names` matches exactly, so the leading `/` must be handled.
  - `func (c *Client) Inspect(ctx context.Context, id string) (ContainerInfo, error)`. `ErrNotFound` on 404.
  - `func (c *Client) Start(ctx context.Context, id string) error`. A 304 counts as success.
  - `func (c *Client) Stop(ctx context.Context, id string, timeout time.Duration) error`. A 304 counts as success.
  - `func (c *Client) Restart(ctx context.Context, id string) error`
  - `func (c *Client) Events(ctx context.Context) (<-chan Event, <-chan error)`: filter `{"type":["container"]}`
  - `func (c *Client) Logs(ctx context.Context, id string, since time.Time, tty bool, w io.Writer) error`
  - `type Event struct { Action, ContainerID string; Attributes map[string]string; Time time.Time }`
  - `type ContainerInfo struct`: the decoded subset of `/containers/{id}/json` that `ToState` needs
  - `func (i ContainerInfo) ToState() domain.ContainerState`: service comes from the `com.docker.compose.service` label; health is `none` when there is no healthcheck; `HealthLog` is the last health log `Output`, trimmed to 300 bytes
  - `var ErrNotFound`
  - Package `dockertest`: `func NewServer(t testing.TB) *Server`, `(*Server).Socket() string`, `AddContainer(info dockerapi.ContainerInfo)`, `Update(id string, mutate func(*dockerapi.ContainerInfo))`, `Emit(ev dockerapi.Event)`, `SetLogs(id string, frames []byte)`, `Calls() []string` (each entry is `"POST /containers/x/stop"` and so on), `Close()`. The socket path must stay under 100 bytes; use `os.MkdirTemp("", "dk")`.

- [ ] **Step 1: Write failing tests in `client_test.go`:**
  - `TestDiscoverOrder`: `DOCKER_HOST=unix:///nope` plus a live fake socket under `home/.orbstack/run/docker.sock`. The fake wins and `tried` lists both. `tcp://` values are skipped.
  - `TestListFiltersByLabels`: the fake holds containers of projects `a` and `b`. `List(labels{project:a, service:redis})` returns only `a`'s.
  - `TestInspectNotFound` returns `ErrNotFound`.
  - `TestStopAlreadyStopped304`: no error.
  - `TestEventsStream`: two `Emit` calls arrive in order. Cancelling the context closes the channel.
  - `TestLogsDemux`: frames `[1,0,0,0,0,0,0,5]"hello"` and `[2,0,0,0,0,0,0,4]"err\n"` are written as `hello` and `err\n`.
  - `TestLogsTTYRaw`: with `tty=true`, raw bytes `"abc\n"` are copied unchanged. **Review Focus 4.**
  - `TestToStateNoHealthcheck`: `Health == "none"`.
- [ ] **Step 2: Run.** `go test ./internal/dockerapi/... -count=1` fails.
- [ ] **Step 3: Implement the client.** An `http.Client` with a `DialContext` to the Unix socket. Use API path prefix `/v1.41`; it is accepted by every engine since 20.10. Event JSON is a stream of objects, so decode it with `json.Decoder` in a loop.
- [ ] **Step 4: Implement the fake.** Use `httptest.NewUnstartedServer` with a Unix listener, and route by method and path.
- [ ] **Step 5: Verify.** The tests pass.
- [ ] **Step 6: Commit.** "Add a minimal Docker Engine API client".

### Task 3: Compose wrapper

**Files:**
- Create: `internal/dockerapi/compose.go`, `internal/dockerapi/compose_test.go`, `internal/dockerapi/testdata/compose-config.json`

**Interfaces:**
- Produces:
  - `func FindBinary(lookPath func(string) (string, error), home string) (string, error)`
  - `type Compose struct { Binary, Socket string }`
  - `type ComposeProject struct { Name string; Services map[string]ComposeService }`
  - `type ComposeService struct { Image, ContainerName string; Ports []int; Healthcheck bool }`
  - `func (c Compose) Config(ctx context.Context, cwd string, files, profiles []string) (ComposeProject, error)`: runs `<binary> compose [-f f]... [--profile p]... config --format json` with `DOCKER_HOST=unix://<socket>`. On a non-zero exit, the error carries the trimmed stderr.
  - `func (c Compose) UpCommand(files, profiles, services []string, forceRecreate bool) string`: a shell-quoted command line, `<binary> compose [-f]... [--profile]... up -d --no-deps [--force-recreate] <services...>`, for `Manager.Start`
  - `func ParseComposeConfig(data []byte) (ComposeProject, error)`

- [ ] **Step 1: Write failing tests:**
  - `TestParseComposeConfig`: the fixture has `name`, a service with a healthcheck and published port 5672, one without a healthcheck, and one with `container_name`. Assert the parsed values.
  - `TestUpCommandQuoting`: file `my compose.yml` is quoted. `forceRecreate` adds `--force-recreate`. The service order is kept.
  - `TestFindBinaryFallback`: `lookPath` fails, so `home/.orbstack/bin/docker` (created as an executable temp file) is returned.
- [ ] **Step 2: Run.** It fails.
- [ ] **Step 3: Implement.** Port numbers come from `ports[].published`, which compose emits as a string or a number; accept both.
- [ ] **Step 4: Verify.** The tests pass.
- [ ] **Step 5: Commit.** "Wrap docker compose config and up".

### Task 4: Runtime driver (start, stop, restart, recreate, logs)

**Files:**
- Create: `internal/runtime/docker.go`, `internal/runtime/docker_test.go`
- Modify: `internal/runtime/manager.go`
  - `Config` (line 44): add `DockerSocket` and `DockerBinary` string overrides for tests
  - `NewManager`
  - `startCommandLocked` (line 512)
  - `StopCommand` (561)
  - `RestartCommandWithParameters` (597)
  - `stop` (386)
  - `observe` (1333): skip `Shell == "native/docker"`

**Interfaces:**
- Consumes: Task 1 domain functions, Task 2 `Client`, Task 3 `Compose`
- Produces:
  - `func DeriveDockerRunState(containers []domain.ContainerState, ownStop bool, now time.Time) DockerRunState` in `internal/domain/docker.go`
  - `type DockerRunState struct { Status domain.RunStatus; Readiness domain.Readiness; Note, StopReason string; Closed bool }`
  - `func (m *Manager) dockerClient(ctx context.Context) (*dockerapi.Client, error)`: lazily discovers the socket, caches it and re-discovers after a failure
  - `func (m *Manager) dockerContainers(ctx context.Context, c domain.CommandDefinition) ([]dockerapi.ContainerInfo, error)`: compose matches by `com.docker.compose.project=<ComposeProject>` plus each service label; plain containers match by name
  - `func (m *Manager) startDockerCommand(ctx context.Context, c domain.CommandDefinition, stackRunID string, recreate bool) (*domain.Run, error)`
  - `func (m *Manager) stopDockerRun(ctx context.Context, run *domain.Run, reason string) (*domain.Run, error)`
  - `func (m *Manager) RecreateCommand(ctx context.Context, id string) (*domain.Run, error)`
  - `func (m *Manager) DockerComposeConfig(ctx context.Context, cwd string, files, profiles []string) (dockerapi.ComposeProject, error)`
  - `var ErrDockerUnreachable` wraps the unreachable message from Global Constraints

- [ ] **Step 1: Write a failing `TestDeriveDockerRunState` table in `internal/domain/docker_test.go`.** One row per row of the spec's state tables:
  - All running and healthy → running, ready.
  - One health `starting` → running, waiting.
  - One `unhealthy` → running, waiting, note `unhealthy: <name>: <HealthLog>`.
  - One `none` and running → ready.
  - 2 of 4 exited, the rest running → running, waiting, note `degraded: redis-slave2 exited (code 1)`.
  - All exited and `ownStop` → `Closed`, stopped.
  - All exited, not `ownStop`, exit code 137 → `Closed`, failed, `StopReason` `container redis-master exited (code 137)`.
  - Restart policy `always` with `DiedAt` 10s ago → running, waiting, note `restarting (n)`.
  - The same but `DiedAt` 31s ago → `Closed`, failed.
  - State `removed` → `Closed`, failed, `container X was removed outside AgentShell`.
- [ ] **Step 2: Write failing runtime tests against `dockertest`.** Use the Config overrides. The compose binary is a shell script in a temp dir that prints its argv and exits 0.
  - `TestDockerStartComposeRunsUpThenAttaches`: the creation task Run command contains `up -d --no-deps vault`. A service Run with `Shell` `native/docker` is active. After a fake health update to `healthy`, readiness becomes ready.
  - `TestDockerStartAlreadyRunningReturnsSameRun`: returns `ErrAlreadyRunning` and the existing Run. The binary is not invoked a second time.
  - `TestDockerStartPlainContainersCallsAPI`: `Calls()` contains `POST /containers/hotel-php/start` and the same for `nginx`.
  - `TestDockerStartMissingContainerFails`: the error names `nginx`.
  - `TestDockerStopSavesStoppingBeforeAPI`: assert that the stored Run status is `stopping` at the moment the fake receives `/stop` (the fake handler reads the store through a callback). Afterwards the Run is `stopped`.
  - `TestDockerMatchesOnlyOwnProject`: containers `redis` of project `a` and of project `b` exist. A launcher with `ComposeProject: "a"` attaches only to `a`'s. **Review Focus 3.**
  - `TestDockerRecreateAddsForceRecreate`.
  - `TestDockerStartUnreachableFails`: no socket answers. The error text is `Docker is not reachable (tried ...)` and no Run is created.
  - `TestDockerComposeCreatedNoContainer`: the fake compose binary exits 0 but the fake has no matching container. The error is `compose created no container for service vault in <cwd>`.
  - `TestDockerLogsPrefixedForMultipleContainers`: two containers with logs. The Run's stdout file contains `[redis-master] ` and `[redis-slave1] ` lines.
- [ ] **Step 3: Run.** `go test ./internal/domain ./internal/runtime -run 'Docker' -count=1` fails.
- [ ] **Step 4: Implement `DeriveDockerRunState`.**
- [ ] **Step 5: Implement the driver.**
  - Dispatch on `c.Driver == domain.DriverDocker` before the `lifecycleMode` branches.
  - The service Run is stored with `LifecycleAction: "start"`, `Kind: "service"`, empty `ProcessGroupID`, `CommandDefinitionID` set, and `Command` set to a readable summary (`docker: vault` or `docker: hotel-php, nginx`).
  - Each log follower writes into the Run's stdout file through a mutex-guarded writer.
  - `stop(run)` for a docker Run delegates to `stopDockerRun`, so stopping the Run equals stopping the launcher.
  - Containers stop in reverse member order.
  - `RestartCommand` calls `/restart` per container.
- [ ] **Step 6: Verify.** The tests pass.
- [ ] **Step 7: Commit.** "Run docker launchers through the Engine API".

### Task 5: Events, resync, adoption, restart grace, reachability

**Files:**
- Create: `internal/runtime/docker_watch.go`, `internal/runtime/docker_watch_test.go`
- Modify: `internal/runtime/manager.go`
  - `NewManager`: start `go m.watchDocker()`
  - `reconcile` (1426): docker Runs are left for the watcher
  - `Close`: stop the watcher and the followers

**Interfaces:**
- Consumes: Task 4
- Produces:
  - `func (m *Manager) watchDocker()`
  - `func (m *Manager) resyncDocker(ctx context.Context) error`
  - `type DockerStatus struct { Reachable bool; Socket string; Tried []string; Error string }` (JSON snake_case)
  - `func (m *Manager) DockerStatus() DockerStatus`
  - The watcher publishes a `catalog` event on the existing bus whenever `Reachable` changes

- [ ] **Step 1: Write failing tests:**
  - `TestDockerOutsideStopFailsRun`: an active Run; the fake sets the container to `exited` (code 0) and emits `die`. Within 2s the Run is failed with `stopped outside AgentShell`.
  - `TestDockerOwnStopNotReportedAsOutside`: the Run is stored `stopping`, then `die` arrives. The Run is `stopped`, not failed. This also covers a manager re-created between the two steps.
  - `TestDockerRestartPolicyGrace`: restart policy `always`, then `die` followed by `start` within the grace. The Run stays active, its note is `restarting (1)` and `RestartCount` is 1.
  - `TestDockerAdoptsRunningContainers`: a launcher with no Run and its container running. After `resyncDocker`, an active Run exists with note `started outside AgentShell`. A second resync creates no second Run.
  - `TestDockerReconcileReattaches`: an active docker Run in the store and its container running. A new Manager keeps the Run active, not `unknown`.
  - `TestDockerReconcileClosesStopped`: the same setup but the container is exited. The Run closes with `stopped while the Runtime was offline`.
  - `TestDockerUnreachableMarksUnknown`: the fake is closed. Active Runs become `unknown` with the unreachable text, no Run is failed, and `DockerStatus().Reachable` is false. After a new fake starts on the same socket path, a resync restores them. **Review Focus 1.**
  - `TestDockerDestroyClosesRunWithoutLoop`: `destroy` while active. The Run fails with `was removed outside AgentShell`. Resync does not adopt, because no container exists. **Review Focus 2.**
- [ ] **Step 2: Run.** It fails.
- [ ] **Step 3: Implement.**
  - The watcher discovers and pings, then subscribes to events.
  - On each event of type `start`, `die`, `stop`, `health_status`, `destroy` or `restart`, it re-inspects the containers of the owning Run and applies `DeriveDockerRunState`.
  - On stream error it marks itself unreachable, backs off 1s, 2s, 4s up to 30s, re-pings, then runs `resyncDocker`.
  - A 30s ticker re-derives Runs that are inside a restart grace window.
- [ ] **Step 4: Verify.** The tests pass, `-race` included: `go test ./internal/runtime -race -run Docker -count=1`.
- [ ] **Step 5: Commit.** "Follow Docker events and reattach docker Runs".

### Task 6: HTTP API (validation, views, recreate, status, compose, convert)

**Files:**
- Create: `internal/httpapi/docker.go`, `internal/httpapi/docker_test.go`
- Modify: `internal/httpapi/server.go`
  - command patch near line 1591
  - normalization and validation near lines 1842-1890
  - `validateCommandRelations` (1899)
  - `makeCommandView` (1235)
  - `promoteRun` (697)
  - router entries next to the existing `/api/commands` handlers
- Modify: `internal/httpapi/catalog.go`. Line 47 and 163 carry `driver` and `docker`.
- Modify: `internal/domain/docker.go`: add the conversion parser

**Interfaces:**
- Consumes: Tasks 1, 4, 5
- Produces:
  - `func ParseDockerConversion(c domain.CommandDefinition) (domain.DockerSpec, bool)`, in the domain package
  - `POST /api/commands/{id}/recreate` → Run
  - `GET /api/docker/status` → `DockerStatus`
  - `POST /api/docker/compose/inspect` `{cwd, compose_files?, compose_profiles?}` → `ComposeProject`
  - `POST /api/commands/{id}/convert-docker` `{dry_run bool}` → `{command: CommandDefinition, stack_changes: [{stack_id, stack_name, command_id, wait_for_from, wait_for_to}]}`. Returns 422 `this launcher's commands are not a recognizable docker compose up or docker start`.
  - `commandView` gains `Containers`, `DockerNote` and `DockerReachable`. For docker launchers: `ObservedState` is `running` while a Run is active, `stopped` otherwise, `unknown` when unreachable. `CanStop` is true while active.

- [ ] **Step 1: Write a failing `TestParseDockerConversion` table** in `internal/domain/docker_test.go`. Use these live launcher commands verbatim:
  - `export PATH="$HOME/.orbstack/bin:$PATH"; docker compose up -d vault` → services `[vault]`.
  - Redis `... docker compose up -d redis-master redis-slave1 redis-slave2 redis-sentinel` → four services.
  - The RabbitMQ command with a trailing `&& { i=0; until ... }` loop → `[rabbitmq]`. The loop is dropped.
  - `PATH="$HOME/.orbstack/bin:$PATH" docker start hotel-php nginx` → containers `[hotel-php nginx]`.
  - `docker compose -f other.yml up -d x` → `compose_files [other.yml]`, services `[x]`.
  - A multi-line composer script → not convertible.
- [ ] **Step 2: Write failing httpapi tests against a `dockertest` fake and a fake compose binary:**
  - Saving a docker command:
    - stores `compose_project` from `config` output;
    - a service missing from config → 400 naming it;
    - a second launcher claiming the same service → 409 naming the first;
    - `stop_command` set → 400.
  - `POST recreate` passes `--force-recreate`.
  - `GET /api/docker/status` reports reachable.
  - Convert dry-run on a converted Vault launcher in a stack with a member `wait_for: exit`:
    - returns the spec plus one stack change `exit` → `ready`;
    - leaves the store unchanged.
    - Without `dry_run` it persists both.
  - `promote_run` on a docker Run → 400 `docker Runs already belong to a launcher`.
  - Catalog apply round-trips `driver` and `docker`.
- [ ] **Step 3: Run.** It fails.
- [ ] **Step 4: Implement.** Validation calls `domain.ValidateDockerCommand`. Then, for compose services, `manager.DockerComposeConfig` fills `ComposeProject` and checks the services. An overlap scan over all docker commands compares `MemberKeys`.
- [ ] **Step 5: Verify.** `go test ./internal/... -count=1` passes.
- [ ] **Step 6: Commit.** "Expose the docker driver over the HTTP API".

### Task 7: Stacks

**Files:**
- Modify: `internal/runtime/manager.go`
  - `StopStack` (1190)
  - `startStackMembersOnly` (902): the already-running path
- Modify: `internal/httpapi/server.go`: `validateStackRelations` (2077)
- Test: `internal/runtime/docker_test.go`, `internal/httpapi/docker_test.go`

**Interfaces:**
- Consumes: Tasks 4 and 6

- [ ] **Step 1: Write failing tests:**
  - `TestStopStackSkipsKeepMember`: a stack of a Vault docker member (`keep`) and a process member. `StopStack` stops only the process member. The Vault container receives no `/stop` call. The stack Run log contains `Vault kept running (stop_policy=keep)`.
  - `TestStartMissingWithKeptDockerMember`: after the above, starting the stack treats Vault as already running and starts the process member. **Review Focus 5.**
  - `TestDockerMemberWaitForReady`: a member `wait_for: ready` waits until the fake turns the container `healthy`.
  - httpapi: saving a stack whose docker member has `wait_for: exit` → 400 `wait_for exit is not allowed for docker launchers`.
- [ ] **Step 2: Run.** It fails.
- [ ] **Step 3: Implement.** Skip `keep` members and write that line to the stack Run's log. Treat `ErrAlreadyRunning` from a docker member as success, the same way external members are treated today.
- [ ] **Step 4: Verify.** `go test ./internal/... -count=1` passes.
- [ ] **Step 5: Commit.** "Respect stop_policy keep in stacks".

### Task 8: MCP

**Files:**
- Modify: `internal/mcpserver/types.go`
  - `SaveCommandInput` (line 689), update input (761) and catalog command input (334)
  - `validateLifecycle` (570, 735): skip for the docker driver
- Modify: `internal/mcpserver/server.go`
- Test: `internal/mcpserver/server_test.go`

**Interfaces:**
- Consumes: Task 6 routes, called through the existing MCP client
- Produces:
  - Fields `driver` and `docker` on `save_command`, `update_command` and `apply_catalog` commands. The jsonschema descriptions say compose creates the containers and AgentShell manages them through the Docker API.
  - Tool `inspect_compose(cwd, compose_files?, compose_profiles?)`: read-only, returns services with image, ports and healthcheck flag.
  - `list_commands` and `inspect_run` include `containers` and `docker_note`.
  - The server instructions get one sentence: prefer `driver=docker` over `lifecycle_mode=external` for containers.

- [ ] **Step 1: Write failing tests.** `save_command` with `driver: docker` and `docker.compose_services: ["vault"]` reaches the API with those fields. `inspect_compose` returns the fixture services. An external launcher without `stop_command` still fails as before.
- [ ] **Step 2: Run.** It fails.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Verify.** `go test ./internal/mcpserver -count=1` passes.
- [ ] **Step 5: Commit.** "Add docker driver fields and inspect_compose to MCP".

### Task 9: Dashboard

**Files:**
- Create: `web/src/dockerLauncher.tsx`: `DockerContainerRows`, `DockerHealthBadge`, `ComposeImportDialog`, `ConvertDockerDialog`
- Create: `web/e2e/docker-driver.spec.ts`
- Modify:
  - `web/src/types.ts`: `SavedCommand.driver`, `docker`, `containers`, `docker_note`, `docker_reachable`; `Run.containers`; `DockerStatus`; `ComposeProject`
  - `web/src/api/client.ts` and the HTTP adapter: `recreateCommand`, `dockerStatus`, `inspectCompose`, `convertDocker`
  - `web/src/api/demo.ts` and `demo.test.ts`
  - `web/src/App.tsx`:
    - command card (line 731)
    - command detail overview (1129)
    - stack member row (741): a `Docker` pill next to the existing `External` pill
    - new launcher entry point
    - global banner

**Interfaces:**
- Consumes: Task 6 API shapes

UI rules:
- **Command card of a docker launcher:**
  - The `<code>` shows `command` (the summary), and a `docker` chip replaces `external lifecycle`.
  - Under the description, one row per container: name, state, `DockerHealthBadge` (healthy green, starting amber, unhealthy red, none muted "no healthcheck"), and published ports.
  - `docker_note` is shown in the existing `state_detail` slot: amber for degraded and restarting, blue for "started outside AgentShell".
  - The footer adds a ghost icon button `Recreate` (lucide `RefreshCcwDot`, title "Recreate (apply compose changes)") next to Restart.
- **Stop on a `keep` launcher** opens the app's existing confirm dialog: "<name> is kept running when stacks stop. Stop it anyway?"
- **Banner** while `dockerStatus().reachable` is false: "Docker is not reachable" plus the tried paths. Use the same component and placement as other page-level notices. It is fetched with the snapshot reload and refreshed on the `catalog` SSE event.
- **New launcher → "From compose" tab:**
  - inputs: cwd, optional compose files, optional profiles;
  - Inspect lists the services with checkboxes and a "no healthcheck" flag;
  - toggle "One launcher per service" (default) or "One launcher for the selected group" (name input);
  - project and collection selects;
  - Create.
- **Command detail of an external launcher:** a "Convert to Docker driver" button calls `convertDocker(dry_run=true)` and hides itself on 422. The dialog shows the before and after of command, stop command and the new docker block, plus each stack change line `<stack>: wait_for exit → ready`. Apply calls it with `dry_run=false`.
- **Demo mode** gains three docker launchers and one stack containing them:
  - Vault (`keep`, healthy);
  - Redis, four services with one exited (degraded);
  - RabbitMQ (starting).
  - `inspectCompose` returns a fixed project.

- [ ] **Step 1: Write failing vitest cases** in `demo.test.ts`: the demo snapshot has the three docker launchers with `containers`, and `convertDocker(dry_run)` on the demo external launcher returns a stack change.
- [ ] **Step 2: Write a failing Playwright spec `docker-driver.spec.ts`:**
  - The Redis card shows `degraded` and four container rows, one with `exited`.
  - Vault shows `healthy`.
  - Stop on Vault shows the keep confirmation, and cancelling keeps it running.
  - From compose import creates a launcher that appears in the list.
  - Convert on the demo external launcher shows the diff and Apply turns its chip into `docker`.
- [ ] **Step 3: Run.** `npm test` and the spec fail.
- [ ] **Step 4: Implement.**
- [ ] **Step 5: Verify.** `npm run build` and `npm test` pass. Playwright passes apart from the two known failures. The HTTP collection header stays one line (spec "HTTP collection chrome does not overlap in a narrow workspace").
- [ ] **Step 6: Commit.** "Show docker launchers, compose import and conversion" (includes the rebuilt `web/dist`).

### Task 10: Live verification on OrbStack (reviewer, not implementer)

Uses a throwaway compose project, never the hotel infrastructure, and only images already present locally (`docker images`). If none fits, ask the user before pulling anything.

- [ ] **Step 1: Prepare the project.** Create `compose.yaml` in a scratch directory with:
  - `web`: a local image, with a healthcheck;
  - `flaky`: `restart: on-failure:3`, a command that exits 1 after 5s;
  - `plain`: a container created once with `docker run -d --name agentshell-plain ...` from a local image.
- [ ] **Step 2: Rebuild the binary and restart the daemon** with no active Runs (`list_runs status=running` is empty).
- [ ] **Step 3: Check the lifecycle.** Create launchers through MCP in a scratch project:
  - Start `web` → the card goes `starting`, then `healthy` and ready.
  - Stop `web` from OrbStack → within 2s the card shows `stopped outside AgentShell`.
  - Start `flaky` → `restarting (n)`, then failed after the policy is exhausted.
  - `plain` starts and stops through the API.
- [ ] **Step 4: Check reattachment.** Restart the daemon while `web` runs → the card stays running and logs continue.
- [ ] **Step 5: Clean up.** Delete the scratch launchers, run `docker compose down` in the scratch project and `docker rm -f agentshell-plain`.
- [ ] **Step 6: Report.** Show the user the convert dry-run for the hotel infrastructure launchers (Vault, RabbitMQ, Redis, MySQL, Mongo, Memcached, Traefik, Elasticsearch, fluentd, PHP + nginx). Apply only after an explicit yes, and set `stop_policy: keep` on Vault as part of it.
