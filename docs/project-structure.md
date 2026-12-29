# Project Structure

High-level layout of the Tern repository.

## Layout

```
tern/
  client/             # Go client library (Root package)
  server/             # Server framework (Root package)
  features/           # Deployable applications
    tern/             # Main server (CAWA + LLMGP)
    ternctl/          # CLI client
    vault-cli/        # Key Vault management CLI
    voice_demo/       # Voice demo Example (Realtime + CAWA)
    log-viewer/       # WebSocket log viewer
  shared/libs/go/     # Shared Go libraries
    codingagent/      # Coding Agent adapters
    llmgateway/       # LLM Gateway providers; Bifrost SDK logs go through Tern's logger
    config/           # Configuration loading
    vault/            # Secret management
    logger/           # Logger interface used by server.WithLogger
  settings/           # Configuration files
    example/          # Minimal config for getting started
    demo/             # Full-featured config for development
  examples/           # Working examples
    minimal-server/   # Minimal server setup
    minimal-client/   # Minimal client usage
  scripts/            # Build and test scripts
  docs/               # Documentation resources
```

HTTP API details: [Web API reference](reference-manual-web-apis.md). Protocol notes: [SSE chunk protocol](sse-chunk-protocol.md) and [Client SSE tool_input](client-sse-tool-input.md).

---
