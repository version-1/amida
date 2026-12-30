# Cancellation and recovery

[English](recovery.md) · [日本語](recovery.ja.md) · [Architecture](../README.md) · [Codex](README.md)

Use [`turn/interrupt`](https://learn.chatgpt.com/docs/app-server) for the target Thread and Turn. Keep the shared server running. Wait for the terminal status, since acknowledgment alone does not establish interruption.

## After a disconnect

Invalidate old approval IDs. Resume the saved Thread with `thread/resume` and inspect the recorded Turn, paging through history when necessary. Restoring conversation history does not prove that an interrupted command completed. Never resubmit an old approval.

- Confirmed terminal result → reconcile once with the stored attempt. A successful result still requires output validation.
- Confirmed active Turn → keep monitoring. A fresh approval request starts a new wait.
- Uncertain outcome or unconfirmed interruption → persist `waiting_recovery`. Do not dispatch another Turn automatically.

## Operator choices

Show sanitized logs, workspace changes and available Thread history. Record the decision and outcome. Retry requires confirmation that the previous Turn is inactive. Defer the manual Resume action that asks a new Turn to continue partial work. Automatic `thread/resume` for status reconciliation remains necessary.

| Action | Effect |
| --- | --- |
| Retry | Start a new Turn on the same Thread with the original prompt, input and workspace |
| Fail | Finalize Node failure and apply the failure policy |
| Cancel | Cancel the Node and record any unresolved external effects |
