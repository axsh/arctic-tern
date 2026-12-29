# Features

This directory contains deployable applications of Tern. Each feature is an independent Go module with its own `go.mod`.

`./scripts/process/build.sh` tests and builds every `features/*/go.mod` into `bin/<feature-name>`.

## Current features

| Directory | Binary | Role |
| :--- | :--- | :--- |
| `features/tern/` | `bin/tern` | Main server (CAWA + LLMGP) |
| `features/ternctl/` | `bin/ternctl` | CLI client |
| `features/vault-cli/` | `bin/vault-cli` | Key Vault management CLI |
| `features/voice_demo/` | `bin/voice_demo` | Voice demo Example (Realtime + CAWA) |
| `features/log-viewer/` | `bin/log-viewer` | WebSocket log viewer |
| `features/overkill/` | `bin/overkill` | Internal dead-code analysis tool |

## Directory convention

`./scripts/process/build.sh` expects `features/<feature-name>/go.mod`. Many features keep `package main` at the feature root rather than under `cmd/`. See each feature directory for its actual layout.

Public HTTP API details live in [docs/reference-manual-web-apis.md](../docs/reference-manual-web-apis.md).
