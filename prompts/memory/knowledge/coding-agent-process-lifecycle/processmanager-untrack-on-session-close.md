---
id: processmanager-untrack-on-session-close
knowledge_id: processmanager-untrack-on-session-close
title: ProcessManager untrack on session Close
status: current
category_path: coding-agent-process-lifecycle
created_at: 2026-11-30T00:22:35.2091193Z
last_updated: 2026-11-30T00:22:35.2091193Z
source_event_ids:
    - E-01M8AVQ9N5EMQ4CT1FX4WEWWCG
---

# Coding agent ProcessManager tracking

- `CodexAdapter` and `ClaudeCodeAdapter` must remove a `ProcessManager` from their track list on session Close. Appending only until adapter Close retains stopped process handles for the server lifetime and amplifies under interrupt fallback replan.
- `ProcessManager.Stop` in codex and claudecode must be idempotent with `sync.Once` so session Close followed by adapter Close does not re-issue taskkill or signals on already-stopped PIDs.
- Adapter Close is a safety net over still-tracked processes only. Normal turn teardown via `finishExecution` or `stopInFlightTurn` owns stopping and untracking.
