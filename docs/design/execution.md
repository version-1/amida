# Execution control

A Graph Run starts at the designated start Node. All paths with matching Edges are eligible to start. You can limit how many tasks run concurrently. A maximum execution count and [timeouts](error-handling.md) bound loops.

## Forks and joins

A join Node explicitly identifies the fork Node in `join.fork`. Each occurrence of a fork gets its own ID at runtime. When a loop passes through the same Node repeatedly, arrivals from different iterations stay separate.

| join.type | When the join runs | Run count |
| --- | --- | --- |
| `all` (default) | Once all paths that started have arrived | Once per fork |
| `any` | When the first path arrives | Once per fork |
| `each` | Whenever a path arrives | Once per arrival |

A join ignores paths whose conditions were false at the fork. If a path starts but stops before reaching the join, making it impossible for all paths to arrive, skip the All join Node. Any can run as soon as one path arrives. Each runs once for every arrival.

Suppose testing and review start after implementation, but a conditional documentation check never starts. All waits only for testing and review. If the review stops before reaching the join, the join Node never runs, even if the tests pass.

## Remaining paths after an Any join

With the default Continue policy, the remaining paths keep running. Later arrivals do not run the join Node again. Cancel requests that the remaining paths stop. It leaves prior side effects, such as writes to external systems, intact.

The join Node uses the [Workspace of the fork](workspace.md). Other paths still running keep their isolated Workspaces even after work downstream of Any begins.

## Completion and outcome

A Graph ends when no tasks are running or pending. Tasks waiting for a human response or a retry count as pending. Even if work downstream of Any has finished, the Graph stays active while other paths are running.

The Graph fails if any [failure of a required Node remains unrecovered](error-handling.md) at completion. For example, even if work downstream of Any succeeds, the Graph fails if a required path that continued running fails without recovery.
