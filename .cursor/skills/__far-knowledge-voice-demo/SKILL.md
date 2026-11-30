---
apiVersion: agent.meta/v1
kind: capability
id: __far-knowledge-voice-demo
title: "Far-Knowledge: Voice Demo"
description: >-
  Demo-only Realtime vs CAWA layering, barge-in audio rules, utterance
  routing, reconsider framing, VAD knobs, and Codex single_shot sandbox pitfalls.
user_visible: false
manual_only: false
status: current
body: inline
---

# Voice Demo

## Architecture

- `features/voice_demo` is a demo-only Example, not the production Voice Mediator. Browser OpenAI Realtime conversation stays separate from Tern CAWA execution via `client/v1`.
- Idle utterance uses `Session.SendText` (messages). Busy utterance uses `Session.Interrupt`. Do not default barge-in to CancelTurn then messages.
- Long-lived CAWA SSE must not use the HTTP request context. Use `context.WithoutCancel` for stream lifetime so request cancel does not clear busy early.
- Prefer few files and explanatory comments over Clean Architecture layering for this demo.
- Build with `go build -C features/voice_demo -o ../../bin/voice_demo .`

## Barge-in and audio

- CAWA busy-to-interrupt stays immediate in all barge-in modes. Naturalness is Realtime soft_vad plus browser fade only.
- Show separate OpenAI Realtime and Tern CAWA status panels.
- Soften or mute remote audio volume on barge-in. Do not call `pause()` without a later `play()`; otherwise assistant audio stays silent while transcription continues.
- Resume remote audio on `response.created` or `output_audio_buffer.started` by restoring volume and calling `play()`.
- With `interrupt_response=false`, still send client `response.cancel` when an active Realtime response exists to avoid `conversation_already_has_active_response`.
- Ephemeral minting uses `POST /v1/realtime/client_secrets` then browser `POST /v1/realtime/calls`. Legacy `/v1/realtime/sessions` returns 404.
- On Windows tests, register `t.TempDir` before `httptest` Cleanup so server Close runs before RemoveAll.

## Routing and reconsider framing

- Reach CAWA only through `DecideUtteranceRoute` (auto/always/never), not every transcript.
- Bridge CAWA progress as short `conversation.item.create` notes prefixed with Tern coding agent status. Do not auto-call `response.create` for progress notes.
- After CAWA busy-to-idle, inject a reconsider note that restates the open human question and treats the coding-agent summary as optional evidence, then `response.create` for reconsideration.
- Spoken output must answer the human question. Never acknowledge the coding agent with phrases that results came back.

## VAD and demo Codex config

- Tune turn-end patience via Realtime `server_vad` (`silence_duration_ms` and related). Separate from barge-in and CAWA interrupt. Slider values apply on the next Realtime connect only.
- Demo `settings/demo/model_profiles.yaml` must set `coding_agents.execution_mode: single_shot` or `codex exec -` hangs without stdin EOF.
- `voice_demo` CreateSession must set `sandbox_mode` workspace-write.
- Keep `TERN_WORK_DIR` / `CODEX_HOME` outside Windows `AppData\Local\Temp`; Codex refuses helper binaries under Temp.
