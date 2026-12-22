---
type: Design
doc_kind: explanation
title: Worktree runs
description: How a saved launcher starts a second copy of its service from another git worktree, on its own ports, while everything else stays shared.
tags: [worktree, launcher, ports, environment]
---

# Worktree runs

Status: built on 2026-12-22. gateway, funnel and search-core are configured, and all eight acceptance checks passed live.

search-core uses Redis databases 12, 13 and 14 for `REDIS_CACHE_DB`. They were chosen because no doc, code or launcher in the workspace mentions them; the Redis keyspace itself was not listed. The local result cache is switched off by configuration, so check 5 ran on a temporary build with the switch forced on: an entry written with the main settings was visible to main and not to the copies, and an entry written by a copy was not visible to main.

Added while building: a main start is refused, with the reason, while a worktree run that could take its fixed port is still starting. A worktree run found listening on a held port is stopped.

## Intent

Several conversations work on different branches of the same repo at once, each in its own worktree. A saved launcher has one fixed directory and fixed ports, so only one branch of a service can run at a time. Running another branch today means switching the main checkout or stopping the service someone else is using.

After this change, a person or an agent starts "search-core from the HOT-41925 worktree" with one call. It comes up next to the main search-core, on its own port, and uses the same MySQL, Redis, Vault, gateway and indexes.

The user left the choice of approach to the designer. The specific incident that prompted the work was not described, so the paragraph above is our reading of the need.

## Goals

- Start a launcher from any worktree of its repo while the main run keeps running.
- The caller learns the new address from the start result.
- A worktree run can use another worktree run, for example search-core with a changed gateway.
- Starting, stopping or restarting the main service or its stack behaves exactly as it does now.

## Non-goals (v1)

- Copying a whole stack, or any database, cache or Vault.
- **search-indexes.** Its cron jobs write the search index into the Redis database the main search-core reads. A second copy would silently replace the main index with the branch's. It needs its own Redis database first.
- **hotel-next-js.** In development `server.js` always listens on 6006, so AgentShell cannot move it. It needs a one-line change in that repo.
- **hotel (PHP), docker launchers and `external` launchers.**
- Library repos such as go-packages: testing one needs a `go.mod` redirect in the consumer, not another port.
- Creating or deleting worktrees.

Must not happen: a worktree run that affects the main run without anyone noticing.

## What the services allow today

| Service | Port set by env | Fixed port | In v1 |
|---|---|---|---|
| hotel-search-core | `HTTP_PORT` (8081) | 6161, profiling | yes |
| gateway | `GATEWAY_LISTEN_PORT` (2222) | 6060, metrics | yes |
| hotel-funnel | `HTTP_PORT` (8083) | none found | yes |

- The fixed ports are safe only while the main run holds them. The second process logs the failed bind once and continues without its own profiling or metrics endpoint. If a worktree run starts first, it takes the port, and main then loses it: search-core never becomes ready (6161 is one of its expected ports) and gateway loses `/metrics` and `/_health`.
- `godotenv.Load` does not replace variables that are already set, so ports injected by AgentShell win over `.env`.
- None of the worktrees of these three repos has a `.env`. search-core exits without one.
- gateway and funnel use the provider mock through the `providermock` package in provider-adapter. The `hotel-funnel-HOT-40658-compass` worktree pins v1.2.17, which does not have it, so it would ignore the mock variables and could call real suppliers.
- search-core keeps its search results in a separate Redis database (`REDIS_CACHE_DB`), and its cache keys do not contain the branch. All current search-core worktrees read this variable.
- The search-core server process starts no queue consumers; those are separate binaries.
- All three launchers build into the same file under `~/projects/scripts/.run/bin`, so a worktree build would replace the main binary.

## Approaches

1. **Worktree run of a single launcher (chosen).** The launcher stays the only definition; a start may name a worktree. Light, and nothing is copied. Each launcher must state which env moves its port.
2. **Copy the whole stack per worktree.** Full isolation, but it starts four or more services to test a change in one, and shared Redis and queues would still collide.
3. **Save a second launcher per worktree.** Needs no new code, but the catalog fills with copies that drift and outlive their worktree.

## Design

### Launcher setting

A launcher opts in with a `worktree` block. Without it, a worktree start is refused with a message saying so.

```json
{
  "ports": [{"port": 8081, "env": "HTTP_PORT"}],
  "held_ports": [6161],
  "separate": [{"env": "REDIS_CACHE_DB", "values": ["<free db>", "<free db>", "<free db>"]}],
  "precheck": "",
  "upstreams": [{"command_id": "<gateway>", "port": 2222, "env": "GATEWAY_ADDRESS", "format": "localhost:{port}"}]
}
```

