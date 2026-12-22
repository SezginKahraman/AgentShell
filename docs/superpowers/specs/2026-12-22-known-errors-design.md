---
type: Design
doc_kind: explanation
title: Known errors
description: When a run or an agent's command fails with an error that was solved before, show the recorded fix.
tags: [runs, agents, lessons]
---

# Known errors

## Intent

The user keeps lessons about errors that cost hours once. They help only when somebody remembers to look. A failure should bring its own lesson: to the user on the failed run, and to the agent that got the error.

## Approaches

1. **One readable list of error texts (chosen).** `.claude/lessons/error-signatures.md` maps literal text to a fix and a lesson file. Exact, cheap, and people and agents can edit it.
2. Read error texts out of the existing lessons. No extra file, but the lessons quote commands, parameters and general errors in the same style, so most hits would be wrong.
3. Ask a model. Works for unknown wording, but it is slow, costs tokens and can invent a fix.

## Design

- **File:** every folder from the working folder up to the root is searched for `.claude/lessons/error-signatures.md`; the nearest comes first. No setting. A `##` heading with at least one `Hata` (or `Error`) and one `Çözüm` (`Fix`) is a lesson, `Ders` (`Lesson`) is optional. Texts under 8 characters are ignored. Case, colour codes and spacing do not matter.
- **Runs:** only status `failed`. The last 400 lines (at most 256 KB) are searched; the match closest to the end comes first, at most three. The result is part of the log response (`lessons`), so every place that shows output has it, and `get_logs` gives it to agents. History rows carry the first title (`known_error`). Results are kept in memory until the file changes.
- **Agents:** the `PostToolUseFailure` hook of a tracked conversation answers with the fix as `additionalContext`, next to the error. Subagents get it too. One lesson reaches one agent once in 30 minutes.
- **Safety:** an agent that reads the log of a run from an unverified package gets no lessons, because the matched line would be program output without its warning. the note says to ignore a fix that does not fit and to ask the user before a change that needs approval. Nothing runs by itself.

## Limits

- A command that hides its exit code (`go test | tail`) is not a failure, so the agent gets no note.
- A service that logs a known error but keeps running shows nothing.
- A new error has no lesson until somebody adds one.

## Calibration

The first list (13 lessons) was run over the 345 failed runs on the user's machine: 18 matches, all correct on reading the matched line.
