---
id: turn-interrupt-api-and-execution-lifecycle
knowledge_id: turn-interrupt-api-and-execution-lifecycle
title: Turn interrupt API and execution lifecycle
status: current
category_path: turn-interrupt
created_at: 2026-11-30T00:22:34.3869619Z
last_updated: 2026-11-30T00:22:34.3869619Z
source_event_ids:
    - E-01M89NXXVR315YTYJWNWC7QDCB
---

# Turn interrupt API and execution lifecycle safety

- `POST /api/v1/sessions/:id/interrupt` is the only entry that stops an in-flight turn and starts a replan turn on the same session id. Cancel stops without replanning and must not leave a sticky error that blocks the next turn from completing.
- Stopped executions must not write session status, error, agent_session_id, or usage after cancel, interrupt, or terminate. `finishExecution` releases registries only when the registration still belongs to that execution.
- Per-session turnGates serialize turn-changing APIs. Interrupt uses TryLock so a second interrupt during transition returns 409 (turn transition in progress); cancel and messages wait for the gate then act on the successor turn.
- Fallback replan records partial assistant and tool facts plus a canonical user interrupt marker before launching a Tern turn-interrupt prompt. Native resume selection goes through `selectInterruptMode`.
