# Scheduling and restart

[English](scheduler.md) · [日本語](scheduler.ja.md) · [Architecture](README.md)

Keep ready work, retry times and deadlines in SQLite. A bounded Go worker pool limits concurrency. The worker count changes throughput without changing fork or join semantics.

1. Claim a ready item in a short transaction using the expected revision. Only the successful claimant dispatches it.
2. Run outside the transaction. Attach the attempt ID to results so duplicate or stale completions cannot advance the graph twice.
3. Save the result and next work together. Persist waits so human input and retry delays do not occupy execution slots.

## Deadlines

Propagate cancellation through Go contexts. Respect the earliest applicable Workflow, Graph, Node and Action deadline. A Node budget includes retries. Human and approval waits pause ordinary timers by default. Keep the graph clock running while another branch works. Persist remaining budgets and independent response deadlines.

On restart, restore timers and unclaimed work. Reconcile in-flight attempts before dispatch. A lost connection alone never proves that an external operation failed. See [Codex recovery](codex/recovery.md).
