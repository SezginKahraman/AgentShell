---
type: UI
doc_kind: how-to
title: Use the Mac app
description: Build the Mac app that shows the dashboard in its own window, sends clickable notifications and asks for permissions at the notch.
tags: [mac, notifications, ui]
---

# Use the Mac app

The app shows the dashboard in its own window and sends the notifications of AgentShell under its own name. It does not start or stop the server.

1. Run `mac/build.sh`. It needs the Xcode command line tools and writes `bin/AgentShell.app`.
2. Move the app to **Applications** and open it.
3. Click **Bildirimleri Aç** and allow notifications when macOS asks. An arrow shows where. If you missed the question, choose **AgentShell > Bildirim Ayarları**: it opens System Settings and points at the switch. A notification confirms it.

## Give permissions at the notch

When an agent waits for a permission, the notch of the screen grows: a red hand on the left, the number of requests on the right, and for five seconds the name of the agent. Move the pointer onto it. The command opens with **İzin ver** and **Reddet**. After an answer it goes on to the next request, and when nothing waits any more it disappears.

- It never takes the keyboard, so you can go on writing in another app. It also shows over full-screen apps.
- The buttons wait 1.5 seconds on each request, so that a double click does not answer the next one.
- **Panelde aç** shows the request in Meydan, where you can also read a part that is covered with `***`.
- The first answer from the app opens one question on your Mac (see [Give permissions](lounge.md#give-permissions)).
- On a screen without a notch it is at the top centre.
- Questions and plans of Claude Code are not here. They are answered in the conversation.

## Good to know

- Closing the window keeps the app running, so notifications still arrive and the notch still works. **Cmd+Q** ends it.
- While the server is down the window says so and loads the dashboard when it is back.
- Links to other sites open in your browser. **Görünüm > Tarayıcıda Aç** opens the current page there.
- The app is signed for this Mac only. macOS may ask for the notification permission again after a new build.
- `AGENTSHELL_URL` changes the address of the server.
