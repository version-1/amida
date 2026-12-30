# Verification plan

[English](testing.md) · [日本語](testing.ja.md) · [Architecture](README.md)

Use Go testing for domain and adapter tests, Vitest and Testing Library for UI behavior, Storybook for component states and Playwright for browser flows. Use temporary databases and directories. A scripted stdio fixture should exercise protocol failures without a live account.

| Scenario | Expected observation |
| --- | --- |
| Two edges match with one worker | Workspaces and shared sessions still fork |
| Crash after commit, before publish | SSE replays the event without rerunning the Action |
| Two clients answer one approval | Only the first valid answer reaches Codex |
| Child exits during a Turn | Unknown outcomes stay on hold while unrelated work continues |
| Published prompt changes | Manifest verification rejects the run |
| Invalid structured result | Validation precedes retry and artifact publication |
