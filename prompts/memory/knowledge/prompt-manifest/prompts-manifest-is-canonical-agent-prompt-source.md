---
id: prompts-manifest-is-canonical-agent-prompt-source
knowledge_id: prompts-manifest-is-canonical-agent-prompt-source
title: prompts/manifest is canonical agent prompt source
status: current
category_path: prompt-manifest
created_at: 2026-11-30T00:22:35.3113284Z
last_updated: 2026-11-30T00:22:35.3113284Z
source_event_ids:
    - E-01M81KE1G1CBPCJQFT92ZF089W
---

# prompts/manifest is the canonical agent prompt source

- Agent rules and skills are generated from `prompts/manifest` via `tt prompt update`. Do not edit `.cursor` / `.agent` / `.codex` / `.claude` deploy outputs as the source of truth.
- Legacy `prompts/rules` content lives under `prompts/manifest/code_content`. `project_id` in `project.yaml` is `arctic-tern`.
- `tt prompt update` requires `prompts/memory/schemas/agent-record-payload.schema.json` for record-far-knowledge bundle emit.
