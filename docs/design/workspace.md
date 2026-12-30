# Workspace

A Workspace is an area where tasks can edit files. Each Workflow Run gets a root Workspace. Nodes use the Workspace of their Graph.

## Graph boundaries

By default, a child Graph inherits the caller’s Workspace. For example, when code generation and testing run in sequence, the tests can read the newly generated files. To protect the parent’s files from changes, give the child Graph its own isolated Workspace.

## Automatic isolation at a fork

The number of Edges that meet their transition criteria determines isolation. Neither the total number of Edges in the definition nor the concurrency limit affects this decision.

| Matching Edges | Behavior |
| --- | --- |
| 0 | Transitions end on this path |
| 1 | Keep the current Workspace |
| 2 or more | Create an independent Workspace for each path from a snapshot taken at the fork |

```text
Implement [W1]
├── Review code         [W2] ──┐
└── Check documentation [W3] ──┴── Summarize results [W1]
```

At a [join](execution.md), execution returns to the Workspace of the designated fork. With nested forks, the inner join returns to the inner fork’s Workspace. Changes from separate paths never merge automatically. For example, to use a report from W2, create an [Artifact](artifact.md) in W2 and have the summary Node import it into W1 using its reference.

Isolation covers only changes within the Workspace. Writes to external APIs remain visible outside it.
