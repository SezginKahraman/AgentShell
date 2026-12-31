---
type: Design
doc_kind: explanation
title: Flows
description: Every watcher step has a model the user can change, and an agent can build a new flow over MCP.
tags: [agents, automation, mcp]
---

# Flows: choose the model of every watcher step, build your own flow

Date: 2026-12-31. Asked for by the user: "pick Haiku for Parny and Sonnet for Slack, or build my own workflow", and "AI native: I tell Opus, it builds it over MCP".

## Goal

- Every step of a watcher has a model and an effort that the user can change. The next look uses them, without a restart.
- The user can add steps to a watcher ("Haiku writes the draft, Sonnet checks it") and build new flows.
- An agent can do all of this over MCP: list, save, try, delete.

Not a goal: a canvas with boxes and arrows, steps that write to Slack, GitLab or Jira, branches between steps.

## Approaches

1. **One ordered list of steps per flow (chosen).** Easy to say in a sentence, easy for an agent to write, and the watchers already work this way.
2. Canvas with boxes and arrows. More power than any known case needs.
3. Only a model setting per watcher. Does not give the user an own flow.

## Parts

**Flow.** Name, title, schedule, output and steps. A built-in flow belongs to code (Slack, Parny, MR, follow-ups): its steps are registered by that code, cannot be removed or moved,
and only the steps marked `open` accept added steps after them. An own flow is only data.

**Step.** Title, model, effort, instruction. All agents are read-only (`agentshell ask`). Every step runs and gets the result of the step before it. The result of the last step counts.

**First step of an own flow.** It looks and lists what it found; every item has a lasting key. With `every_minutes` an item is reported once. With `at` everything found is reported each time.
The other steps run once per item.

**Output.** `lounge` (a line in Meydan), `notify` (notification and Meydan) or `reply` (Slack answer card that waits for the user's approval). Nothing goes to Slack without that approval.

**Mode.** `off`, `shadow` (looks and takes notes, tells nobody) and `live`. A new flow starts in `shadow`.

**Try.** Runs the flow once now, tells nobody, does not mark anything as seen, and stores the result on the flow so that the agent or the user can read it.

**Private messages.** Only the user can let a flow read private Slack conversations, in the panel. An agent that changes the task of such a flow only makes a proposal, which the user
applies in the panel; otherwise an agent could make the flow read what the agent itself may not read. The result of such a flow is not shown to agents.

**Runner.** Definitions, API, MCP tools and page are in AgentShell. The runner is `skills/nobet/scripts/flow.py`: it already has the queue, the usage limit handling, the shadow mode and the
account with the Slack connection. Each look is its own process, so a server restart or a failing flow does not stop the others.

## API

| Route | Who | What |
|---|---|---|
| `GET /api/flows` | all | `{flows, models, efforts, runner}` |
| `GET /api/flows/{name}` | all | one flow |
| `PUT /api/flows/{name}` | all | create or change; fields that are left out stay as they are; `private` only from the panel |
| `DELETE /api/flows/{name}` | all | own flow: remove; built-in flow: back to its defaults |
| `POST /api/flows/{name}/try` | all | ask for one try |
| `POST /api/flows/{name}/proposal` | panel | apply or drop the change that an agent proposed |
| `PUT /api/flows/{name}/trial` | runner | result of the try |

An event of the type `flows` is published on every change.
