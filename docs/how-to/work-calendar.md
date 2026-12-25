---
type: UI
doc_kind: how-to
title: See the day of your agents (Takvim)
description: The calendar view of Work items shows who works on what, which reminders ring when, and what waits for you.
tags: [agents, work-items]
---

# See the day of your agents (Takvim)

Open **Work items**. The **Takvim** view is the first one; **Liste** and **Kart** are next to it, and the page remembers your choice.

- Each row is an agent. Left of the black line is what it did, with the work item of each part; right of it is what will ring.
- Grey is finished work, green is work going on now, blue is a reminder to come, amber waits for you.
- A reminder that repeats shows its next time in words and the later ones as dots. One that rings more often than every half hour is a dashed line ("3 dk'da bir nöbet").
- **Senden beklenen** lists permissions, questions, Slack answers and follow-up results that wait for you. Short questions are answered there.
- **Sıradaki hatırlatmalar** lists the reminders in order. Click one to read its full text and to open the conversation.
- The days at the top open another day: past days show the work, coming days the reminders. Work before 07:00 is hidden until you press **Gece çalışması da var**.

## In Meydan

The strip under the agents shows the next reminder and the rest of the day as dots. Click it to see all reminders by hour in place of the agents; click a line for its text and actions. **Takvimi aç** opens the calendar over Meydan; the enlarge icon in its corner opens the same calendar as a page, and Cmd+click on **Takvimi aç** opens that page in a new tab. The cross brings the agents back.

## Remind yourself

Write one sentence in **Bana hatırlat**, on the calendar or in the reminders of Meydan, and press Enter:

- `15:00 ekibe dön`, `yarın 10:00 HOT-123 tag çıktı mı`, `pazartesi raporu gönder`, `28 aralık 14:00 toplantı`, `30 dk sonra çaya bak`.
- The time that was understood is shown before you save. A day without a time means 09:30; a time that has passed today means tomorrow. Without any time, pick one of the buttons.

When it is time you get a notification, and the reminder stays under **Senden beklenen** until you press **Tamam** or put it off. One that was missed because the Mac was off rings when AgentShell is back. With notifications turned off it shows only in the lists.

## Where reminders come from

- An agent sets one for itself (the `CronCreate` tool of Claude Code) when you say "look at this at 15:00" or "check every hour". AgentShell reads them from the conversation files of tracked conversations.
- They ring only while that conversation is open. When it is closed the calendar says **Sohbet kapalı, çalmaz**.
- [Takip saati](follow-ups.md) of a work item is listed too. It rings without an open conversation.

To cancel or move a reminder, tell the agent that set it.

## For agents

Start the text of a reminder with the key and a short name: `HOT-123 stage kontrolü: ...`. The first phrase is its name on the calendar.
