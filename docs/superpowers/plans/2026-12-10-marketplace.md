# Marketplace Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One package format (app, mcp, catalog) with sources, consent-gated install, an MCP gateway for connector tools, and an authoring kit other teams' AIs can use.

**Architecture:**
- A new `internal/marketplace` package owns the manifest types, the schema, the validator, the sources and the resolver.
- Install materialises a package into existing objects: Docker-driver launchers and stacks, catalog bundles, and, from M2, connector instances. Every created object records its instance id.
- Agent tools live in `internal/mcpserver`. Consent goes through a pending-install record that the dashboard approves.

**Tech Stack:** Go (store on SQLite, MCP server, Docker driver), React + Vite dashboard (pageKit / ui.ts Wingie kit), vitest, Playwright.

**Spec:** docs/superpowers/specs/2026-12-10-marketplace-connectors-design.md

## Global Constraints

- Identifiers are in English. UI copy, errors, hints and comments are in Turkish. No em-dash in docs.
- Secrets never go into argv, logs, MCP results, the DB in plain form beyond the existing secret store, or chat. Secret parameters are entered in the dashboard only.
- Nothing is downloaded, pulled or started before the user approves an install in the dashboard. Unverified sources (Docker Hub, MCP Registry) can never be auto-approved.
- Agent-facing endpoints keep the existing MCP client guard. Dashboard-only actions (approve, uninstall, set secret) keep the Origin/Host guard.
- Unknown manifest fields are errors, and every error carries a field path (`provides[1].ready[0].kind`).
- Uninstall removes exactly what the instance created. Volumes survive unless the user confirms "verileri de sil".
- Tests first, then `go test ./... -count=1`, `npm run build`, vitest and Playwright before each commit.

## Review Focus

1. A manifest that references a missing file or parameter: validate must name the path; install must refuse, with nothing created.
2. A package installed twice with different parameters: two instances, no object name collision, uninstall of one leaves the other intact.
3. Approving an install after the package changed on disk (digest mismatch): refuse, and show "paket değişti, yeniden incele".
4. An app whose container never becomes healthy: the instance shows "hazır değil" with the readiness reason. Created objects stay for inspection until the user uninstalls.
5. A secret parameter: never present in the API responses agents can read, in logs, or in compose argv. Delivered through env or a file.

---

## M1: format, sources, apps and bundles, consent, UI

### Task M1.1: Manifest types, schema and validator

- `internal/marketplace/manifest.go`: the `Package`, `Parameter`, `Requires`, `Permissions` and `Capability` types, the latter a tagged union over `app`, `catalog`, and `mcp` (parsed now and installed in M2). YAML and JSON parsing with unknown-field rejection.
- `schema.json` embedded and served at `GET /api/marketplace/schema`.
- `Validate(dir) []Problem{Path, Message}`: schema rules, name and semver format, referenced files exist inside the package dir (no `..` escapes, no symlinks out), `${...}` references resolve to parameters or known functions (`port:<svc>:<port>`), `permissions.exec` covers the `mcp` command, and an `app` compose file parses and the listed services exist in it.
- `Digest(dir)`: sha256 over the sorted relative paths and contents.
- Tests: table-driven valid and invalid manifests, each invalid one with its expected path.

### Task M1.2: Sources and search

- Built-in source: embed `packages/builtin/{postgres,redis,mailpit}` (compose plus manifest, Docker healthchecks, connection outputs).
- Local source: `~/.agentshell/packages/*`, plus extra dirs from the setting `marketplace_local_dirs`.
- `Search(query, filters)` merges the sources, verified first. `Describe(name, version)` returns the manifest, digest, source, trust badge and validation problems.
- HTTP: `GET /api/marketplace/packages?q=&type=&source=` and `GET /api/marketplace/packages/{source}/{name}`.
- Tests: search ordering, the same name from two sources, an invalid local package listed with its problems.

### Task M1.3: Instances, pending installs, materialise and uninstall for app and catalog

- Store tables: `package_instances` (id, name, version, source, digest, params as non-secret JSON, status, created_at) with secrets in the existing secret store keyed by instance; `package_installs` (pending/approved/rejected/failed, requested_by session or user, digest at request); `package_objects` (instance_id, kind, object_id).
- Install for `app`: Docker-driver launcher(s) with a compose project named `as-<instance>` and published ports allocated per instance; a stack when there are several services. Readiness comes from `ready`; the connection outputs are rendered after ready.
- Install for `catalog`: ApplyCatalog into a collection named after the instance.
- Approve: re-check the digest, run the requirements check, materialise, start, check, then write the status. Uninstall removes the `package_objects` rows in reverse order; volumes are removed only with the explicit flag.
- Dashboard-only endpoints: approve, reject, uninstall, set parameter/secret. Agent-readable: list instances, instance status, rendered connection outputs, with secret parts masked.
- Tests: the Review Focus items 1 to 5, a double install, and an uninstall with and without volumes, using a fake Docker driver.

### Task M1.4: Agent MCP tools

- `search_marketplace(query, type?)`, `describe_package(name, source?, version?)`, `install_package(name, source?, version?, parameters? (non-secret only))` returns `{install_id, status: pending_approval, dashboard_url}`. `get_install(install_id)` returns its status and, once ready, the connection outputs (secrets masked). `list_installed()`.
- The descriptions are in Turkish and tell agents: installs need the user's approval; never ask the user for a secret in chat; point them to the dashboard link.
- Tests: an install request never starts anything; a secret passed as a parameter is rejected with a hint.

### Task M1.5: Dashboard (Keşfet, Kurulu, install sheet, approvals)

- Sidebar group MARKETPLACE: Keşfet, Kurulu, Kaynaklar (only built-in and local in M1).
- Keşfet: search, type and trust filters, cards, detail page.
- Install sheet: what will run, permissions, requirements with their state, parameters (secret inputs), source badge; Onayla / Reddet.
- Pending installs join the "senden bekleyen" count and the Agents hero logic.
- Kurulu: the instances list, plus an instance page with status, readiness, connection outputs (copy), created objects with links, logs, and Kaldır (with the "verileri de sil" confirm).
- vitest for the sheet and the filters; Playwright: install the built-in Redis in demo mode, see it ready, uninstall.

## M2: MCP connectors and gateway (task level)

- M2.1 Connector instances: stdio and http clients, process lifecycle as Runs, restart with backoff, crash disable.
- M2.2 Gateway in the MCP server: `direct` tools `<instance>__<tool>`; `on_demand` `connector_search` / `connector_call`; tool allow globs.
- M2.3 Call events and approval for `writes`; argument summary scrubbing; timeouts.
- M2.4 Dashboard: connector instance page (tools, calls, exposure, write approval), checks.
- M2.5 Two reference connectors as built-ins: a generic HTTP MCP with a header token, and a stdio example.

## M3: registries and fallbacks (task level)

- M3.1 Team registries: git fetch/cache, `index.yaml`, Kaynaklar UI, per-source auto-approve (verified only).
- M3.2 Update flow with manifest and permission diff.
- M3.3 Docker Hub and MCP Registry fallbacks, unverified badge; "ham imajı tarife çevir".

## M4: authoring kit (task level)

- M4.1 `package_init` scaffolds for app, mcp and catalog.
- M4.2 `package_validate` dry runs (compose config, MCP initialise plus tools/list, reference resolution).
- M4.3 `package_test` throwaway install with checks; `package_pack` registry entry.
- M4.4 `agentshell pkg` CLI; `docs/connectors.md` with three complete examples.
