---
apiVersion: agent.meta/v1
kind: capability
id: __far-knowledge-turn-interrupt
title: "Far-Knowledge: Turn Interrupt"
description: >-
  Native-first interrupt resume with Tern fallback replan, API lifecycle
  safety, and agentservice selection rules that must not branch on agent name.
user_visible: false
manual_only: false
status: current
body: inline
---

# Turn Interrupt

## Design

- Prefer the coding agent's native resume when available. Tern fallback replan is the safety net when native capability is missing, false, or fails.
- Absorb capability differences via declarations such as `SupportsInterruptResume`. `agentservice` must not branch on agent name.
- Low-latency bidirectional voice stays outside CAWA. A Voice Mediator brokers Realtime conversation and delegates execution to CAWA. Do not embed WebRTC in CAWA or bypass Tern to talk to a coding agent directly.
- Busy-session policy changes are CAWA session semantics shared by text mid-turn instructions and voice barge-in: stop the in-flight turn, inject interrupt content, reconcile partial work, continue or replan.
- Implement interrupt before Voice Mediator; the mediator depends on the CAWA interrupt API.

## API and lifecycle

- `POST /api/v1/sessions/:id/interrupt` stops an in-flight turn and starts a replan turn on the same session id. Cancel stops without replanning and must not leave a sticky error that blocks the next turn from completing.
- Stopped executions must not write session status, error, `agent_session_id`, or usage after cancel, interrupt, or terminate. `finishExecution` releases registries only when the registration still belongs to that execution.
- Per-session turnGates serialize turn-changing APIs. Interrupt uses TryLock so a second interrupt during transition returns 409. Cancel and messages wait for the gate then act on the successor turn.
- Fallback replan records partial assistant and tool facts plus a canonical user interrupt marker before launching a Tern turn-interrupt prompt.

## Native resume seam

- Select native only when the agent declares `supports_interrupt_resume` AND the running session implements `TurnInterrupter`; otherwise fallback with a nil hook.
- Native interrupt keeps the same agent process. Mark the old turn stopped, append the terminal once (`terminalAppended` under `stopMu`), then stream continuation as a new `turn_id`.
- `detachInterruptedTurn` must not `CancelExecution`, `Close`, `UnregisterActiveSession`, or `UnregisterExecCancel`. Transfer `execCtx`/`execCancel` and the active-session entry from old turn to new.
- Native rejection or error falls back within the same request. Emit the old turn terminal exactly once; `finishTurnRelay` is idempotent for the terminal.
- `Server.Shutdown` must close the artifact store via defer so SQLite locks release even when an earlier shutdown step fails (Windows temp-dir cleanup).
