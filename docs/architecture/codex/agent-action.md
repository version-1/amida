# Agent Action contract

[English](agent-action.md) · [日本語](agent-action.ja.md) · [Architecture](../README.md) · [Codex](README.md)

This illustrative Node returns a report and a variable list of files. Its output schema must require the `files` array of relative paths.

```yaml
id: implement
input:
  specification: ${nodes.design.output}
action:
  type: agent
  session:
    name: developer
    scope: graph
  reasoning_effort: medium
  prompt_file: ./prompts/implement.md
output:
  $ref: ./schemas/implementation.json
artifacts:
  - name: report
    path: output/report.md
  - name: generated_files
    from: ${output.files}
```

## Prepare the Turn

1. Require exactly one of `prompt` and `prompt_file`. Resolve Markdown and external schema files relative to the definition. Freeze their contents at run start.
2. Stage input artifacts as local copies in the workspace. Replace each reference in the Agent input with its relative path. Never attach or inline the bytes. Append resolved Input as JSON with no prompt templating.
3. Require an inline Node output schema or a file reference. Resolve it and check compatibility before dispatch. Send [`outputSchema`](https://learn.chatgpt.com/docs/app-server) on every `turn/start`, including retries. Wrap prose in a structured field.

## Commit the result

Check final Turn status. Validate the final JSON locally before publishing anything. Treat invalid output as `validation`. Check both declared and returned paths for existence and containment within the workspace. Amida registers only selected files as immutable Artifacts. Downstream Nodes receive references.
