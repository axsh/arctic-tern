---
id: natural-barge-in-and-audio-resume
knowledge_id: natural-barge-in-and-audio-resume
title: Natural barge-in and audio resume
status: current
category_path: voice-demo
created_at: 2026-11-30T00:22:35.4669668Z
last_updated: 2026-11-30T00:22:35.4669668Z
source_event_ids:
    - E-01M8AQ6HXFB34W2216CKB9BAG1
    - E-01M8AZMMM1NAXSN31F6KK9FFQ9
---

# voice_demo natural barge-in and audio resume

- CAWA busy-to-interrupt stays immediate in all barge-in modes; naturalness is Realtime soft_vad plus browser fade only.
- UI must show separate OpenAI Realtime and Tern CAWA status panels so operators can tell which layer is active.
- OpenAI Realtime ephemeral minting uses `POST /v1/realtime/client_secrets` then browser `POST /v1/realtime/calls`; legacy `/v1/realtime/sessions` returns 404.
- On Windows integration tests, register `t.TempDir` before `httptest` Cleanup so server Close runs before RemoveAll; otherwise locked session history files fail TempDir cleanup.
- In WebRTC playback, barge-in must soften or mute remote audio volume only. Calling `pause()` without a later `play()` leaves OpenAI assistant audio silent while transcription still works.
- Resume remote audio on `response.created` or `output_audio_buffer.started` by restoring volume and calling `play()`.
- Natural barge-in with `interrupt_response=false` still needs client `response.cancel` when an active Realtime response exists, or `conversation_already_has_active_response` appears.
