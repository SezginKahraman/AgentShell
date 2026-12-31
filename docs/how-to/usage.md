---
type: How-to
doc_kind: how-to
title: See how much Claude is used
description: Find which chat, watcher and flow step uses how much Claude, and how near the limits are.
tags: [agents, usage]
timestamp: 2026-12-31T10:00:00Z
---

# See how much Claude is used

Open **Kullanım** in the menu, right after **Akışlar**. The page reads again every minute while it is visible.

## Limits

One block per account with a bar for the **5 saatlik** and the **Haftalık** window: how much is used and when it resets. A bar turns amber from 80 % and red from 95 %. When the reading is more than an hour old, the block says how old it is. Both Claude accounts share the transcript folder, so the list below is not split by account.

## Period

**Bugün**, **7 gün** (the default) or **30 gün**; the choice is remembered in this browser. The bars show one day each, or one hour each for **Bugün**, split by model. Point at a bar, focus it with the keyboard or tap it to read the share of every model. Green is Haiku, blue is Sonnet, purple is Opus and pink is Fable.

## Who used it

**Ne kullandı** lists chats (**Sohbet**), watchers and flows (**Nöbetçi/Akış**) and follow-up checks (**Takip**), the largest first, with the share of the period, the models and the number of calls.

- Press a flow to see its steps. **Akışlar'da aç** opens it on the **Akışlar** page, where its models can be changed.
- Press the name of a chat to open it. A chat that was not tracked is tracked from then on.

The page shows shares, never money. A share is weighted by the list prices of the models, so an Opus answer counts far more than a Haiku one.

While older records are still being read, a line under the period says so and the numbers can change.

The design is in [the usage and search design](../superpowers/specs/2026-12-31-usage-search-cleanup-design.md).
