---
id: processmanager-wait-ownership-and-bounded-close
knowledge_id: processmanager-wait-ownership-and-bounded-close
title: ProcessManager Wait ownership and bounded Close
status: current
category_path: coding-agent-process-lifecycle
created_at: 2026-12-21T11:31:14.1885429Z
last_updated: 2026-12-21T11:31:14.1885429Z
source_event_ids:
    - E-01MABT4GPBZNHG1B13W0HP5F8H
    - E-01MAC4P5DBM2VZ7CAND44NBV8Z
---

# ProcessManager Wait ownership and bounded Close

- Claude Code and Codex `ProcessManager` must own `cmd.Wait()` exactly once. Stdout loops and `Stop` must wait on that shared result instead of calling `Wait` themselves.
- When a CLI is started with `StdoutPipe` or `StderrPipe`, `cmd.Wait()` must not start until those readers finish, because `Wait` closes the pipes after process exit.
- `waitResult` must refuse to start `Wait` until `pipesDone` is closed whenever the process was started with `StdoutPipe`.
- `ProcessManager.Stop` may return after its wait bound, but it must not start `cmd.Wait()` while stdout or stderr readers are unfinished.
- `ProcessManager.Stop` must wait for pipe drain and `Wait` with a bound so a stuck wait cannot leave session Close `sync.Once` blocked forever.
- agentservice stop paths must bound agent session Close, default 10 seconds, and still unregister the execution after that bound.
- A late agent Close after the timeout must not restore execution registry state or session `followable`.
- Drain timeout, cancel, terminate, finish, interrupt failure, and shutdown must share the same bounded Close helper so one stuck Close cannot pin later APIs.
- Cancel must keep the session id and a non-closed status, while terminate closes the session; the Close timeout must not change those contracts.
- After process context cancellation, a stdout scanner Read error must not be emitted as a turn `stdout read error`.
- Windows `ProcessManager.Stop` taskkills without a Unix SIGTERM wait, so Unix double-Wait hangs are not reproduced by the same red tests on Windows.
- Starting `cmd.Wait()` immediately after Start raced `StdoutPipe` and made the next live cancel resume fail with `stdout read error: file already closed`.
- A live cancel test can PASS after resume even when Stop timed out and Wait closed the pipe under a still-reading scanner.
- A regression test that reads stdout to EOF before Wait does not cover the Stop timeout path that previously closed the pipe.
