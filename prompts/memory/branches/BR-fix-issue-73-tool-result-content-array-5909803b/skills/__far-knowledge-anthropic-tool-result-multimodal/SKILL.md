---
apiVersion: agent.meta/v1
kind: capability
id: __far-knowledge-anthropic-tool-result-multimodal
title: "Far-Knowledge: Anthropic tool_result Multimodal Conversion"
description: >-
  Gateway must preserve Anthropic tool_result content-block arrays
  (including images) when converting to Bifrost; do not reuse Claude
  parser text-flatten for gateway conversion.
user_visible: false
manual_only: false
status: current
body: inline
---

# Anthropic tool_result Multimodal Conversion

## Gateway conversion

- Model Anthropic `tool_result.content` as a string-or-blocks union. Do not flatten nested blocks to a single string in the LLM gateway.
- Map string content to Bifrost `ResponsesToolCallOutputStr`.
- Map text and image arrays to Bifrost `ResponsesFunctionToolCallOutputBlocks`. Convert base64 images to data-URL `input_image` blocks.
- Custom JSON union types that implement `MarshalJSON` need `json:",omitzero"` and `IsZero()` so empty values are omitted from Anthropic response JSON (avoid `"content":null` on ordinary text blocks).

## Layer split with Claude Code parser

- `codingagent.StreamEvent.Content` is a string, so the Claude Code stream parser may join text blocks from array-form `tool_result`. That flatten strategy is appropriate only for SSE/event text.
- Do not copy parser flatten into the gateway; it drops images and fails Issue #73 style multimodal history.

## Rejected shortcut

- PR #68 gateway text-only `ToolResultContent` flatten accepts arrays but discards images. Supersede it with OutputBlocks mapping when fixing multimodal `tool_result` conversion.
