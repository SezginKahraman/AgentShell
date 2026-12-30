---
type: UI
doc_kind: how-to
title: Check something before a stack starts
description: Hold a stack until a check passes, and tell the user what to do when it does not.
tags: [stacks, checks]
---

# Check something before a stack starts

A stack check with the trigger **Before start** runs before any member starts. If it does not pass, nothing starts and a window shows the reason, the check's description and links from it. The typical case is Vault: it is sealed after a reboot, and services that need it fail a minute later with a misleading error.

- **Set it:** open the stack, **Testler**, pick a check, **Düzenle**, set **Tetikleyici** to **Yığın başlamadan önce**, then **Yeni olarak kaydet**. Over MCP: `save_check` or `update_check` with `trigger: "before_start"`.
- **Description:** write what the user must do, with the address. That text is the help in the window.
- **Restart:** the check runs before anything is stopped, so a running stack stays up when it does not pass.
- **Yine de başlat** starts without the checks. Over HTTP and MCP: `skip_checks: true`; agents pass it only when the user decided so.
- Prerequisite stacks start first, then the check runs.
- Starting a single launcher does not run stack checks.
