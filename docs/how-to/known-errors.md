---
type: UI
doc_kind: how-to
title: Show the fix of a known error
description: Record an error text with its fix, so a failed run and the agent that got the error show it.
tags: [runs, agents, lessons]
---

# Show the fix of a known error

Create `.claude/lessons/error-signatures.md` in the project folder or in any folder above it:

```
## Vault is sealed
- Hata: `Vault is sealed`
- Çözüm: Open http://127.0.0.1:8200/ui and unseal it, then start the service again.
- Ders: vault-sealed-after-restart.md
```

- **Hata** (or `Error`) is text that appears literally in the output, at least 8 characters. Use text that belongs to this problem only; `connection refused` would match everything. Several lines are allowed, one is enough.
- **Çözüm** (or `Fix`) is required. Indented lines continue it. Addresses become links.
- **Ders** (or `Lesson`) is optional, relative to the file.

Changes work at once, without a restart. A failed run shows the fix above its output, and **Geçmiş** marks the row with **Çözümü var**. A tracked Claude conversation gets the fix together with the error of its own command.

Do not write secrets in this file.
