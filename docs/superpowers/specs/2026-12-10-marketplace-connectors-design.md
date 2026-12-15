---
type: Design
doc_kind: explanation
title: Marketplace and connectors
description: One package format for apps, MCP connectors and catalog bundles, the sources they come from, how they are installed with the user's consent, how connector tools reach every agent through AgentShell, and how other teams' AIs author and verify their own connectors.
tags: [marketplace, connectors, mcp, packages, apps]
---

# Marketplace and connectors

## Why

AgentShell already runs commands, stacks, containers and conversations, and every team still wires its own tools by hand. Each Claude Code, Cursor or Codex install carries its own copy of the Jira, OpenSearch and Jenkins MCP configs, with its own copy of the tokens. Each project's local stack is described in someone's head or in a launcher only one machine has.

The marketplace closes this gap. One format describes anything AgentShell can install:
- an app (a container service with its readiness and connection details)
- an MCP connector
- a bundle of launchers, stacks, checks and HTTP requests

Anyone can write that format, and their AI can verify it. Agents can search the marketplace and ask for what they need. Nothing gets installed without the user agreeing.

The user's requirement, verbatim intent: connectors must be generic. Other teams' AIs must be able to plug in their own connectors easily, with no change to AgentShell's code.

## Goals

- **One manifest** (`agentshell-package.yaml`) for every kind of package, with a published JSON Schema.
- **Sources:**
  - built-in recipes
  - a local directory, used while authoring
  - team registries (git repositories with an index)
  - fallbacks to Docker Hub images and the public MCP Registry, clearly labelled as unverified
- **Install is a user decision.**
  - Agents may search, describe and request an install.
  - The user approves it in the dashboard after seeing what the package will run, reach and need. Secrets are entered in the dashboard, never in chat.
- **MCP connectors through AgentShell.**
  - An installed connector's tools are available to every agent through AgentShell's single MCP connection, namespaced.
  - Every call is visible on the dashboard, and tools marked as writes can require approval.
  - Tokens stay in AgentShell.
- **An authoring kit** that another team's AI can use without help:
  - `package_init` (scaffold), `package_validate` (schema plus a real dry run), `package_test` (install into a throwaway instance and run its checks) and `package_pack`.
  - A CLI equivalent and one reference document with worked examples.

## Non-goals (v1)

- A hosted public marketplace or ratings. Registries are git repositories that a team owns.
- Payment, licensing, signing with a PKI. v1 records the source and the content digest, and shows trust by source.
- Packages that run arbitrary host binaries outside a container or an MCP server process. App packages are compose-based.
- Remote Docker hosts (same limit as the Docker driver).
- Auto-update. Updates are offered, and the user applies them.

## Approaches

| | Approach | Trade-off |
|---|---|---|
| A | Hard-code a set of integrations in Go (Jira client, Postgres recipe...) | Fast for the first five. Every new connector needs an AgentShell release, which is the opposite of what the user asked. |
| B | Separate formats per kind: an app recipe, an MCP config, a catalog bundle | Each format stays simple. Authors learn three formats, cross-kind packages (an app plus its MCP connector, a stack plus its checks) are impossible, and trust and consent are built three times. |
| **C** | **One package manifest whose `provides` list holds typed capabilities (app, mcp, catalog); sources, consent, install and authoring are shared** | **Chosen.** New kinds are added as new capability types without touching sources, consent or the authoring kit. A team can ship "our service + its MCP connector + its test checks" as one package. |

The apps shelf keeps the approach agreed on 2026-12-09:
- curated recipes first
- a raw Docker Hub image as a labelled fallback
- an agent can turn a working raw image into a recipe

For connectors, AgentShell acts as the gateway: the "power strip" model from the same conversation. Agents do not each install the MCP server.

## The manifest