- `ports`: which expected ports move, and the env that moves each. Other expected ports are dropped for the worktree run, not waited for.
- `held_ports`: fixed ports that must already be listening before a worktree run starts or restarts. Otherwise it is refused with "start the main service first". A failed bind is not retried, so main can restart freely afterwards. gateway holds 6060.
- `separate`: env that must differ per worktree run. Each active run takes an unused value; when none is left the start is refused, so search-core allows three worktree runs at once. The builder picks Redis databases that are empty and not used by any local service.
- `precheck`: a command run in the worktree before the start; a non-zero exit refuses the start and shows its output. gateway and funnel use it to require the `providermock` package. There is no override: local runs must use the mock.
- `upstreams`: which env points at another launcher's service. Used only when the caller asks for it.

v1 sets the block on search-core, gateway and funnel. Only search-core gets an upstream, the gateway.

### Start

`start_command` and `POST /api/commands/{id}/start` accept:

- `worktree`: absolute path. It must belong to the same git repo as the launcher's `cwd` (same git common dir). The main checkout is also valid; that is how the main search-core code is run against a changed gateway.
- `upstreams`: launcher id to run id. The run must be an active worktree run of that launcher. Anything not listed uses the shared service.

AgentShell then:

1. **Picks ports.** Tries base + 100, + 200, up to + 900 (8181, 8281, ...) and takes the first step where nothing answers on any moved port and no saved launcher expects it. The check must dial (`PortOpen`); `PortAvailable` binds only 127.0.0.1 and can miss a service listening on all addresses. If none fits, the start fails with a clear error.
2. **Provides `.env`.** If the worktree has none and the main checkout has one, creates a symlink to it, only when git ignores `.env` there. AgentShell never opens the file. An existing `.env` is left alone. The link stays after the run stops.
3. **Sets env**, after launcher env and before start parameters: the moved ports, the `separate` values, the chosen upstreams, and `AGENTSHELL_BIN_DIR`, a build directory private to that launcher and worktree.
4. **Runs** the same command with the worktree as `cwd`.

The three launcher commands change once, to build into `${AGENTSHELL_BIN_DIR:-<current path>}`. Main runs keep the current path.

The start result gives the run id, branch, ports, and which upstreams are shared or replaced.

### Identity and lifecycle

- A run stores its `worktree` path; it is empty for main runs.
- `forbid` applies per launcher and worktree: the main run and each worktree may have one active run. A second start of the same pair returns `already_running` with the existing run.
- `stop_command`, `restart_command` and stack actions see only main runs. Worktree runs are stopped and restarted by run id, and keep their ports, env and worktree on restart.
- Stopping a gateway worktree run does not stop a search-core run that uses it. The dashboard shows that upstream as down.
- If the worktree directory is deleted, restart fails with the missing path.

### Dashboard

```
search-core                      main · :8081   running   [Stop]
  HOT-41925-trivago-target-flag         :8181   running   [Stop]
     gateway: worktree HOT-41976 (:2322)
  [Start from worktree]
```

"Start from worktree" lists the repo's worktrees by branch and offers active upstream runs when there are any. Texts are in Turkish.

## Shared state

A worktree run reads and writes the same MySQL, Mongo, queues and Redis index as the main run. The start dialog and the MCP tool description say so. The search result cache is separate. The provider price cache in Mongo stays shared, so a search may be answered from it without reaching the gateway; add `cache=false` to the search request to test a gateway change.

## Acceptance

1. Main search-core on 8081 and one from a worktree on 8181 both answer `/_health` with 200, and the main run id is unchanged.
2. A gateway worktree run plus a search-core run with that upstream: with `cache=false`, a search on the new port appears in that gateway's log, and a search on 8081 does not.
3. Stopping and starting "Arama (minimum)" leaves worktree runs alone.
4. A worktree start leaves the main binary's checksum unchanged.
5. The same cached search on 8081 and then on 8181 is computed separately on each.
6. With main stopped, a worktree start is refused. With a worktree run active, main restarts and becomes ready.
7. Starting funnel from `hotel-funnel-HOT-40658-compass` is refused because the mock is missing.
8. A worktree of another repo, a launcher without the block, and a full port range each give a clear error and start nothing.

## Left to the builder

Table and field names, the exact dashboard layout within the existing page kit, and test structure.
