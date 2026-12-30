# Workflow engine

[English](engine.md) · [日本語](engine.ja.md) · [Architecture](README.md)

Pure transition logic takes a frozen definition, saved state and an event such as a result or deadline. It returns the next state and events. The [scheduler](scheduler.md) coordinates I/O and derives eligible work from committed state.

## Forks and joins

Evaluate `trigger` and `condition` for every edge. Activate all matches. For multiple matches, assign a fork ID and [copy the workspace](storage.md) for each branch. Loop iterations have distinct fork IDs.

An All join waits for every activated path of the declared fork. Ignore paths that never started. Skip the join if any activated path can no longer arrive. Return to the parent workspace and pass results explicitly through outputs and artifacts.

## Failure and completion

Stop Branch is the default. Failure and always edges can still run. Fail Fast requests cancellation across the graph. Continue permits downstream work under the configured transition rules. Track explicit recovery by failed execution ID.

Finish only after active and waiting work settles. Unrecovered required failures fail the graph.
