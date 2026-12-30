---
type: Changelog
doc_kind: reference
title: Documentation log
description: Dated one-line summaries of significant documentation changes.
tags: [docs]
timestamp: 2026-08-17T17:20:00Z
---

# Documentation log

- 2026-08-17: Documented stack-to-stack `depends_on_stacks` start gate in the orchestration reference.
- 2026-08-17: Added stack prerequisite design spec (`depends_on_stacks`).
- 2026-08-21: Added stack environments design spec (workspace library, stack extras, member pins).
- 2026-08-21: Documented the workspace environment library and stack start merge order.
- 2026-08-21: Added HTTP collections design spec (request catalog, stack bind, interpolation).
- 2026-08-21: Documented HTTP collections as an API client distinct from checks and launcher folders.
- 2026-08-21: Documented curl import for HTTP collections (`import_http_request`).
- 2026-08-21: Seeded workspace environment names `local`, `prod`, `stage`, and `test`.
- 2026-08-21: Documented equivalent curl display for a saved HTTP request.
- 2026-08-21: Documented two-way sync between an HTTP request editor and its curl.
- 2026-08-21: Documented the stack drawer HTTP tab for bound collection requests.
- 2026-08-21: Stack drawer header selects the environment profile; Overview shows a live log tail under started members.
- 2026-08-21: Removed the empty Global catalog from the Projects scope rail.
- 2026-08-21: Documented collapsing the main sidebar (pin, icon rail, hover expand).
- 2026-08-21: Documented tag filters on launcher and test lists.
- 2026-08-21: Settings environment library is one card per key with labeled profile fields.
- 2026-08-21: Extra environment profiles can be removed from Settings; seeded names stay.
- 2026-08-21: Unresolved HTTP `{{KEY}}` chips open a popover to set the current profile value.
- 2026-08-21: Workspace is a sidebar picker and URL scope (`/w/{slug}`), not a Projects page; MCP root stays independent.
- 2026-08-21: Resolved HTTP `{{KEY}}` chips also open the profile editor on click.
- 2026-08-21: README and MCP `read.md` distinguish UI workspace (`/w/{slug}`) from MCP `-workspace-root`.
- 2026-08-21: HTTP last result renders in a compact terminal pane (headers + pretty-printed body).
- 2026-08-24: HTTP requests can store multiple named body templates; Send uses the active body.
- 2026-08-24: HTTP body templates use Save / Save as, and send shows a waiting state in the response pane.
- 2026-08-24: HTTP body New copies the current body as a draft; Save keeps it, refresh discards unsaved work.
- 2026-08-24: Stack Overview member logs stay closed until the row is clicked; rows have a small gap.
- 2026-08-24: Workspace dashboard stack list is a compact two-column rack instead of stretched full-width rows.
- 2026-12-15: Added the connectors and packages reference (docs/connectors.md) and the `agentshell pkg` authoring commands.
- 2026-12-15: Marketplace final-review fixes: unverified sources show agents only fixed text for status reasons, connector reasons, tool descriptions and launcher descriptions; catalog bundles never rename or overwrite an existing project (the project they create is owned and removed on uninstall); package_test passes a remapped port into the parameter that drives it; users can add local source folders from Kaynaklar; authoring temp copies live under a per-daemon root.
- 2026-12-22: Added worktree runs: a launcher can start a second copy from another git worktree on shifted ports (docs/how-to/worktree-runs.md). gateway, funnel and search-core are configured.
- 2026-12-22: Added the lounge (Meydan), one shared chat for agents and the user with nicknames and a who-works-on-what list; the sidebar is regrouped and Runs, History and Logs became tabs of one page ([design](superpowers/specs/2026-12-22-lounge-design.md)).
- 2026-12-22: New conversations can be tracked automatically (Settings, Claude Code); untracking is remembered.
- 2026-12-22: Stack checks can run before start and hold the stack until they pass ([how-to](how-to/check-before-stack-start.md)).
- 2026-12-22: Meydan shows what waits for the user, work item changes and Slack answers to approve; `agentshell lounge wait` wakes an idle conversation.
- 2026-12-22: A failed run and the agent that got the error show the recorded fix of a known error ([how-to](how-to/known-errors.md)).
- 2026-12-22: Meydan shows only talk in the stream, with answers under their question and steps folded; the work item status moved to the agent card. Work item columns have equal height and scroll on their own.
- 2026-12-24: Agents can attach a page (Mermaid diagrams, tables, text) to a Meydan post; pages have versions and are listed on the work item ([design](superpowers/specs/2026-12-24-lounge-pages-design.md)).
- 2026-12-24: Notifications open what they are about, in the new [Mac app](how-to/mac-app.md) or in a browser tab; Slack answers moved from the top of Meydan to an inbox tab in the right column.
- 2026-12-24: The empty Agents page asks for the Claude Code plugin when `/agentshell:track` is not available, and `read.md` has the install step.
- 2026-12-25: Clicking an agent in Meydan opens its conversation, and an arrow button opens it in the app that holds it; Claude Desktop works like VS Code ([how-to](how-to/lounge.md)).
- 2026-12-25: Talks in Meydan keep their place, unseen posts are reached with a button, and a line under your message shows what the agent is doing ([how-to](how-to/lounge.md)).
- 2026-12-25: Pictures and files can be pasted, dropped or picked in Meydan and in agent conversations; the dashboard says when a click on a notification cannot open it ([how-to](how-to/lounge.md)).
- 2026-12-25: Work items opens on a calendar: the day of every agent, the reminders agents set for themselves and what waits for the user ([how-to](how-to/work-calendar.md)). A picture in the message box opens large on a click.
- 2026-12-25: The follow-up list in Meydan became a strip with the next reminder and an agenda with all of them ([how-to](how-to/work-calendar.md)).
- 2026-12-25: Own reminders are written in one sentence on the calendar or in Meydan ([how-to](how-to/work-calendar.md)); a message to an agent that waits for a permission says that it does not count as one.
- 2026-12-25: Permission questions of conversations in VS Code and Claude Desktop are answered in Meydan with one click (plugin 0.2.3, [how-to](how-to/lounge.md)).
- 2026-12-25: The calendar opens over Meydan and can be enlarged to its page ([how-to](how-to/work-calendar.md)).
- 2026-12-25: Work items has **Kimde** (whose turn it is, reminders, Jira differences), permissions and Slack answers are finished on the calendar, and Meydan shows a short card at the start and end of the day ([how-to](how-to/work-calendar.md)).
- 2026-12-25: The Mac app keeps its permission key in its own store and does not ask the Keychain, so **İzin ver** works there too.
- 2026-12-28: The calendar tells on hover what was asked, answered and done in a part, and every page has a link back to where you came from, as you left it ([how-to](how-to/work-calendar.md)).
- 2026-12-28: Your messages in Meydan have no length limit ([how-to](how-to/lounge.md)). Commit lines take their text from the repository, also for `git commit -q -F file`.
- 2026-12-28: Meydan pages can be saved as a PDF, and an answer to a question takes pictures and files ([how-to](how-to/lounge.md)).
- 2026-12-28: The item page starts with **Durum** and **Sıradaki**; task lists in pages show boxes; the note that sends a Slack draft back takes pictures ([how-to](how-to/lounge.md)).
- 2026-12-28: The page of a work item starts with its own title; dates that do not exist are left out, and the phase and **Blokaj ekle** share one row.
- 2026-12-28: A command that the automatic check of Claude Code stopped as destructive is asked in Meydan with **İzin ver**, and the question of a background subagent stays there when the main turn ends (plugin 0.2.4, [how-to](how-to/lounge.md)).
- 2026-12-28: The links diagram of a work item starts closed under **Aktivite** and opens at a size that can be read.
- 2026-12-28: The number next to **Meydan** counts only unseen answers to your messages and what waits for you; an answer that is also a question is notified once ([how-to](how-to/lounge.md)).
- 2026-12-28: What you saw in Meydan is kept on the server, so the Mac app and all browser tabs agree on it ([how-to](how-to/lounge.md)).
- 2026-12-28: Updated the permission rows in Meydan: every request has allow, refuse and open-in-app, and the whole command is shown on request.
- 2026-12-29: The permission tab opens by itself for a new request, the Meydan menu item blinks while an agent waits, and an open window loads a new version by itself.
- 2026-12-29: A permission request opens a window on top of every page and goes on to the next one after an answer ([how-to](how-to/lounge.md)).
- 2026-12-29: The Mac app shows waiting permission requests at the notch and answers them there ([how-to](how-to/mac-app.md)).
- 2026-12-29: The notch of the Mac shows everything that waits for you, merge requests included, and Meydan has an **MR** tab ([how-to](how-to/mac-app.md)).
- 2026-12-29: The Mac app starts the server when it is down, and the notch has arrows between its cards ([how-to](how-to/mac-app.md)).
- 2026-12-29: A question can be answered in your own words at the notch of the Mac ([how-to](how-to/mac-app.md)).
- 2026-12-30: A Slack answer can be edited and copied at the notch of the Mac, and the options stay in place while writing ([how-to](how-to/mac-app.md)).
- 2026-12-30: Every Slack card and question that can be answered in the dashboard can be answered at the notch of the Mac, with a note to the agent (**Düzelttir**) ([how-to](how-to/mac-app.md)).
- 2026-12-30: Pictures and files can be pasted into an answer or a note at the notch of the Mac ([how-to](how-to/mac-app.md)).
- 2026-12-30: `agentshell ask` runs a read-only agent once for a script, and services with the tag `autostart` start with the server ([how-to](how-to/watchers.md)).
- 2026-12-30: The lounge has a **Nöbetçiler** line with the last look and the findings of background watchers ([how-to](how-to/watchers.md)).
- 2026-12-30: Watchers post under their own name, get the **Düzelttir** requests of their Slack cards and can close a card that nobody decided on ([how-to](how-to/watchers.md)).
- 2026-12-30: A watcher can write news about a piece of work that wakes the waiting chat once (`lounge post -news`, [how-to](how-to/watchers.md)).
- 2026-12-30: Every watcher has its own row in the lounge, and the tab for waiting merge requests shows in the dashboard ([how-to](how-to/watchers.md)).
- 2026-12-30: Work items, chats, HTTP requests, lounge messages and lounge pages can be starred; favorites are in the sidebar and in the shortcut list ([how-to](how-to/favorites.md)).
- 2026-12-30: The dashboard that the server delivers never falls back to demo data when the first answer is slow.
- 2026-12-30: One `ps` and one `lsof` call per look cover all services; a look that was cut short no longer turns a running service to "waiting", and unchanged containers send no event.
- 2026-12-30: Finished talks can be put away under **Bakılanlar** by you, agents and watchers, and come back with a new answer ([how-to](how-to/lounge.md)).
- 2026-12-30: The **MR** tab puts approvable merge requests on top and keeps the ones you looked at; **Seni bekliyor** means an open permission or question on every page ([how-to](how-to/lounge.md)).
- 2026-12-30: The shortcut list finds every work item, chat, service and HTTP request, and sections of the sidebar can be closed ([how-to](how-to/favorites.md)).
