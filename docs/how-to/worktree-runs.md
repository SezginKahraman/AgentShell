---
type: UI
doc_kind: how-to
title: Run a service from another worktree
description: Start a second copy of a saved launcher from a git worktree on its own port, next to the main run.
tags: [worktree, launcher, ports]
---

# Run a service from another worktree

A launcher with a `worktree` block can run a second copy of its service from another git worktree of the same repo. The main run keeps its port and is not touched. MySQL, Mongo, the Redis index and the queues are shared with it.

## Start one

- Dashboard: on the launcher card click **Worktree'den başlat**, pick a branch, start. The copy appears as a row under the card with its own port.
- MCP: `start_command` with `worktree` set to the absolute path. The new address is in `worktree.ports` of the result. `list_worktrees` shows the choices.
- HTTP: `POST /api/commands/{id}/start` with `{"worktree": "/abs/path"}`.

To use another worktree copy as a dependency, pass `upstreams`: launcher id to run id. Anything not listed uses the shared service.

Ports move by 100 to 900: 2222 becomes 2322, then 2422. If the worktree has no `.env`, AgentShell links the one from the main checkout. It never opens the file.

## Stop and restart

Use the row's own buttons, or `stop_run` and `restart_run` with the run id. `stop_command`, `restart_command` and stack actions only touch the main run.

## When a start is refused

| Message | What to do |
|---|---|
| "worktree ayarı yok" | Add a `worktree` block to the launcher. |
| "önce ana servisi başlat" | The main service holds a fixed port that must be taken first. Start it. |
| "boş değer kalmadı" | Every value in `separate` is in use. Stop a copy first. |
| "precheck başarısız" | Read the output in the message. For gateway and funnel it means the branch has no provider mock. |
| "henüz hazır değil" on a main start | A worktree copy is still building and could take the main service's fixed port. Wait for it or stop it. |

## Configure a launcher

Only managed launchers without a driver can have the block. Set it with `update_command`:

```json
{"ports": [{"port": 2222, "env": "GATEWAY_LISTEN_PORT"}], "held_ports": [6060], "precheck": "..."}
```

- `ports`: ports that move, and the env that moves each.
- `held_ports`: fixed ports the main run must hold.
- `separate`: env that needs a different value in every copy, with the allowed values.
- `precheck`: runs in the worktree first; a non-zero exit refuses the start.
- `upstreams`: env that points at another launcher's service.

The command must build into `${AGENTSHELL_BIN_DIR:-<usual path>}`, otherwise the copy overwrites the main binary. An empty `ports` list removes the block.

gateway, funnel and search-core are configured. search-core gives each copy its own result cache database (`REDIS_CACHE_DB` 12, 13 or 14), so at most three copies run at once. Do not use these three numbers for anything else on the local Redis.

The session pin cache is off locally (`REDIS_PIN_DB` is not set). If it is turned on, copies share it with the main run; add it to `separate` then.

Related: [design](../superpowers/specs/2026-12-22-worktree-runs-design.md), [environments](../environments.md).
