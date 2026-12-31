# Usage page, search everywhere, cleanup, shared event stream

Decided by the user on 2026-12-31: usage page, search everywhere, automatic cleanup of old records, a panel that opens in any number of tabs, and flows that can do whatever the user tells an agent. No backup and no quiet hours.

## Transcript scanner (shared by usage and chat search)

`~/.claude/projects/*/*.jsonl` (chats) and `*/*/subagents/*.jsonl` (helpers, counted under the parent chat). Both Claude accounts share this folder, so a chat's account is unknown.

- Incremental: table `transcript_files(path PRIMARY KEY, offset, size, at)`. Only complete lines are consumed. A file that shrank is read again from the start after its rows are removed; a deleted file keeps its usage and loses its search rows.
- Runs in the background: once at start, then every 60 s, one file at a time. The first pass over several GB must not block requests or hold the store lock for long (small transactions). Files not modified in the last 30 days are skipped in the first pass for usage, but still indexed for search.
- Lines copied by a fork (`forkedFrom` is set) are skipped for both. One API answer spans several lines with the same `message.id`; it counts once, with the last (largest) numbers. Lines with model `<synthetic>` are skipped.

## Usage

Table `usage_hours(hour, source, source_id, step, model, account, calls, input, cache_write, cache_read, output, cost, PRIMARY KEY(hour, source, source_id, step, model, account))`. `source` is `chat` (id = session), `flow` (id = flow name, step = step id) or `check` (follow-ups, id = work item). Rows older than 90 days are deleted.

`agentshell ask` and the follow-up checker switch to `--output-format=stream-json --verbose`, read `modelUsage` and `total_cost_usd` from the `result` line and the limits from `rate_limit_event`, and report them. `ask` posts to `POST /api/usage` (local, same guard as the other runner endpoints) with new flags `-flow NAME -step ID`; a failed report never fails the ask.

Cost is the list price in USD and only serves as a weight; the page shows shares, not money. Per 1M tokens, input / output: Haiku 5.5 0.10 / 0.50, Sonnet 5.x 2 / 10, Opus 5.5 and 5.6 4 / 20, Fable 5.2 8 / 40; other models by family. Cache write: 1.25 x input for 5 minutes, 2 x for 1 hour (`usage.cache_creation`). Cache read per 1M: Haiku 0.01, Sonnet 0.10, Opus 0.20, Fable 0.20. Haiku above 100K prompt tokens costs five times as much.

Limits: table `usage_limits(account PRIMARY KEY, data, at)`. The account key is the Claude config folder; its shown name is the part before `@` of `oauthAccount.emailAddress` in that folder's `.claude.json` (`~/.claude.json` for the default folder), and only that field is read. `rate_limit_info.unifiedWindows.{five_hour,seven_day}` has `utilization` (0..1) and `resetsAt` (unix seconds). An account with usage since its last reading and no reading for 30 minutes is probed with one tiny Haiku call (`--no-session-persistence --setting-sources=project`, no tools). A window that passes 80 % or 95 % sends one notification per window and threshold.

`GET /api/usage?days=1|7|30` (panel only):

```json
{"since": "...", "limits": [{"account": "x", "at": "...", "five_hour": {"used": 0.16, "resets_at": "..."}, "seven_day": {"used": 0.94, "resets_at": "..."}}],
 "models": [{"id": "claude-opus-5-6", "name": "Opus 5.6", "share": 0.71}],
 "days": [{"day": "2026-12-31", "cost": 1.0, "models": {"claude-opus-5-6": 0.7}}],
 "sources": [{"source": "chat", "id": "...", "title": "...", "share": 0.2, "calls": 10, "models": {"claude-opus-5-6": 1.0}, "steps": [{"id": "draft", "title": "...", "model": "...", "share": 0.1, "calls": 3}]}],
 "scanning": false}
```

`share` is of the period's total cost. `days` has every day of the period; for `days=1` it holds hours (`"day": "2026-12-31T15"`). Shares inside `models` of a day or source are fractions of that row. At most 50 sources; the rest is one row with source `other`.

## Search everywhere

`GET /api/search?q=...` (panel only; no MCP tool, because chats contain private Slack messages and flow steps may call every reading tool):

```json
{"groups": [{"kind": "work_item|lounge|page|chat", "total": 12, "hits": [{"id": "...", "title": "...", "text": "snippet with the match", "at": "...", "session_id": "", "message_id": 0}]}], "scanning": false}
```

At most 8 hits per group, newest first among equal matches; one chat appears once, with its best line. All words must match, prefixes count, and Turkish letters and case are folded (`odeme` finds `Ödeme`, `internal` finds `İnternal`).

Chats: a contentless FTS5 table over the text of user and assistant lines (no tool input, tool output, thinking, helper lines or system reminders), with file and byte offset; the snippet is read from the transcript. Work items: key, title, status and next texts, updates. Lounge: messages, answered ones and those under Bakılanlar included. Pages: title and current content.

## Cleanup

Once an hour, finished runs older than 30 days are deleted with their folder and their row. A run stays while it is running, or while it is the last run of its command, check or stack. The setting `run_retention_days` (0 = never, 7, 14, 30, 90) is in Settings with the space used. Files under `~/.agentshell/files` are not touched: messages and cards show them.

## One event stream for all tabs

A browser opens at most six connections to one address, so the seventh tab hung. One tab holds `/api/events` (Web Locks) and passes the events to the others over a `BroadcastChannel`; when it closes, another takes over and all tabs reload as after a reconnect. Without these APIs each tab connects by itself, as before.
