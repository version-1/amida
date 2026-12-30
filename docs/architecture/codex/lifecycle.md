# Process lifecycle

[English](lifecycle.md) · [日本語](lifecycle.ja.md) · [Architecture](../README.md) · [Codex](README.md)

Start the user-installed `codex app-server` eagerly with Go `os/exec`. Assign a unique generation ID to each launch. Serialize startup and wait for the old child to exit before starting a replacement.

| Phase | Amida behavior |
| --- | --- |
| Startup | Open SQLite and storage. Establish stdio and complete the [handshake](protocol.md). Check account and models. |
| Ready | Reconcile interrupted work before accepting new Turns on affected Threads. |
| Unavailable | Report Agent unavailability through the API. Keep other Actions and the UI available. |
| Unexpected exit | Invalidate pending requests, apply exponential backoff and retry startup. Stop after repeated failures pending manual intervention. |
| Shutdown | Stop dispatch, persist pending work, disable restarts, close the child connection and wait for exit. |

A process restart restores connectivity. It does not authorize replay of an interrupted Turn. Follow [recovery](recovery.md) for each affected attempt.
