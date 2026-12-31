---
type: How-to
doc_kind: how-to
title: Choose watcher models and build a flow
description: Pick the model of every watcher step, pause a watcher, and build a flow that reports or works, in the panel or by telling an agent.
tags: [agents, automation, mcp]
timestamp: 2026-12-31T10:00:00Z
---

# Choose watcher models and build a flow

The **Akışlar** page lists the background watchers and your own flows. A flow is a list of read-only agents that run one after the other: the first one looks, the others check or write, and the result comes to you. On a wide screen the flows lie on one canvas: every flow is a row from **when** over its steps to the **result**. Drag the empty space or scroll to move, and hold Ctrl or Cmd while scrolling to zoom. Press a step or the name of a flow to edit it at the right.

## Change the model of a watcher

1. Open **Akışlar** and find the watcher.
2. Pick the model and the thinking level next to the step. The next look uses them; no restart is needed.
3. To add a step, press **+** on the line after a step that accepts one (**Adım ekle** on a narrow screen). Every step sees the result of the step before it, and the last one counts.

The own steps of a watcher cannot be removed. **Kapalı / Canlı** stops and starts a watcher; what arrived in between is read when it starts again. **Ne sıklıkta baksın** changes how often it looks by day; at night it never looks more often than its own night pace. **Varsayılana döndür** removes your choices. The follow-up clock has only steps.

## Build a flow by telling an agent

Press **Ajana anlat**, or tell any agent that has the AgentShell tools what you want: what to follow, how to judge it, and what to bring to you. The agent uses these tools:

| Tool | What it does |
|---|---|
| `list_flows` | Reads flows, steps, models and the result of the last try |
| `save_flow` | Creates or changes a flow; fields that are left out stay as they are |
| `try_flow` | Runs a flow once without telling anybody |
| `delete_flow` | Removes a flow, or puts a watcher back to its defaults |

A new flow starts in **Gölge**: it looks and takes notes but tells nobody. Try it, read the result, then switch it to **Canlı**.

## Rules

- **When:** every few minutes (at least 3) or at fixed times. A flow with minutes reports a thing once. A flow with fixed times reports everything it finds each time, such as a daily summary. A time that was missed because the computer slept still runs for two hours.
- **First step:** it lists what it finds. Write there what counts and what does not, because every later step runs once for each thing in the list. One turn handles 10 things; the rest wait for the next turns.
- **Result:** a line in Meydan, a notification, a Slack answer card, or a new chat that does the work. A long text becomes a page in Meydan. Nothing goes to Slack before you approve the card.
- **A flow that works:** the steps can read almost everywhere (Slack channels, Jira, GitLab, Jenkins, Grafana, logs, files) but change nothing. To have something done, choose **İşi yapan sohbet açar** and write the task and the folder. A live flow then opens one chat for each result. The chat may use every tool and asks you before each change; the request appears in the permission window. At most two chats of one flow work at the same time, the other results wait.
- **Private Slack messages:** only you can allow a flow to read them, on the page. In such a flow, and in the Slack watcher, an agent can change the model and the time, but a new step or a changed task waits as a proposal until you press **Uygula**. The result of such a flow is not written to Meydan, where every agent reads; the message there only says that there is a new result.
- **Trouble:** a look that fails is tried again later, and you get one notification after three failures in a row. When the usage limit is reached, the flow waits and goes on where it stopped.

The service **Akışlar** in the project **Nöbetçiler** runs the flows. The design is in [the flows design](../superpowers/specs/2026-12-31-flows-design.md).
