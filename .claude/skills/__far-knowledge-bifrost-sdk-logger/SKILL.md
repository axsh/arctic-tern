---
apiVersion: agent.meta/v1
kind: capability
id: __far-knowledge-bifrost-sdk-logger
title: "Far-Knowledge: Bifrost SDK Logger"
description: >-
  LLM gateway must pass a Bifrost logger adapter so SDK logs follow
  Tern logger and never write JSON to process stdout.
user_visible: false
manual_only: false
status: current
body: inline
---

# Bifrost SDK Logger

## Adapter boundary

- `initBifrostSDK` must pass a Bifrost `schemas.Logger` adapter. Passing `Logger: nil` makes Bifrost `DefaultLogger` write Info JSON to process stdout.
- Embedded servers that inject `server.WithLogger` expect Bifrost SDK logs, including shutdown messages, to follow that logger and not pollute stdout.
- A nil Tern logger must not panic and must not fall back to Bifrost `DefaultLogger`; use Tern's default logger instead.

## Level mapping

- Bifrost Info is mapped to Tern Debug because those SDK messages are routine internals, while Tern Info is reserved for operator-facing lifecycle.
- Bifrost Fatal must be forwarded as Tern Error and must not call `os.Exit`, because an embedded Tern process must not be terminated by the SDK logger.
- `SetLevel` and `SetOutputType` are ignored. Level, format, and destination stay with the Tern logger.

## Reinitialization

- `ReloadProfiles` reinitializes Bifrost through the same `initBifrostSDK` path, so the logger adapter must be applied there as well as at first Init.
