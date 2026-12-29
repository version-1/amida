# Graph

A Graph is a directed graph of Nodes and Edges that represents a sequence of tasks. It has an explicit start Node and supports conditional branches, parallel execution, and loops. No dedicated end Node is required. Execution state determines [when the Graph ends and whether it succeeds](execution.md).

## Composing Graphs

To nest tasks, specify a Graph as a Node’s Action. Root and child Graphs follow the same input and output rules.

| Form | Where the definition lives | Example |
| --- | --- | --- |
| Inline Graph | Embedded in the caller | Proofreading steps specific to one article |
| Shared Graph | Managed separately and referenced by the caller | Research steps shared by article writing and video production |

Both forms declare [inputs and outputs](data.md) explicitly. Neither parent nor child can refer directly to the other’s internal Nodes. [Workspace inheritance](workspace.md) is independent of the scope of references to Node inputs and outputs.

## Shared Graph versions

Each Node that references a Shared Graph specifies a version. By default, the Node pins a specific version. Explicitly selecting `latest` resolves to the newest version available when the run starts.

Suppose article writing pins v1 and video production uses the latest version. For runs that start after the release of v2, article writing uses v1 and video production uses v2. Runs already in progress keep their original versions, even when a loop calls the Graph again or a run resumes after an interruption.
