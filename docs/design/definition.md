# Workflow syntax and execution rules

[日本語](definition.ja.md) · [Workflow](workflow.md) · [JSON Schema](../../schemas/workflow.schema.json)

Validate a single YAML 1.2 or JSON document as the same JSON value. Require string keys and reject duplicate keys before conversion. Check structure against Draft 2020-12, resolve names at load time, and check result counts and values at runtime.

## Reading a definition

The [review YAML](../../schemas/test/review.yaml) shows every Action and a join. The [loop JSON](../../schemas/test/loop.json) selects multiple results. External files and services are illustrative.

- A Workflow has a `name` and exactly one `root`. Set `max_parallel` to limit concurrent execution slots.
- A Graph lists `nodes` and specifies one starting Node ID in `start`. Omitted `edges` means an empty array. Node IDs must be unique within the Graph. Resolve the start, both Edge endpoints, `join.fork`, and result references locally. Reject unknown IDs.
- Graph `input` and `output` are JSON Schemas. Validate the resolved `publish` object as output. Use `publish: {}` to expose no fields.
- Node `input` maps fields to values and defaults to an empty object. Check resolved input against `input_schema` and each attempt’s output against `output`. Pass only resolved input to a child.

| action.type | Configuration |
| --- | --- |
| `agent` | Require exactly one of `prompt` and `prompt_file`, plus Node `output`. Follow the [Agent contract](../architecture/codex/agent-action.md) |
| `command` | Run `command` with each element of `args` as a separate argument |
| `http` | Set `method` and an absolute HTTP(S) `url` |
| `human` | Wait for approval or rejection of `prompt`. Set `input` to request a [text response](node.md#human-responses) |
| `graph` | Embed a Graph in `inline` or reference it via `shared`. Inherit the Workspace by default |

Resolve the path in `shared: {path: graphs/review/graph.yaml, version: v1}` under the Project’s `.amida/`. The resolved file must stay within that directory and satisfy `$defs.graph`. Require a version. If a pinned version such as `v1` is missing, refuse to start. Only explicit `latest` selects the newest version at run start. Snapshot all content recursively and reuse it across iterations and resumes. Resolve prompts and external schemas relative to their defining file.

## Values and multiple results

Use one of these values per field in Node `input` or Graph `publish`. There is no substring interpolation.

| Value | Meaning |
| --- | --- |
| `{literal: 42}` | Any JSON value, unchanged |
| `{artifact_id: doc-1}` | Immutable Artifact reference without a storage path |
| `{secret: REVIEW_TOKEN}` | Node input only. Resolve at runtime and keep the value out of definitions, history and logs |
| `${input.topic}` | Field of the current Graph input. Use `${input}` for the whole input |
| `${nodes.write.artifacts.report}` | Named export. A single `path` yields one reference. A `from` expression reads an output array of paths and yields references in registration order |
| `${nodes.ask.output.approved}` | Output field when exactly one successful result exists |

Consider successful Node Runs finalized in this Graph Run at resolution time. Order them by persisted completion event, including parallel completions. Exclude intermediate retry attempts. Finalize the source before evaluating its Edges.

- With multiple results, an omitted selector gives `ambiguous`. Append `[1]` (one-based position), `[latest]` (last), or `[all]` (map the remaining path over results in order) to the Node ID. The same rule applies to Artifacts.
- No results, an out-of-range index or any missing field gives `unavailable`. A present `null` is a value. References never wait, including for outstanding paths after Any.
- For approvals false then true, `${nodes.ask[all].output.approved}` returns `[false, true]`. Selecting `[latest]` returns true.

## Transitions and joins

After [retries](error-handling.md) finish, select candidates using this table. Explicit `success` takes precedence over Continue. Continue preserves the failure record and required status.

| Final result and on_failure | Omitted | success | failure | always |
| --- | --- | --- | --- | --- |
| Success | Yes | Yes | No | Yes |
| Failure, stop_branch (default) | No | No | Yes | Yes |
| Failure, continue | Yes | No | Yes | Yes |
| Failure, fail_fast | No | No | No | No |

Evaluate `condition` only for candidates. For example, `{ref: '${nodes.approve.output.approved}', op: eq, value: true}` matches boolean true and rejects the string "true". Use `eq` for JSON scalar equality without coercion and `ne` for its inverse. An omitted condition is true. Evaluate all candidates before following every match, regardless of declaration order. Reference errors and non-scalar comparisons are validation failures. A condition error fails the Graph without dispatching any transitions.

Count only started paths per occurrence of `join.fork`. Run `all` (default) once after all arrive, `any` once on first arrival, and `each` on every arrival. Only Any accepts `remaining`. The default `continue` lets other paths proceed. Use `cancel` to request cancellation. See [joins and termination](execution.md) and [recovery](edge.md).

## Limits and verification

Set `timeout_ms` in positive milliseconds from the start of each Workflow, Graph, Node or Action. The earliest deadline wins. Node time includes retries and delays. Action time covers one attempt. Count time spent waiting solely for humans only with `include_human_wait: true`. Human `wait_timeout_ms` runs independently and expires with `wait_timeout`. Starting beyond Graph `max_node_runs` fails the Graph. Retries do not increment this count.

Omitting `retry` allows one attempt. Count the first attempt in `max_attempts`. Eligible errors default to timeout, transient and rate_limit. After failure n, wait `interval_ms × multiplier^(n−1)` milliseconds (defaults 0 and 1). Retry only while attempts and time remain.

Run these commands at the repository root with Node.js 20. Tests compile the schema, check valid and invalid examples, and exercise execution rules with simulated persisted results.

```sh
npm ci --prefix schemas
npm test --prefix schemas
```
