# Inputs and outputs

JSON Schema defines the types and constraints for Graph and Node inputs and outputs. Validate inputs before processing starts and outputs before passing results on. Treat type mismatches and missing required fields as validation errors.

## Example input schema for an article topic

```json
{
  "type": "object",
  "required": ["topic"],
  "properties": {
    "topic": { "type": "string", "minLength": 1 }
  }
}
```

## Reference scope

- A Node can take inputs from its Graph’s inputs and from the outputs of Nodes that have already run in the same Graph Run.
- A Graph explicitly exposes selected internal results as outputs. A parent passes data to a child through the child Graph’s inputs.
- Pass large files as [Artifact references](artifact.md). Use references for Secrets such as credentials and keep their values out of definitions.

For example, if specification, implementation, and review run in that order, review can read the outputs of both specification and implementation. No extra Edge from specification to review is necessary.

References do not change execution order. Check that the required values are available. In particular, immediately after an Any join, outputs from paths that have yet to arrive may be unavailable. The detailed design of the definition format will specify how to select among multiple results for the same Node in loops or parallel execution.
