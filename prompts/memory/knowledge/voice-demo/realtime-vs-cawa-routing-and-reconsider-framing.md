---
id: realtime-vs-cawa-routing-and-reconsider-framing
knowledge_id: realtime-vs-cawa-routing-and-reconsider-framing
title: Realtime vs CAWA routing and reconsider framing
status: current
category_path: voice-demo
created_at: 2026-11-30T00:22:35.5557113Z
last_updated: 2026-11-30T00:22:35.5557113Z
source_event_ids:
    - E-01M8C1NJGT1V2AMNPQNY1XGBMD
    - E-01M8DVPBG2AM8G8393R3Y5KMDF
---

# voice_demo Realtime vs CAWA routing and context bridge

- Keep OpenAI Realtime and Tern CAWA as separate layers. CAWA is reached only through `DecideUtteranceRoute` (auto/always/never), not every transcript.
- CAWA progress reaches Realtime only as short `conversation.item.create` notes prefixed with Tern coding agent status, without auto `response.create`.
- After CAWA busy-to-idle, inject a reconsider note that restates the open human question (A) and treats the coding-agent summary (C) as optional evidence, then run `response.create` for reconsideration — not as a forced readout of agent status.
- Spoken Voice output (D) must answer the human question (A); never acknowledge the coding agent with phrases that results came back or that the agent was understood.
- Progress bridge notes (Tern coding agent status) must not trigger automatic `response.create`; only turn-complete reconsider may start a Realtime turn.
