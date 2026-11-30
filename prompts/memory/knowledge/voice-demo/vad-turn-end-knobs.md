---
id: vad-turn-end-knobs
knowledge_id: vad-turn-end-knobs
title: VAD turn-end knobs
status: current
category_path: voice-demo
created_at: 2026-11-30T00:22:35.6265473Z
last_updated: 2026-11-30T00:22:35.6265473Z
source_event_ids:
    - E-01M8B5HQYV88Q0JQ3YF74K486Y
---

# voice_demo VAD turn-end knobs

- Turn-end patience is tuned via Realtime `server_vad` `silence_duration_ms` (and threshold/prefix), separate from barge-in `interrupt_response` and CAWA interrupt.
- VAD UI values apply on the next Realtime connect only; mid-call slider changes do not live-update OpenAI until reconnect.
