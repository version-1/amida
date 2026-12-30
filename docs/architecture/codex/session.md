# Sessions, Threads and Turns

[English](session.md) · [日本語](session.ja.md) · [Architecture](../README.md) · [Codex](README.md)

A Session is an Amida lookup key. A Thread stores Codex conversation history. One Agent Action Attempt starts one Turn. Save Thread and Turn IDs with the attempt in SQLite. Serialize Turns on a given Thread. Different Threads can run concurrently.

| Selection | Base key within an instance |
| --- | --- |
| No Session | Node Run ID |
| Named, `graph` (default) | Graph Run ID + name |
| Named, `workflow` | Workflow Run ID + name |

Include the active fork path in the binding. Never share across Workflow Runs. A retry keeps the Thread and workspace. A graph recovery creates a new Node Run and resolves the Session again.

## Example

At fork F, developer Thread T has completed Turn 7. Record the branch point and use [`thread/fork`](https://learn.chatgpt.com/docs/app-server) through Turn 7 for each branch. Bind T1 to W1 and T2 to W2. If no parent Thread exists, start independent branch Threads.

At the matching join return to T and the parent workspace. An Any join can advance T while another branch continues on T2. Never merge conversation histories. Use outputs and artifacts for explicit handoff.
