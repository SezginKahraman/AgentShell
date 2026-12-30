---
type: UI
doc_kind: how-to
title: Use the Mac app
description: Build the Mac app that shows the dashboard in its own window, sends clickable notifications and shows what waits for you at the notch.
tags: [mac, notifications, ui]
---

# Use the Mac app

The app shows the dashboard in its own window and sends the notifications of AgentShell under its own name. It starts the server when it is not running, and never stops it.

1. Run `mac/build.sh`. It needs the Xcode command line tools and writes `bin/AgentShell.app`.
2. Move the app to **Applications** and open it.
3. Click **Bildirimleri Aç** and allow notifications when macOS asks. An arrow shows where. If you missed the question, choose **AgentShell > Bildirim Ayarları**: it opens System Settings and points at the switch. A notification confirms it.

## Answer at the notch

What waits for you is at the notch of the screen: a sign on the left for the most important thing, the number on the right. Move the pointer onto it and the card opens. After an answer it goes on to the next one, and when nothing waits any more it disappears.

| What | Sign | What you can do there |
|---|---|---|
| A permission | red hand, blinks | **İzin ver**, **Reddet** |
| A question or a plan in VS Code or Claude Desktop | amber, blinks | opens the conversation in its app |
| A question card of an agent | amber | its buttons, or your own answer in the box |
| A Slack answer | amber | **Onayla ve gönder**, **Cevap verme** |
| A reminder | blue | **Tamam**, **1 saat ertele** |
| Results of follow-ups that are left to you | blue | a list: **Aç**, **Kapat** |
| Merge requests that wait for your approval | blue | a list: **Aç**, **Baktım** |

- Permissions, questions and Slack answers with high priority show their name for five seconds when they come. The rest only counts.
- The arrows at the two sides go to the previous and the next card. When something urgent comes while you look at another card, a button next to the notch (for example **İzin geldi**) goes to it.
- To write your own answer to a question, click the box. **Enter** or **Gönder** sends it, **Shift+Enter** starts a new line, and **Esc** gives the keyboard back and keeps your text. The options stay where they are, so a click into the box by mistake costs nothing. The card stays open while you write, also when the pointer leaves it. Paste a picture or files copied in Finder with **⌘V**: up to 10, each up to 25 MB.
- To change a Slack answer before it goes out, click its text. **Enter** starts a new line here; only **Onayla ve gönder** sends. **Taslağa dön** brings the agent's draft back. If the agent changes the draft while you edit, your text stays and the card says so.
- To let the agent change it instead, write what should change in the second box and press **Enter** or **Düzelttir**. The note goes to the agent, never to Slack, and can also carry pictures. The card comes back with the new draft.
- When someone wrote in the conversation in the meantime, the card shows those messages and the button says **Yine de gönder**. An answer that could not be sent says why and has **Yeniden gönder**.
- A question about a stopped Slack message shows both messages. A question that needs a sentence from you in the chat shows the sentence: its first button copies it and opens the chat, and the permission counts when you send it there.
- **Kopyala** copies the message or the answer as it stands in the box.
- It takes the keyboard only while you write in a box, and then gives it back to the app you were in. It also shows over full-screen apps.
- Buttons work at once, but not in the first 0.4 seconds of a card, so that a double click does not answer the next one. A Slack answer that follows something else waits 1.2 seconds.
- **Panelde aç** opens the same thing in the dashboard.
- **Baktım** hides a merge request until it gets a new commit. An approved or merged one goes away by itself. The list comes from `PUT /api/reviews`, which the hot-review watch writes every two minutes. The same list is in the **MR** tab of Meydan.
- The first permission from the app opens one question on your Mac (see [Give permissions](lounge.md#give-permissions)).
- On a screen without a notch it is at the top centre.

## Good to know

- Closing the window keeps the app running, so notifications still arrive and the notch still works. **Cmd+Q** ends it.
- While the server is down the window says so and loads the dashboard when it is back.
- The app starts when you log in, without its window. **AgentShell > Mac Açılınca Başlat** turns that off.
- When the app opens and the server does not answer, the app starts the server once, with the environment of your login shell. Its output goes to `~/.agentshell/server.log`. The server goes on when you quit the app. If you stop the server later, the app does not start it again; **AgentShell > Sunucuyu Başlat** does. It opens the last build, so do not use it while a new one is being built.
- Links to other sites open in your browser. **Görünüm > Tarayıcıda Aç** opens the current page there.
- The app is signed for this Mac only. macOS may ask for the notification permission again after a new build.
- `AGENTSHELL_URL` changes the address of the server.
