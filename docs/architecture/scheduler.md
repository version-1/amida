# Scheduling and restart

[English](scheduler.md) · [日本語](scheduler.ja.md) · [Architecture](README.md)

One scheduler in `internal/engine` serializes dispatch decisions. Recompute eligible Nodes from the frozen graph, execution state, join arrivals and retry times on startup and after relevant changes or timers. This requires no separate job queue or competing claims.

1. Acquire a semaphore slot without blocking the scheduler. Persist the attempt ID and running state before launching a goroutine. If all slots are busy, reconsider eligible work when a slot opens.
2. Execute outside the transaction. Return results with the attempt ID. Ignore stale or duplicate completions.
3. Persist outcomes and waits with their events. Release slots on completion or suspension. Reacquire a slot before resuming active work.

## Deadlines

Use Go contexts for cancellation. Enforce Workflow and Node deadlines initially, including retries in the Node budget. Defer separate Graph and Action timeouts. Human and approval waits pause ordinary timers by default. Keep the Workflow clock running while another path works. Persist remaining budgets and independent response deadlines.

On restart restore timers and reconcile in-flight attempts before scheduling. A lost connection cannot establish failure. Keep uncertain effects on hold as in [Codex recovery](codex/recovery.md).
