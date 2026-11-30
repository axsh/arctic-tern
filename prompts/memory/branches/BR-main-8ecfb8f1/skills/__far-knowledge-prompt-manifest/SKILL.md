---
apiVersion: agent.meta/v1
kind: capability
id: __far-knowledge-prompt-manifest
title: "Far-Knowledge: Prompt Manifest"
description: >-
  prompts/manifest is the canonical source for agent rules and skills;
  deploy via tt prompt update and do not edit generated agent directories.
user_visible: false
manual_only: false
status: current
body: inline
---

# Prompt Manifest

- Agent rules and skills are generated from `prompts/manifest` via `tt prompt update`. Do not edit `.cursor` / `.agent` / `.codex` / `.claude` deploy outputs as the source of truth.
- Legacy `prompts/rules` content lives under `prompts/manifest/code_content`. `project_id` in `project.yaml` is `arctic-tern`.
- `tt prompt update` requires `prompts/memory/schemas/agent-record-payload.schema.json` for record-far-knowledge bundle emit.
