# Error handling

An Action classifies and returns errors. The Node decides whether to retry and chooses failure transitions only after all attempts finish. The Graph evaluates unrecovered failures at completion.

## Retries

Retries are disabled by default. A Node’s Retry Policy can specify the maximum number of attempts (including the first), the wait interval, how the interval increases, and which errors qualify for retries.

| Error | Meaning | Retried by default when retries are enabled |
| --- | --- | --- |
| `timeout` | A single attempt exceeded its deadline | Yes |
| `transient` | Temporary failure such as a network interruption | Yes |
| `rate_limit` | Request limit reached | Yes |
| `validation` | Input or output validation failed | No |
| `permission` | Insufficient permissions | No |
| `execution` | Execution failure such as an abnormal command exit | No |
| `wait_timeout` | The deadline for a human response passed | No |
| `unknown` | Unclassified error | No |

Retries occur within the same Node Run, which records each attempt. Intermediate failures do not trigger Edge transitions. Retrying an Action that writes to an external system can duplicate writes.

## After a final failure

A Node’s `on_failure` setting determines how its failure affects other tasks.

| Policy | Behavior |
| --- | --- |
| Stop Branch (default) | Stop normal progress on the failed path. Independent paths continue, and failure and always Edges remain eligible |
| Fail Fast | Halt the entire Graph and request cancellation of running tasks |
| Continue | Continue processing, including tasks downstream of the failed Node. Keep the failure record |

Continue allows Edges with an omitted trigger after failure. [Explicit `success`](definition.md) matches only success.

## Recovery and Graph outcome

Nodes are required by default (`required: true`). A failure of an optional Node stays on record but cannot cause the Graph to fail on its own. This setting is independent of `on_failure`, which controls execution after failure.

When a rerun via a [recovery Edge](edge.md) succeeds, mark only the corresponding failure as recovered. Success at the same Node in a different iteration does not automatically resolve previous failures.

The Graph fails if any required Node has an unrecovered failure when the Graph ends. Recovered failures, tasks skipped because of conditions, and intentional cancellations by Any do not count as failures.

## Timeouts

Deadlines are optional at each level. A child cannot run beyond the time remaining at a higher level, even if its own deadline is later.

| Scope | What the timeout covers and what happens when it expires |
| --- | --- |
| Workflow | Limits the duration of the entire run |
| Graph | Covers the entire Graph Run. On expiry, requests cancellation of tasks within the Graph |
| Node | Includes retries and the waits between attempts. On expiry, stops retries and finalizes the failure |
| Action | Covers one attempt. A timeout may qualify for a retry |

By default, ordinary timeouts exclude time spent waiting for human responses. You can configure them to include it. The timer keeps running while other work progresses in the Graph. Only periods spent waiting solely for human responses are excluded by default.

A Human Action can have a separate response deadline. If it expires, the Node fails with `wait_timeout`. To send a reminder or reassign the task, follow a failure Edge to another Node.
