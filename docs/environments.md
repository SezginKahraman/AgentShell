---
type: Concept
doc_kind: reference
title: Environments
description: Workspace named environment library, stack extras, member pins, and start-time merge order.
tags: [stack, environment, catalog]
---

# Environments

AgentShell keeps **one stack identity** and injects a named profile at start. `prod` is a profile name, not a remote host.

Related: [stack environments design](superpowers/specs/2026-08-21-stack-environments-design.md), [HTTP collections](http-collections.md).

## Library

One workspace document (`GET`/`PUT /api/environments`, MCP `list_environments` / `update_environments`):

- `names` — profiles such as `local`, `prod`, `stage`, and `test`. `custom` is reserved.
- `keys` — variable names defined once.
- `secret_keys` — subset of `keys` whose cells are secrets (for example `GOOGLE_TOKEN`).
- `values` — key → name → string. A missing value does not set the key; `""` sets empty. A cell whose text starts with `package hook` is shared Go for HTTP pre/post scripts. See [HTTP collections](http-collections.md).

Dashboard `GET`/`PUT /api/environments` returns full cells so **Ayarlar** can edit them. MCP `list_environments` and `get_workspace_context` replace secret cells with `***` (`redact_secrets=1` is a query parameter, not part of the path). On MCP `update_environments`, a secret cell of `***` keeps the stored value. HTTP Send interpolates the real value inside AgentShell and persists `last_result` after redacting. One-shot launcher start parameters (`type=secret`) stay separate.

Keys are `[A-Za-z_][A-Za-z0-9_]*`. `POST /api/environments/import` and MCP `import_postman_environment` merge a Postman environment file into one column without replacing the rest of the library. `LOCAL` becomes `local` and `PROD` becomes `prod`. A trailing `-LOCAL`, `-PROD`, `-STAGE`, or `-TEST` (also `_` or space) selects that column, so `HOT-CORE-LOCAL` lands in `local`. Query `column` (MCP field `column`) overrides the file name. A value with `type: secret`, or a name containing `token`, `key`, `secret`, or `password`, is added to `secret_keys`. A file AgentShell wrote (`_postman_exported_using: AgentShell`) is read by type only, so a plain value whose name contains `token` stays plain. `GET /api/environments/postman?column=<name>` writes one column as a Postman environment file (`<name>.postman_environment.json`): every key with `type: default` or `type: secret`; secret values stay empty unless `reveal_secrets=1`. Names Postman allows and this library does not, such as `User-Agent` or `X-Mobile App`, are rewritten (`User_Agent`, `X_Mobile_App`) and listed in `warnings`. Disabled values are skipped and reported. The MCP response redacts secret cells.

`apply_catalog` does not replace this library.

## Stack and member

- Stack `environment` is the default column. Stack `env` holds optional extras in the same key → name → value shape.
- Member `environment` is an optional pin. Member `env` is a single overlay map.
- `resolved_environment` is computed: the stack name when every member follows it, otherwise `custom`.

Setting the stack to a named environment clears pins and keeps overlays.

## Merge at stack start

Later layers win. **References never participate.** Env always comes from the stack owner: the viewing workspace and `visible_in` shortcuts do not supply columns, values, or merge order.

1. Launcher `CommandDefinition.Env`
2. Library values for the member’s effective name (the owner’s library; today one instance-wide document)
3. Stack extras for that name
4. Member overlay
5. One-shot start parameters

A worktree run adds its own layer (moved ports, separate values, chosen upstreams, `AGENTSHELL_BIN_DIR`) after the launcher env and before start parameters. See [worktree runs](how-to/worktree-runs.md).

Solo `start_command` does not use the library. MCP `start_stack` / `restart_stack` accept `environment` so agents switch profiles instead of cloning stacks.

## Dashboard

**Ayarlar** edits one named profile at a time. The **JSON** switch replaces that list with the whole library document (`names`, `keys`, `secret_keys`, `values`). **Dışa aktar** downloads the same document. The export dialog chooses whether non-empty secret cells are written in full or replaced with `***`; its Postman section downloads only the selected profile as a Postman environment, with secrets hidden or shown. **İçe aktar** replaces the library through `PUT /api/environments`; a Postman environment file is merged into its own column instead. A secret cell of `***` keeps the stored value. The profile dropdown sits on the right of the Environments header; selecting a name shows that profile’s values as a key list, not every profile on the same row. Seeded names (`local`, `prod`, `stage`, `test`) cannot be removed. Extra names have a trash control in the dropdown; deleting a name remaps stacks that used it. Keys also have a trash control. Mark secret turns the cell into a password field with click-to-reveal (no PIN). Values save on blur. Stack cards show a badge. The stack drawer **header** selects the named environment from the same dropdown; this is a variable profile injected at start, not a cloned stack. Running members restart after confirm. Overview extras override keys for that profile. Overview member rows start with logs closed. Click a row to open or close its live log tail; the Logs tab remains the full inspector. Orchestration edit can pin a member.
