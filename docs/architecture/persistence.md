# Durable state

[English](persistence.md) · [日本語](persistence.ja.md) · [Architecture](README.md)

One SQLite database per daemon stores project registrations, immutable run snapshots, run and attempt state, queue entries, approvals, Codex identifiers, artifact metadata and event history. Scope operational records and queries by Instance ID.

## Transactional outbox

1. Check the current revision and expected attempt. Reject stale updates.
2. Commit state, newly eligible work and events with increasing per-run IDs in one transaction.
3. Publish committed events through [SSE](api.md). A crash after commit allows replay without repeating the Action.

Stored state is authoritative. Consumers tolerate duplicate delivery. Do not rebuild state from events. External effects cannot participate in this transaction. Reconcile uncertain outcomes separately.

Use WAL and short writes with optimistic locking. Keep migrations under `migrations/` and generate queries with sqlc. Isolate SQLite details behind repository interfaces for a future PostgreSQL adapter.
