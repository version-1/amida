# Durable state

[English](persistence.md) · [日本語](persistence.ja.md) · [Architecture](README.md)

One SQLite database per daemon holds registrations, run snapshots, execution state, approvals, Codex IDs, usage, artifact metadata and event history. Scope operational records by Instance ID.

## One event history for live delivery and replay

1. Check the attempt ID and state to ignore duplicate or stale completions.
2. Commit state and events with increasing per-run IDs in one transaction. The scheduler derives the next work from this state.
3. [SSE](api.md) reads committed rows after the subscriber’s cursor directly from the event table. No separate outbox or delivery flags are needed.

Stored state is authoritative. Consumers tolerate duplicate delivery. Do not rebuild state from events. External effects cannot participate in this transaction. Reconcile uncertain outcomes separately.

Keep WAL writes short. Put migrations in `migrations/` and sqlc queries in `internal/store`. Defer database portability work until a second backend is needed.
