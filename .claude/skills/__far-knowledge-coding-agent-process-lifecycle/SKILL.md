---
apiVersion: agent.meta/v1
kind: capability
id: __far-knowledge-coding-agent-process-lifecycle
title: "Far-Knowledge: Coding Agent Process Lifecycle"
description: >-
  ProcessManager tracking rules for Codex and Claude Code adapters so
  stopped processes are not retained across interrupt fallback replans.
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