```yaml
apiVersion: agentshell.dev/v1
kind: Package
name: enuygun/jira            # <publisher>/<slug>, lowercase, unique per source
version: 1.2.0                # semver
title: Jira (jira.enuygun.tech)
description: Okuma ve yorum araçlarıyla şirket Jira'sı.
publisher: Enuygun Hotel
tags: [jira, issues]
icon: issues                  # one of a fixed icon set, or a relative SVG path

parameters:                   # asked once at install, stored per instance
  - name: JIRA_URL
    type: string              # string | secret | int | bool | choice | path
    default: https://jira.enuygun.tech
    description: Jira adresi
  - name: JIRA_TOKEN
    type: secret              # entered in the dashboard only; never shown to agents
    description: Kişisel erişim anahtarı

requires:
  agentshell: ">=0.3.0"
  docker: false
  binaries: [node]            # checked with PATH lookup before install
  packages: []                # other packages, by name and version range

permissions:                  # shown to the user before install; enforced where AgentShell can
  network: [jira.enuygun.tech]
  filesystem: []              # paths the package may mount or read
  exec: []                    # executables the package starts (stdio connectors)

provides:
  - type: mcp
    id: jira
    transport: http           # stdio (command, args, env) | http (url, headers)
    url: https://mcp-hub.enuygun.tech/jira/mcp
    headers:                  # secrets go in headers or env, never in command, args or url
      JIRA_URL: ${JIRA_URL}
      JIRA_TOKEN: ${JIRA_TOKEN}
    expose: on_demand         # direct | on_demand (see Gateway)
    tools:
      allow: ["jira_*"]       # glob; default all
      writes: [jira_add_comment, jira_transition_issue, jira_update_issue]   # need approval when the instance asks for it
    checks:
      - tool: jira_get_issue
        args: { issue_key: "${TEST_ISSUE:-HOT-1}" }
        expect: ok

  - type: app
    id: postgres
    compose: compose.yaml     # relative to the package
    services: [db]
    ready:
      - service: db
        kind: docker_health   # docker_health | tcp | http | log
    connection:               # rendered after start, shown to the user and the requesting agent
      DATABASE_URL: "postgres://app:${DB_PASSWORD}@127.0.0.1:${port:db:5432}/app"
    stop_policy: stop

  - type: catalog
    id: hotel-stack
    bundle: catalog.json      # the existing apply_catalog bundle format
```

Rules:
- Parameter references use `${NAME}`. `${port:<service>:<container port>}` resolves the published host port, and `${NAME:-default}` is allowed.
- Secrets only flow into env, stdin or headers of the process AgentShell starts. They never appear in argv, logs or MCP results; the validator rejects a secret reference in `command`, `args` or `url`. This reuses the existing secret parameter binding.
- `${port:...}` is valid only in an app's `connection` values. App compose files publish ports as `127.0.0.1::<port>` and AgentShell reads the allocated port back.
- `ready` entries take `port`, `path`, `contains` and `timeout_seconds` as their kind needs. An `app` capability requires `requires.docker: true`.
- A package directory is the manifest plus the files it references. Its content digest (sha256 over a canonical file list) identifies the installed version.
- Unknown fields are errors. Each capability type has its own schema block. New types are additive: a v1 AgentShell rejects a package that requires a capability type it does not know, with a clear message.

## Sources

| Source | Where | Trust badge |
|---|---|---|
| Built-in | embedded in the binary (`packages/builtin/*`) | Yerleşik |
| Local | `~/.agentshell/packages/<name>/` and any directory the user adds; used while authoring | Yerel |
| Team registry | a git URL with `index.yaml` (name, version, path, digest), added in Settings; fetched on demand and cached | Ekip: <registry name> |
| Docker Hub | image search as a fallback for apps; turned into a raw app package on the fly | Ham imaj (doğrulanmamış) |
| MCP Registry | the public registry's `server.json`, mapped to an `mcp` capability | Topluluk (doğrulanmamış) |

Search merges all sources, verified first. Each result carries its source and digest.

## Install and consent

1. An agent or the user asks for a package and version, and the dashboard shows the install sheet:
   - what will run (compose services and images, or the MCP command)
   - permissions
   - requirements, and whether each one is met
   - the parameters to fill, with secrets entered here
   - the source and its trust badge
2. **The user approves.**
   - An agent's request (`install_package`) creates a pending install. The agent's call returns `pending_approval` with a dashboard link, and the agent can wait on it.
   - Nothing is downloaded or started before approval.
   - Per-source auto-approve exists in Settings. It is off by default, and it is never offered for the unverified sources.
3. **AgentShell materialises the instance.**
   - An `app` becomes a Docker-driver launcher (and a stack when it has several services).
   - `mcp` becomes a connector instance.
   - `catalog` is applied through `ApplyCatalog` into a collection named after the package.
   - Every created object records the instance id, so uninstall is exact.
4. **Checks run:** readiness for apps, `checks` for MCP (start, list tools, run the declared check calls). Their results land on the instance page.
5. **Update:** a newer version from the same source shows "Güncelle". The user sees the diff of the manifest and the permissions before applying it.
6. **Uninstall:**
   - Removes what the instance created.
   - Container volumes are kept unless the user ticks "verileri de sil", which is a separate confirmation.
   - Secrets are deleted with the instance.

**Security note on secrets.** Secret values are masked in every agent-readable response and in the log of any process that receives them through `package_env` (the exact value and its URL-encoded forms are replaced with `•••` before the log is written). This protects against accidental exposure, not against a deliberately hostile local agent: the instance `.env` belongs to the same OS user, and an agent that can run code can read it or print a re-encoded value.

## Gateway: connector tools for every agent

- **Connector processes:** AgentShell starts each enabled MCP connector as a managed process (stdio) or a client (http), owned by the instance and visible like any Run.
- **Tool names:** connector tools reach agents through AgentShell's existing MCP server, named `<instance>__<tool>`.
- **Tool list size:** two exposure modes keep it small.
  - `direct`: the connector's allowed tools are listed in AgentShell's tool list.
  - `on_demand` (the default): only two generic tools are listed, `connector_search(query)` (returns matching tools with their schemas) and `connector_call(tool, arguments)`. A connector with 40 tools costs the agent two tool slots.
