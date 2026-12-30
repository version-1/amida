# Amida conceptual design

In Amida, a Node defines a task and an Edge defines when to proceed to another task. You can group tasks into a Graph and reuse it as part of another task.

For the initial subset of this target design, see [architecture scope](../architecture/README.md).

## Example of testing and reviewing a change

```mermaid
flowchart LR
    start[Implement] --> test[Test]
    test -->|Failure| fix[Fix]
    fix -->|Success · Recovery| test
    test -->|Success| review[Review code]
    test -->|Success| docs[Check documentation]
    review --> report[Summarize results]
    docs --> report
```

1. If the test fails, fix the problem and rerun the test for that specific failure. If the test passes, mark the failure as recovered.
2. When the test passes, two Edges match. The code review and documentation check each run in a separate Workspace.
3. The “Summarize results” Node specifies “Test” as its fork and waits for both paths to arrive. It uses the Workspace from before the fork and reads the outputs of both Nodes to compile the report.

## Design guide

| Topic | Document |
| --- | --- |
| How task definitions relate to execution records | [Conceptual model](concepts.md) |
| Where execution starts and how to configure it | [Workflow](workflow.md) |
| How to group and reuse tasks | [Graph](graph.md) |
| Who or what performs a task | [Node and Action](node.md) |
| How to choose the next task | [Edge](edge.md) |
| How parallel paths join and when execution ends | [Execution control](execution.md) |
| How to pass and validate data | [Inputs and outputs](data.md) |
| How to manage changes during execution | [Workspace](workspace.md) |
| How to store and trace results | [Artifact](artifact.md) |
| How to handle failures, retries, recovery, and deadlines | [Error handling](error-handling.md) |

This design specifies behavior. Later design work will cover the implementation language, persistence, execution infrastructure, and exact syntax of definition files.
