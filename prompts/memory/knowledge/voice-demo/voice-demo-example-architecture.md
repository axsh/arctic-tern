---
id: voice-demo-example-architecture
knowledge_id: voice-demo-example-architecture
title: voice_demo Example architecture
status: current
category_path: voice-demo
created_at: 2026-11-30T00:22:35.3988317Z
last_updated: 2026-11-30T00:22:35.3988317Z
source_event_ids:
    - E-01M8AMG3P6PVNCNH8JQFZGMK4M
---

# voice_demo Example architecture

- `features/voice_demo` is a demo-only Example under `features/`, not the production Voice Mediator. Conversation audio (OpenAI Realtime in the browser) stays separate from Coding Agent execution (Tern CAWA via `client/v1`).
- Barge-in policy: idle utterance -> `Session.SendText` (messages); busy utterance -> `Session.Interrupt`. Do not use CancelTurn then messages as the default barge-in path.
- Long-lived CAWA SSE must not use the HTTP request context; canceling the request context ends the stream and clears busy too early, so the next utterance incorrectly takes the messages path. Use `context.WithoutCancel` for the stream lifetime.
- Prefer few files and explanatory comments over Clean Architecture layering or vendor adapter abstractions for this demo.
- Build as its own Go module: `go build -C features/voice_demo -o ../../bin/voice_demo .`
