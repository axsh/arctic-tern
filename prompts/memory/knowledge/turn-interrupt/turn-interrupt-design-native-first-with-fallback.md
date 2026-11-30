---
id: turn-interrupt-design-native-first-with-fallback
knowledge_id: turn-interrupt-design-native-first-with-fallback
title: Turn interrupt design native-first with fallback
status: current
category_path: turn-interrupt
created_at: 2026-11-30T00:22:34.3172301Z
last_updated: 2026-11-30T00:22:34.3172301Z
source_event_ids:
    - E-01M89J1ANFS5F3CT41PWQ0GP28
---

# Turn interrupt design (native first, fallback always)

- Prefer the coding agent's native resume when available; Tern fallback replan is the safety net for agents that lack or fail native interrupt.
- Absorb agent capability differences via declarations such as `SupportsInterruptResume`; agentservice must not branch on agent name.
- Low-latency bidirectional voice stays outside CAWA: a Voice Mediator brokers Realtime conversation and delegates execution to CAWA (pattern B). Do not embed WebRTC in CAWA or connect a coding agent directly while bypassing Tern.
- Busy-session policy changes are CAWA session semantics (stop in-flight turn, inject interrupt content, reconcile partial work, continue or replan). Text mid-turn instructions and voice barge-in share the same interrupt API.
- Implement interrupt before Voice Mediator; the mediator depends on the CAWA interrupt API.
