# Conceptual model

A Workflow defines the work as a whole. A Graph describes its structure. Each run of the same definition has its own execution record.

## Definitions and execution records

| Definition | Runtime concept | Responsibility |
| --- | --- | --- |
| [Workflow](workflow.md) | Workflow Run | Manage the entire process starting from a single root Graph |
| [Graph](graph.md) | Graph Run | Group the start Node, the sets of Nodes and Edges, and the inputs and outputs |
| [Node](node.md) | Node Run | Resolve inputs and control the execution of one Action |
| Action | Action Attempt | Try to perform the task once |
| [Edge](edge.md) | Edge Transition | Record a transition to the next Node based on the source Node’s result |

Suppose a test Node retries once after a network failure. After a fix, the workflow calls the test Node again. The first Node Run contains two Action Attempts. The call after the fix starts a separate Node Run.

An Action that runs a Graph starts a child Graph Run. The parent uses the child’s inputs, outputs, and success or failure status without depending on its internal structure.

## Working data and artifacts

A [Workspace](workspace.md) is a work area that can change during execution. An [Artifact](artifact.md) is an immutable result. Execution records track which Artifacts each task used and what it produced.
