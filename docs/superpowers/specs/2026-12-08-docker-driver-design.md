---
type: Design
doc_kind: explanation
title: Docker driver
description: Why Docker launchers move from shell commands to a driver that reads container state, health and events from the Docker Engine API.
tags: [docker, runtime, lifecycle, stack, readiness]
---

# Docker driver

AgentShell treats a container like a process it cannot see. A Docker launcher today is an `external` launcher whose command is `docker compose up -d <service>` and whose stop command is `docker compose stop <service>`. The start Run completes in about a second, and from then on AgentShell knows only whether the expected ports are open (`snapshotExternalPorts`, `observeExternalPortHealth` in `internal/runtime/manager.go`).

That gap has already cost us three times on the hotel infrastructure:

- **Port open is not service ready.** RabbitMQ opens 5672 before AMQP is ready, and indexes and funnel die with `Exception (501) EOF`. The RabbitMQ launcher now hides a shell loop that polls `docker ps --filter health=healthy` inside its start command.
- **Stop stops the wrong thing.** Stopping the infrastructure stack stopped Vault too, and every `restart_stack` re-sealed it.
- **Outside changes are invisible.** A container stopped from OrbStack, or one that crashed, still shows the last start Run as completed and the card as running until a port check notices.

## Goal

A Docker launcher's card always shows what Docker says: which containers exist, whether they run, whether they are healthy and why they stopped. A stack waits on real health, not on an open port. Docker launchers can be created from a compose file instead of being hand written.

## Non-goals (v1)

