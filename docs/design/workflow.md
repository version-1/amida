# Workflow

[Definition syntax and execution rules](definition.md)

A Workflow has a name, a description, execution settings, and exactly one root [Graph](graph.md). The inputs and outputs of the root Graph form the public interface of the Workflow.

For example, if the root Graph for writing an article takes a topic and returns an Artifact reference to the article, users of the Workflow see those same inputs and outputs. For format conversions, add a conversion Node inside the Graph.

## Execution steps

1. Load the YAML or JSON definition and resolve the versions of all referenced Graphs.
2. [Validate the inputs](data.md) and create a root Workspace for each Workflow Run.
3. Run the root Graph from its start Node. You can limit concurrency and set a timeout for the entire Workflow.
4. When the root Graph finishes, use its success or failure status and outputs as the Workflow result.

## Interruption and resumption

Persist execution state so that interrupted Workflow Runs can resume. Keep the resolved definition, attempt history, fork and join state, unrecovered failures, wait deadlines, and references to Workspaces and Artifacts.

Resume with the same definition. The execution infrastructure design will specify how to check whether an external operation completed and how to prevent duplicate execution after an interruption.
