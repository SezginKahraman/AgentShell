---
type: UI
doc_kind: how-to
title: Look at something later (Takip saati)
description: Set a time or a condition on a work item; a read-only agent looks when it comes and writes what it found.
tags: [agents, work-items]
---

# Look at something later (Takip saati)

Open a work item and press **Ekle** in **Takip saati**. Write what to look at, then choose:

- **Bir saatte**: a date and time.
- **Bir şey olunca**: a condition such as "DOES-8535 bitince". Open conditions are looked at three times a day (09:30, 13:30, 17:30) by one agent. When a condition is met, the question is examined at once.

Write the question so that somebody who did not see the conversation understands it: where to look, for which hours, and which result is good or bad.

What happens when the time comes:

- An agent starts, reads, and writes the result to the follow-up and to Meydan. It also updates **Sıradaki** of the item when the result makes it outdated and nobody edited it meanwhile.
- When you have to decide something, the follow-up waits under **Senden beklenenler** until you press **Gördüm, kapat**.
- When it is too early to tell, the agent picks a later time. After ten tries it asks you.
- When the check cannot run, it is tried again after half an hour, then it asks you.

**Şimdi bak** starts a check at once. **Kontrolü oku** opens the conversation of the check. In Meydan the strip under the agents shows what rings next; a click opens all reminders, with the results that wait for you on top and the switch that stops automatic checks at the bottom. After nine in the morning Meydan gets one line with what waits for you, what will be looked at today and what was finished since the evening before.

The Mac has to be on. A check that was missed runs when AgentShell is back.

## For agents

- `add_follow_up` with `key`, `question` and `due_at` or `condition`; `cancel_follow_up` with `id`.
- Without the tools: `agentshell followup add -item HOT-1 -at "2026-12-23 09:30" "what to look at"`.

Related: [design](../superpowers/specs/2026-12-23-wake-and-follow-ups-design.md).
