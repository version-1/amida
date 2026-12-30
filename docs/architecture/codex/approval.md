# Approval mediation

[English](approval.md) · [日本語](approval.ja.md) · [Architecture](../README.md) · [Codex](README.md)

Only a [Codex server request](https://learn.chatgpt.com/docs/app-server) opens an Agent approval. Use the child generation and server request ID as the key. Associate the request with its project, run, Node, Thread and Turn.

1. Persist a sanitized request and set the Node to `waiting_approval`. Notify clients by SSE. Exclude the wait from ordinary timeouts by default and let independent paths proceed.
2. Show the operation and context in the CLI and Web UI. Offer only decisions allowed for that request by its protocol version. Codex controls their scope. Never cache an answer for automatic reuse.
3. Accept the first authorized valid response with a conditional database update. Send it once and distinguish the recorded answer from confirmation by Codex. Reject duplicates and expired requests.
4. Close the prompt when resolved or cleared. `serverRequest/resolved` alone does not imply that the operation succeeded. A disconnected child invalidates pending requests. Follow [recovery](recovery.md).