- **Every call is a visible event:** it records the agent session, connector, tool, duration, status and a size-capped, secret-scrubbed argument summary. It shows on the instance page, and on the agent's page as a milestone.
- **Approval:** tools listed in `writes` can require approval per instance ("Yazan araçlar onay ister"). An agent's call then waits for approval in the dashboard, like a chat permission request, and times out with a clear error.
- **Secrets:** they are injected into the connector process only. A connector's result is passed through as-is; AgentShell does not try to interpret it.
- **Failures:** a connector that crashes is restarted with backoff. Repeated crashes disable it and show the reason. Calls during a restart fail fast.

## Authoring kit (for other teams' AIs)

The agent-facing MCP tools, also available as `agentshell pkg <verb>`:

- `package_init(name, kind, description)`: writes a manifest skeleton and example files into the local source. For `app`, from an image or a compose file. For `mcp`, from a command or URL, or from a `server.json`. It also returns the schema URL.
- `package_validate(path)`:
  - schema validation with precise, Turkish, field-path errors
  - a dry run: compose config resolves; the MCP server starts, initialises and lists tools; parameter references all resolve; permissions cover what the package actually starts
  - returns the problems as a list the AI can act on
- `package_test(path, parameters?)`:
  - installs into a throwaway instance (namespaced ports and project, no auto-approve bypass: the user approves the test install once per package digest)
  - runs readiness and checks, reports, and uninstalls
- `package_pack(path)`: produces the registry entry (index line, digest) and the folder to commit to a team registry. Publishing is a git push the user or the agent does with the user's approval; AgentShell never pushes on its own.

Documentation:
- `docs/connectors.md` is the single reference: concepts, the manifest field by field, and three complete examples (a Postgres app, an HTTP MCP connector with a token, a team bundle with a stack and checks).
- It also covers the validate and test loop, and common errors with fixes.
- The schema is served at `/api/marketplace/schema` and embedded in the binary.

## Dashboard

- **New sidebar group MARKETPLACE:** Keşfet · Kurulu · Kaynaklar.
- **Keşfet:**
  - search plus filters: type (Uygulama, Bağlayıcı, Paket) and source/trust
  - cards with icon, title, publisher, trust badge, type and a short description
  - the detail page shows capabilities, permissions, parameters, tools (for MCP, from the last validate or check run), versions and the install button
- **Kurulu:**
  - instances with status, version, update available, and tool calls today
  - instance page: settings (parameters, exposure mode, write approval), logs, checks, tool call history, update and uninstall
- **Kaynaklar:** the built-in and local directories, team registries (add by git URL; branch or tag), fallback toggles and per-source auto-approve.
- **Onay bekleyenler:**
  - pending installs and tool-call approvals appear in the existing "senden bekleyen" count
  - each one opens a sheet

## Phases

| Phase | Delivers |
|---|---|
| M1 | Manifest, schema, validator; built-in and local sources; install, consent and uninstall for `app` and `catalog`; Keşfet/Kurulu UI; agent tools `search_marketplace`, `describe_package`, `install_package` (pending approval). Three built-in recipes: Postgres, Redis, Mailpit. |
| M2 | `mcp` capability and the gateway: stdio and http connectors, secrets, `direct` and `on_demand` exposure, call events, write approval, restart policy. Two reference connectors: a generic HTTP MCP with a header token, and a stdio one. |
| M3 | Team registries (git), update flow with diff, Docker Hub and MCP Registry fallbacks, "turn this raw image into a recipe". |
| M4 | Authoring kit: `package_init`, `package_validate` dry run, `package_test`, `package_pack`, the CLI, `docs/connectors.md` with the three examples. |

M4's validator core (schema plus field errors) already lands in M1, because install needs it. M4 adds the dry runs and the agent-facing kit.

## Decisions made without the user (the user delegated the design on 2026-12-10)

- **The manifest is YAML.** Authors and AIs write it by hand; JSON is accepted too.
- **`on_demand` is the default exposure,** to protect agents' context.
- **Unverified sources can never be auto-approved.**
- **App packages are compose-only.** They ride on the Docker driver.
- **AgentShell never pushes to a registry.** Publishing stays a git step under the user's control.
- **Volumes survive uninstall by default.**

## Open for later

- Signing packages: a registry-level key plus a digest pin.
- Per-agent connector visibility (this conversation sees Jira, that one does not).
- Rate limits per connector.
- Connector calls are not recorded as agent-session milestones in v1: a call is stored with a caller label ("ajan:<client>") and shows on the instance page, but the agent's own page gets no milestone and the call is not tied to the agent session.
