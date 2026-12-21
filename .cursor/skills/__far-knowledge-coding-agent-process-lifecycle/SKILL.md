---
apiVersion: agent.meta/v1
kind: capability
id: __far-knowledge-coding-agent-process-lifecycle
title: "Far-Knowledge: Coding Agent Process Lifecycle"
description: >-
  ProcessManager tracking, single Wait ownership, pipe-drain before Wait,
  and bounded agent Close so cancel and drain cannot hang.
user_visible: false
manual_only: false
status: current
body: inline
---

# Coding Agent Process Lifecycle

## Tracking rules

- `CodexAdapter` and `ClaudeCodeAdapter` must remove a `ProcessManager` from their track list on session Close. Appending only until adapter Close retains stopped process handles for the server lifetime and amplifies under interrupt fallback replan.
- `ProcessManager.Stop` must be idempotent with `sync.Once` so session Close followed by adapter Close does not re-issue taskkill or signals on already-stopped PIDs.
- Adapter Close is a safety net over still-tracked processes only. Normal turn teardown via `finishExecution` or `stopInFlightTurn` owns stopping and untracking.

## Wait and pipe drain

- Claude Code and Codex `ProcessManager` must own `cmd.Wait()` exactly once. Stdout loops and `Stop` wait on that shared result instead of calling `Wait` themselves.
- When a CLI is started with `StdoutPipe` or `StderrPipe`, `cmd.Wait()` must not start until those readers finish, because `Wait` closes the pipes after process exit.
- `waitResult` must refuse to start `Wait` until pipes are drained whenever the process was started with `StdoutPipe`.
- `ProcessManager.Stop` may return after its wait bound, but it must not start `cmd.Wait()` while stdout or stderr readers are unfinished.
- After process context cancellation, a stdout scanner Read error must not be emitted as a turn `stdout read error`.

## Bounded Close

- agentservice stop paths must bound agent session Close, default 10 seconds, and still unregister the execution after that bound.
- A late agent Close after the timeout must not restore execution registry state or session `followable`.
- Drain timeout, cancel, terminate, finish, interrupt failure, and shutdown must share the same bounded Close helper so one stuck Close cannot pin later APIs.
- Cancel must keep the session id and a non-closed status, while terminate closes the session. The Close timeout must not change those contracts.

## Verification lessons

- Windows `ProcessManager.Stop` taskkills without a Unix SIGTERM wait, so Unix double-Wait hangs are not reproduced by the same red tests on Windows.
- Starting `cmd.Wait()` immediately after Start raced `StdoutPipe` and made the next live cancel resume fail with `stdout read error: file already closed`.
- A live cancel test can PASS after resume even when Stop timed out and Wait closed the pipe under a still-reading scanner.
- A regression test that reads stdout to EOF before Wait does not cover the Stop timeout path that previously closed the pipe.
