# Workflow engine

[English](engine.md) · [日本語](engine.ja.md) · [Architecture](README.md)

The engine receives a frozen definition, current run state and a fact such as an attempt result or deadline. It returns the next state, work to enqueue and events. The application persists these together. The engine performs no I/O.

## Forks and joins

Evaluate `trigger` and `condition` for every edge. Activate all matches. For multiple matches, identify this fork occurrence, snapshot the workspace and isolate each branch. Repeated visits in a loop have distinct IDs.

| Join | Decision for the declared fork |
| --- | --- |
| All (default) | Wait for all activated paths. Skip if any can no longer arrive. |
| Any | Run once on first arrival. Let others finish unless cancellation was requested. |
| Each | Run once for each arrival. |

Restore the parent workspace and session at the join. Pass results through outputs and artifacts. Never merge files or thread history automatically.

Each can start multiple continuations on the same parent workspace. Serializing Turns on one Thread does not protect files used by Commands or other Sessions. Detailed design must specify how to prevent concurrent writes across those continuations.

## Failure and completion

Stop Branch is the default. Failure and always edges can still run. Fail Fast requests cancellation across the graph. Continue permits downstream work under the configured transition rules. Track explicit recovery by failed execution ID.

Finish only after all active and waiting work settles. Unrecovered required failures fail the graph. A successful Any path cannot hide a late required failure.
