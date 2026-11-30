---
id: demo-codex-single-shot-and-sandbox
knowledge_id: demo-codex-single-shot-and-sandbox
title: Demo Codex single_shot and sandbox
status: current
category_path: voice-demo
created_at: 2026-11-30T00:22:35.7307605Z
last_updated: 2026-11-30T00:22:35.7307605Z
source_event_ids:
    - E-01M8CKSQ097PBH26DW1KTCQSEH
---

# Demo Codex single_shot and voice_demo sandbox

- `settings/demo/model_profiles.yaml` must define `coding_agents` with `execution_mode: single_shot`. Missing section defaults to interactive and `codex exec -` hangs without stdin EOF.
- `voice_demo` CreateSession sets `sandbox_mode` workspace-write; omit leaves read-only and blocks write demos.
- `CODEX_HOME` under Windows `AppData\Local\Temp` is refused by Codex for helper binaries; use `TERN_WORK_DIR` outside Temp.
