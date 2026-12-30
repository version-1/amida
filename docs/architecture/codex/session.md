# Sessions, Threads and Turns

[English](session.md) · [日本語](session.ja.md) · [Architecture](../README.md) · [Codex](README.md)

A Session is an Amida lookup key. A Thread stores Codex conversation history. One Agent Action Attempt starts one Turn. Save Thread and Turn IDs with the attempt in SQLite. Serialize Turns on a given Thread. Different Threads can run concurrently.

| Selection | Base key within an instance |
| --- | --- |
| No Session | Node Run ID |
| Named, `graph` (default) | Graph Run ID + name |

Named Sessions initially stay within a Graph Run. A retry keeps its Thread and workspace. Graph recovery starts a new Node Run and resolves the Session again.

## Parallel branches

Use independent Threads for parallel work. Do not share one named Session across concurrent paths. Pass results through Node outputs or Artifacts. After the join, sequential Nodes can reuse the parent Session.

Defer `workflow` scope and automatic `thread/fork`. When parallel Session sharing is introduced, isolate branch history at the fork and return to the original Thread at the join without merging.