- Creating containers without compose (images, networks and volumes stay compose's job).
- Remote Docker hosts (tcp, ssh), Podman, Windows.
- CPU and memory stats per container.
- Editing compose files from AgentShell.
- The app package format and the marketplace. They build on this driver and get their own design.

## Approaches

| | Approach | Trade-off |
|---|---|---|
| A | Keep shell launchers, add better checks (health polling scripts, gates) | Cheapest. The card still cannot see outside stops or crashes, and every launcher repeats the same shell loop. |
| **B** | **Compose creates the containers; AgentShell manages them through the Engine API** | **Chosen.** Compose already solves image, network and volume creation and labels every container with its project and service. AgentShell only needs about eight Engine API endpoints to observe and control them. |
| C | AgentShell creates containers itself (compose-go or its own orchestrator) | Reimplements compose. Large, and diverges from what the team runs by hand. |

Within B, a small Engine API client over the Unix socket is chosen over the official Docker Go SDK. The SDK pulls a large dependency tree for the handful of calls we need.

## Model

`CommandDefinition` gains a `driver` field and a `docker` block:

```json
{
  "driver": "docker",
  "cwd": "/Users/.../hotel-docker",
  "docker": {
    "compose_files": [],
    "compose_profiles": [],
    "compose_project": "hotel-docker",
    "compose_services": ["redis-master", "redis-slave1", "redis-slave2", "redis-sentinel"],
    "containers": [],
    "stop_policy": "stop"
  }
}
```

- `driver` is empty (the current process driver) or `docker`.
- Exactly one of `compose_services` or `containers` is set.
  - With `compose_services`, start runs compose in `cwd`. Each entry of `compose_files` becomes one `-f` flag and each entry of `compose_profiles` one `--profile` flag. When both are empty, compose's own defaults apply (`compose.yaml` and `.env` in `cwd`).
  - `compose_project` is derived, not typed. On save, AgentShell runs `docker compose [flags] config --format json` and stores the `name` it returns. On save, that same output also checks that every listed service exists.
  - Containers are identified by the labels `com.docker.compose.project` (equal to `compose_project`) and `com.docker.compose.service`. The project name is used rather than `working_dir`, so symlinked directories and multi-file setups still match.
  - `containers` names plain containers that compose does not manage, such as `hotel-php` and `nginx`.
- A container may belong to only one docker launcher. Saving a launcher whose services or containers another docker launcher already claims returns 409 and names that launcher.
- `stop_policy` is `stop` (default) or `keep`. `keep` means stopping a stack leaves this launcher running. The card's own Stop button still stops it, after a confirmation that names the launcher.
- For a docker launcher, `command`, `lifecycle_mode`, `stop_command`, `restart_command` and `concurrency_policy` are not used. Validation rejects a non-empty `stop_command` or `restart_command` so the old and new models cannot mix on one launcher. `expected_ports` stays optional and is informational only.

## Engine API client

**Socket discovery**, in order:

1. `DOCKER_HOST`, only the `unix://` scheme.
2. `~/.orbstack/run/docker.sock`
3. `~/.docker/run/docker.sock`
4. `/var/run/docker.sock`

The first socket that answers `GET /_ping` wins. If none answers, docker launchers show "Docker is not reachable" with the paths tried, and starting one fails with the same message.

**Endpoints:**

- `/_ping`
- `/version`
- `GET /containers/json?all=1&filters=...`
- `GET /containers/{id}/json`
- `POST /containers/{id}/start`, `/stop?t=10`, `/restart`
- `GET /events?filters={"type":["container"]}` as a stream
- `GET /containers/{id}/logs?follow=1&stdout=1&stderr=1&since=...` as a stream

Non-TTY log streams use Docker's 8-byte multiplex header and must be demultiplexed.

## Lifecycle

**Start**

1. *compose_services:* run `docker compose up -d --no-deps <services>` in `cwd` as a normal task Run, linked to the launcher, so creation output is visible. `DOCKER_HOST` points at the discovered socket. The `docker` binary is looked up in `PATH`, then in `~/.orbstack/bin`.
   *containers:* `POST /containers/{id}/start` for each container. A missing container fails the start and names it.
2. Create one long-lived Run for the launcher: `Shell: "native/docker"`, kind `service`, `LifecycleAction: "start"`. It stays active while its containers live, unlike today's external start Run, which completes at once.
3. Attach a log follower per container to the Run's stdout file. Lines are prefixed with `[service]` when there is more than one container.

**Run state from Docker**

| Containers | Run status | Readiness |
|---|---|---|
| All running, all `healthy` or without a healthcheck | running | ready |
| Any health `starting` | running | waiting |
| Any `unhealthy` | running | waiting, card shows "unhealthy" with Docker's last health log line |
| Stopped by AgentShell | stopped | |
| Exited on its own or stopped outside AgentShell | failed, `StopReason` "container X exited (code N)" or "stopped outside AgentShell" | |

A container without a healthcheck counts as ready once it runs. The card shows "no healthcheck" so the weaker guarantee is visible.

**Events.** One goroutine follows `/events` for the whole Runtime and maps container IDs to active Runs. On `die`, `stop`, `health_status`, `start` and `destroy` it re-inspects the container and updates the Run, then publishes the change on the existing SSE `run` channel. If the stream drops, it reconnects with backoff and does a full resync, so a missed event cannot leave a card stale.

**Stop and restart.** Stop calls `/stop` per container in reverse member order. Restart calls `/restart`. Both mark the action as AgentShell's own, so the resulting `die` event is not reported as an outside stop.

**Adoption.** At Runtime start and after every resync, a docker launcher whose containers run without an active Run gets an attached Run with `StopReason` empty and a "started outside AgentShell" note. The card then always matches Docker. Docker identity is exact, unlike ports, so attribution is safe here.

**Runtime restart.** In `reconcile()`, active docker Runs are not marked unknown. They are re-inspected. Running containers keep their Run and get new log followers starting at the current time. Stopped ones close the Run with "stopped while the Runtime was offline".

**Start on a running launcher.** If the launcher already has an active Run (started by AgentShell or adopted), Start returns that Run as `already_running` and does not run compose. A separate **Recreate** action runs `docker compose up -d --no-deps --force-recreate <services>`. It picks up compose config changes on purpose, never by accident.

**Partial exits.** A launcher with several containers keeps one Run.

| Situation | Run |
|---|---|
| Some containers exit, at least one still runs | Stays `running` with readiness `waiting`. The card shows "degraded" and names the exited containers with their exit codes |
| Every container has stopped | Closes as described in the state table above |

Stop and Restart always act on all of the launcher's containers.

**Restart policies.** A container with `restart: always`, `unless-stopped` or `on-failure` produces `die` and then `start` when it crashes. Handling:

- After `die`, the Run does not fail at once. Readiness goes to `waiting` and the card shows "restarting (n)".
- The Run fails only if the container is still not running 30 seconds after the `die`, or if Docker reports it as `exited` with its restart policy exhausted.
- The restart count is kept on the Run.

**Stop intent is durable.** Before calling `/stop`, AgentShell saves the Run as `stopping`. A `die` that arrives while the stored Run is `stopping` is AgentShell's own stop, even if the Runtime crashed and restarted in between.

**Run model fit.**

- `Active()` stays status based and needs no change.
- Docker Runs have no `RootPID`, so `reconcile` and `observe` skip the process and listener path for `Shell: "native/docker"` and use the driver instead.
- Stopping a docker Run directly does the same as stopping its launcher: all of its containers stop.
- `promote_run` rejects docker Runs, because they already come from a launcher.

**Docker unreachable at Runtime start.** Active docker Runs are marked `unknown` with "Docker is not reachable". The driver keeps pinging with backoff. When Docker answers, it runs the normal resync, which reattaches or closes each Run.

## Stacks

`stackMemberCondition` already accepts `Readiness == ready`, so `wait_for: ready` works for docker members without changes. A member that stays `unhealthy` fails through its own `wait_timeout_ms`, as any slow member does today. The RabbitMQ shell loop is no longer needed. `StopStack` skips members whose launcher has `stop_policy: keep` and logs that it did so.

A docker Run is long lived, so a member with `wait_for: exit` would wait forever. Validation rejects `wait_for: exit` for docker members, and Convert rewrites such members to `wait_for: ready`.

## Relation to stack gates

Stack gates (feature 3) stay for conditions inside an application that Docker cannot see. Vault can be `healthy` while it is sealed. RabbitMQ readiness moves from gates to this driver. The gate's shape (a check plus a remediation URL and text) is kept free of launcher internals, so a later app package can carry it.

## Compose import

`POST /api/docker/compose/inspect` takes `cwd` and an optional file. It runs `docker compose config --format json`, which resolves includes and env, and returns per service:

- image
- published ports
- whether it has a healthcheck
- `container_name`

In the dashboard, "New launcher → From compose" lists the services. The user picks some, and gets one launcher per service, or one launcher for a picked group such as Redis. The chosen project and collection apply to all of them. Services without a healthcheck are flagged.

Existing external launchers whose command matches `docker compose up -d <services>` get a "Convert to Docker driver" action. It shows a dry-run diff first. The diff covers the launcher and every stack member whose `wait_for` changes. The live hotel catalog is converted only after the user approves it.

MCP:

- `save_command` and `update_command` accept `driver` and `docker`.
- `inspect_compose(cwd)` is read only.
- `list_commands` and `inspect_run` include container state and health.

## Dashboard

The docker launcher card shows one row per container:

- name and state
- a health badge: healthy, starting, unhealthy or no healthcheck
- published ports

Outside stops show a banner with a Start button. A Runtime-wide banner appears when Docker is unreachable.

## Errors

| Case | Behavior |
|---|---|
| No socket answers | Start fails: "Docker is not reachable (tried ...)". Cards show unreachable |
| `compose up` fails | The creation task Run fails with compose's output. No service Run is created |
| A named plain container does not exist | Start fails, naming the container |
| Compose service resolves to no container after `up` | Start fails: "compose created no container for service X in cwd" |
| Event stream drops | Reconnect with backoff, full resync |
| Docker launcher saved with `stop_command` or `restart_command` | 400 |
| Service or container already claimed by another docker launcher | 409, naming that launcher |
| Docker member with `wait_for: exit` | 400 |
| Listed compose service missing from `compose config` | 400 on save, naming the service |

## Verification

- Go tests against a fake Engine API served on a Unix socket in the test: ping, list, inspect, start, stop, an event stream and a multiplexed log stream.
- Live on OrbStack:
  - Vault, RabbitMQ (healthcheck), Redis (four services) and `hotel-php` + `nginx` (plain containers) start, become ready and stop.
  - A container stopped from OrbStack shows as stopped outside AgentShell within two seconds.
  - A Runtime restart keeps running containers attached.
  - Stopping a stack leaves a `keep` launcher running.

## Left to the builder

- Package layout for the client and driver.
- How log followers share the Run's stdout file.
- Backoff values.
- The exact card layout within the existing card style.
