---
type: UI
doc_kind: how-to
title: Switch workspace
description: Pick an AgentShell project as the dashboard context without changing the MCP workspace root.
tags: [workspace, sidebar, ui]
---

# Switch workspace

The logo row is followed by a permanent workspace picker. This is not a sidebar page.

1. Click the picker under **AgentShell**. The menu lists **Tüm çalışma alanları**, then product workspaces, then focus workspaces when any exist.
2. Choose a Project. The URL becomes `/w/{slug}` (or `/w/{slug}/logs` if you were on **Günlükler**). Every list filters to items owned by that Project or referenced into it.
3. Choose **Tüm çalışma alanları** to restore the unfiltered snapshot. The URL drops the `/w/...` prefix.
4. Use **Yeni çalışma alanı** to create a Project from a name and root folder. **Çalışma alanlarını yönet** lists roots without leaving the current page.

Refresh and back/forward keep the same workspace because it lives in the URL. The page subtitle repeats the name (`Butcembu API workspace`) so the filter stays visible.

This picker does not change MCP `get_workspace_context`. Cursor still sends the `-workspace-root` it was started with.

Related: [UI workspace as application context](../superpowers/specs/2026-08-21-ui-workspace-context-design.md), [share a stack across workspaces](share-across-workspaces.md), [collapse the sidebar](collapse-sidebar.md).
