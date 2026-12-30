# Protocol adapter

[English](protocol.md) · [日本語](protocol.ja.md) · [Architecture](../README.md) · [Codex](README.md)

Use the [Codex App Server protocol](https://learn.chatgpt.com/docs/app-server) over stdio. Each line carries a JSON message. Send `initialize` with client information, wait for its response, then send `initialized` before normal requests. Reserve stdout for protocol messages and capture sanitized stderr separately.

## Routing

Use one reader and one serialized writer. Keep reading while a user decides an approval. Separate response correlation from requests initiated by the server.

| Message | Routing key and handling |
| --- | --- |
| Response | Generation and client request ID → waiting caller |
| Server request | Generation and server request ID → [approval handler](approval.md) or explicit protocol error for unsupported methods |
| Turn notification | Thread and Turn IDs → attempt and internal event |
| Other notification | Route by documented scope. Log unknown method names without raw payloads. |

Never guess an attempt from arrival order. Hold early notifications until the binding is known. On disconnect, invalidate in-flight calls and reconcile uncertain outcomes.

## Compatibility

For each supported release, export schemas with `codex app-server generate-json-schema --out <dir>` and generate Go bindings under `protocol/generated`. Check handshake, message fixtures and unsupported fields before accepting a release.
