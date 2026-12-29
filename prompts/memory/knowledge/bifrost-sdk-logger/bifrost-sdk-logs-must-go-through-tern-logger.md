---
id: bifrost-sdk-logs-must-go-through-tern-logger
knowledge_id: bifrost-sdk-logs-must-go-through-tern-logger
title: Bifrost SDK logs must go through Tern logger
status: current
category_path: bifrost-sdk-logger
created_at: 2026-12-29T07:42:43.7868657Z
last_updated: 2026-12-29T07:42:43.7868657Z
source_event_ids:
    - E-01MB0BRGB4EFVK3YF67M7D6Y15
---

# Bifrost SDK logger must go through Tern logger

- `initBifrostSDK` must pass a Bifrost `schemas.Logger` adapter. Passing `Logger: nil` makes Bifrost `DefaultLogger` write Info JSON to process stdout.
- Embedded servers that inject `server.WithLogger` expect Bifrost SDK logs, including shutdown messages, to follow that logger and not pollute stdout.
- Bifrost Info is mapped to Tern Debug because those SDK messages are routine internals, while Tern Info is reserved for operator-facing lifecycle.
- Bifrost Fatal must be forwarded as Tern Error and must not call `os.Exit`, because an embedded Tern process must not be terminated by the SDK logger.
- `ReloadProfiles` reinitializes Bifrost through the same `initBifrostSDK` path, so the logger adapter must be applied there as well as at first Init.
- A nil Tern logger must not panic and must not fall back to Bifrost `DefaultLogger`; use Tern's default logger instead.
