---
type: UI
doc_kind: how-to
title: Use the Mac app
description: Build the Mac app that shows the dashboard in its own window and sends clickable notifications.
tags: [mac, notifications, ui]
---

# Use the Mac app

The app shows the dashboard in its own window and sends the notifications of AgentShell under its own name. It does not start or stop the server.

1. Run `mac/build.sh`. It needs the Xcode command line tools and writes `bin/AgentShell.app`.
2. Move the app to **Applications** and open it.
3. Click **Bildirimleri Aç** and allow notifications when macOS asks. An arrow shows where. If you missed the question, choose **AgentShell > Bildirim Ayarları**: it opens System Settings and points at the switch. A notification confirms it.

- Closing the window keeps the app running, so notifications still arrive. **Cmd+Q** ends it.
- While the server is down the window says so and loads the dashboard when it is back.
- Links to other sites open in your browser. **Görünüm > Tarayıcıda Aç** opens the current page there.
- The app is signed for this Mac only. macOS may ask for the notification permission again after a new build.
- `AGENTSHELL_URL` changes the address of the server.
