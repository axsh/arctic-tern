---
id: native-interrupt-resume-seam
knowledge_id: native-interrupt-resume-seam
title: Native interrupt resume seam
status: current
category_path: turn-interrupt
created_at: 2026-11-30T00:22:35.0979147Z
last_updated: 2026-11-30T00:22:35.0979147Z
source_event_ids:
    - E-01M89SBMSZPBVJ7EYB6G5MMKNK
---

# Native interrupt resume seam

- Agents declare `supports_interrupt_resume`; sessions continue interrupts in-process only when the agent declares it AND the running session implements `TurnInterrupter`. Otherwise use fallback with a nil hook.
- Native interrupt keeps the same agent process: mark the old turn stopped, append the terminal once (`terminalAppended` under `stopMu`), then hand the raw instruction to the agent and stream continuation as a new `turn_id`.
- `detachInterruptedTurn` must NOT `CancelExecution` / `Close` / `UnregisterActiveSession` / `UnregisterExecCancel`; transfer `execCtx`/`execCancel` and the active-session entry from old turn to new.
- Native rejection or error falls back within the same request (mode becomes fallback). The old turn terminal `turn interrupted` is emitted exactly once because `finishTurnRelay` is idempotent for the terminal.
- Lesson: `Server.Shutdown` must close the artifact store via defer so the SQLite file lock is released even when an earlier component shutdown returns an error; otherwise Windows test temp-dir cleanup fails.
