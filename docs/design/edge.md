# Edge

An Edge controls execution order between Nodes. The receiving [Node’s inputs](data.md) specify where its data comes from.

## Evaluating transitions

Use `from` for the source Node and `to` for the destination Node. Once the source Node’s result is final, evaluate `trigger` first, then the optional `condition`.

| trigger | Matches |
| --- | --- |
| [Omitted](definition.md) | Success or failure with Continue |
| `success` | Success |
| `failure` | Failure |
| `always` | Both success and failure |

If the condition is omitted, a matching trigger is sufficient. If present, the condition must also be true. After applying the [failure policy](error-handling.md), follow all matching Edges. Declaration order has no effect on priority.

For example, to publish after approval, require both a successful Human Action and a condition that checks for approval. Use the opposite condition to send rejected work back for revision. To send a notification in either case, omit the approval condition from the notification Edge.

## Recovery transitions

This example uses illustrative syntax to show how to rerun a test after a fix.

```yaml
edges:
  - from: test
    to: fix
    trigger: failure
  - from: fix
    to: test
    recovery: true
```

Carry the failed run’s ID along the repair path. When the test reached via `recovery: true` passes, mark the failure with that ID as recovered. A successful fix alone does not establish recovery.
