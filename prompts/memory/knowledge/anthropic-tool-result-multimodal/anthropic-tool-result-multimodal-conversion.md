---
id: anthropic-tool-result-multimodal-conversion
knowledge_id: anthropic-tool-result-multimodal-conversion
title: Anthropic tool_result multimodal conversion
status: current
category_path: anthropic-tool-result-multimodal
created_at: 2026-12-01T03:13:44.451382Z
last_updated: 2026-12-01T03:13:44.451382Z
source_event_ids:
    - E-01M8N0KRQVJ0KPCQ51V482WGXA
---

# Anthropic tool_result multimodal conversion

## Decision
Anthropic Messages `tool_result.content` may be a string or an array of content blocks (text, image, document, ...). The LLM gateway must preserve multimodal blocks when converting to Bifrost.

## Rules
- Model `tool_result.content` as a union that keeps nested blocks. Do not flatten arrays to a single string in the gateway.
- Map string content to Bifrost `ResponsesToolCallOutputStr`.
- Map text/image arrays to Bifrost `ResponsesFunctionToolCallOutputBlocks` (image as data URL `input_image`).
- Custom JSON types with `MarshalJSON` need `json:",omitzero"` plus `IsZero()` so empty union values are omitted from Anthropic response JSON (avoid `"content":null` on text blocks).

## Layer split
- Claude Code `StreamEvent.Content` is a string, so the stream parser may join text blocks from array-form `tool_result`. That flatten strategy must not be copied into the gateway because it drops images.
- PR #68 gateway text-only flatten is insufficient for multimodal tool results; supersede it with OutputBlocks mapping.

## Scope note
`TERN_AGENT_BIND_HOST` from PR #68 is unrelated and stays out of this change set.
