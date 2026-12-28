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
- **Senden beklenen** lists permissions, questions, Slack answers and follow-up results that wait for you, and you finish them there: **İzin ver**, the buttons of a question, **Onayla ve gönder** for a Slack draft. **Düzenle** opens the draft in place. A draft that does not fit, or a talk that got another message meanwhile, has no one-click button; read it first.
- **Bugün biten** lists the items that reached Jira Done or production on that day.
- **Sıradaki hatırlatmalar** lists the reminders in order. Click one to read its full text and to open the conversation.
- The days at the top open another day: past days show the work, coming days the reminders. Work before 07:00 is hidden until you press **Gece çalışması da var**.

## What happened there

Hold the pointer over a part, or reach it with Tab: a card shows its time and work item, what was asked and by whom (you, Meydan, another conversation or its own reminder), what the agent answered, and what came out of it (commits, test runs, deploys). A part with more than three talks shows the one at the pointer; move along the part to read the others. Reminders and the "3 dk'da bir nöbet" line have the same card. Click a part to open its work item, or the conversation when it has no item.

## Go back

The link above the page title ("← Meydan", "← Work items") returns to the page you came from, as you left it: the calendar is open again on the same day and the list is scrolled to the same place. The back button of the browser and Cmd+[ in the Mac app do the same.

## In Meydan

The strip under the agents shows the next reminder and the rest of the day as dots. Click it to see all reminders by hour in place of the agents; click a line for its text and actions. **Takvimi aç** opens the calendar over Meydan; the enlarge icon in its corner opens the same calendar as a page, and Cmd+click on **Takvimi aç** opens that page in a new tab. The cross brings the agents back.

## Start and end of the day

On weekdays Meydan shows a short card from 09:00 to 12:00 with what waits for you and what rings today, and from 18:00 to 22:00 with what is done and what is left. The cross closes it until the next one. With notifications on, each of them also comes once as a notification.

## Who has it now

**Kimde** in Work items puts every open item under the one whose turn it is: you, review, the test team, product, going live, another team or an agent. The longest wait is first; from two days on the number is amber, from seven days red.

- The place comes from what a conversation wrote in the record (`waiting_on`), else from the blocker, the phase and open merge requests. An open question to you puts the item under **Sende**.
- **Hatırlatma hazırla** asks the agent of the item for a Slack reminder. The draft comes as a Slack answer card and goes out only after you approve it.
- **Jira ile uyuşmayanlar** lists items whose Jira status does not match: merge requests are merged but Jira is still in development, the item is live but Jira is not, or Jira is done with a merge request still open. **Ajana sor** asks the agent what to change and changes nothing in Jira; **Böyle kalsın** hides the line until the difference changes.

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
