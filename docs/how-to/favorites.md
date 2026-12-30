---
type: UI
doc_kind: how-to
title: Keep favorites
description: Star a work item, chat, HTTP request, lounge message or page and open it from the sidebar or the shortcut list.
tags: [favorites, sidebar, ui]
---

# Keep favorites

A star keeps a record within reach. Starred records are listed under **Favoriler** at the top of the sidebar, newest first, and in the shortcut list (`⌘K`).

| Record | Where the star is |
|---|---|
| Work item | next to its title, on its page and in the list and card views |
| Chat | next to its title, and in the `⋯` menu of its card on **Ajanlar** |
| HTTP request | next to its name |
| Lounge message | at the end of the line when the pointer is on it |
| Lounge page | next to its title |
| Service, task, stack | on its card (these stay on **Ana sayfa**, and are also in the shortcut list) |

Click the star again to remove it, or click **×** on the row in the sidebar. Removing a star never deletes the record.

- The sidebar shows five favorites; **Hepsi** opens the rest. The shortcut list shows six until you type. Then it searches all work items, chats, services, tasks, stacks and HTTP requests, starred ones first, and starred messages and pages.
- Favorites are stored by the server (`GET` and `PUT /api/favorites`, dashboard only), so the browser and the Mac app show the same list. The limit is 200.
- An old lounge message is loaded when you open it. The lounge keeps the last 5000 messages; an older message cannot be opened.
