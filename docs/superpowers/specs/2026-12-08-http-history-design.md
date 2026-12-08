---
type: Design
doc_kind: explanation
title: HTTP response history
description: Why every saved HTTP request keeps its last few responses and how two of them are compared.
tags: [http, history, compare]
---

# HTTP response history

`last_result` holds one response per request, and every send overwrites it. "What did this endpoint return yesterday?" has no answer, and the compare view introduced for local versus prod can only compare two fresh sends.

## Goal

Every saved HTTP request keeps its last N responses. Any two of them can be opened in the existing compare view. N is a workspace setting, 5 by default.

## Non-goals (v1)

- HAR import.
- History for checks and for compare runs. Checks keep their Run logs; compare results are not stored.
- History that survives deleting the request.

## Model

A new table `http_request_history`. Each row has:

- `id`, `request_id`, `created_at`
- `environment`: the profile name that resolved the variables
- `method`, `url`
- `status`, `duration_ms`
- `headers`, `body`, `truncated`
- `error`

`url`, `headers`, `body` and `error` are redacted with the library's secret keys, exactly like `last_result`. The body is capped at the same limit as Send.

**Recording.** Every call of `SendHTTPRequest` writes one row: the dashboard Send and MCP `run_http_request` both go through it. The insert is followed by pruning the request's rows down to the limit, oldest first.

**Deletion.** Deleting a request deletes its history.

**Limit.** A workspace setting `http_history_limit`, an integer from 1 to 50, default 5. Lowering it prunes on the next send of each request, not all at once.

## Surfaces

**HTTP API**

- `GET /api/http-requests/{id}/history`: summaries, newest first, without bodies.
- `GET /api/http-requests/{id}/history/{entry_id}`: one full entry.
- `POST /api/http-requests/{id}/history/compare` `{left, right}`: returns the same shape as the compare endpoint, built from the two stored entries. No request is sent. The path diff reuses `DiffJSONBodies`, with the same "not JSON" and "truncated" notes.
- `GET /api/settings` and `PUT /api/settings` read and write workspace settings. The backend has no settings store yet, so this adds a small key-value `settings` table. Its first and only key is `http_history_limit`.

**MCP**

`list_http_history(request_id)` returns summaries only. Agents that need a body send the request again.

**Dashboard**

- The response pane gets a History control. It lists time, environment, status and duration per entry.
- Clicking an entry shows it in the pane, marked as a past response.
- Selecting two entries and pressing Compare opens the existing compare view in history mode. History mode has no environment pickers and no run button, and the side headers show the entry times.
- The limit appears in Settings next to the other HTTP options.

## Errors

| Case | Behavior |
|---|---|
| Limit outside 1–50 | 400 |
| Compare with an entry of another request | 404 |
| History write fails | The send still returns its result; the failure is logged |

## Left to the builder

- The index on `(request_id, created_at)`.
- Where exactly the History control sits in the pane header.
