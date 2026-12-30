# Amida architecture

[English](README.md) · [日本語](README.ja.md)

Amida runs workflows on one machine. A Go daemon serves the browser UI, accepts CLI commands and keeps running after either client disconnects. It shares one Codex App Server across Agent Actions.

The [conceptual design](../design/README.md) describes the target behavior. The table below defines the initial scope. API examples are illustrative. Exact schemas and version ranges belong to detailed design.

## Initial scope

| Area | Initial implementation | Deferred |
| --- | --- | --- |
| Shared Graph | Direct file references and frozen run definitions | SemVer, Draft, Publish and SHA-256 manifests |
| Execution | Local built-ins, All joins, Workflow and Node deadlines | Process plugins, containers, remote execution, Any and Each joins, Graph and Action deadlines |
| Workspace | Copy directories at a fork | Optimized snapshots |
| Agent settings | Action overrides Project | Daemon, Workflow and Graph overrides |
| Sessions | Graph scope, independent parallel Threads | Workflow scope and automatic Thread forks |
| Operations | Token counts, Retry, Fail and Cancel | Cost estimates and manual Resume |

## Reading paths

| Task | Documents |
| --- | --- |
| Understand the system | [Overview](overview.md) · [Technology](technology-stack.md) |
| Follow a request | [Frontend](frontend.md) · [API](api.md) · [Backend](backend.md) |
| Trace a run | [Engine](engine.md) · [Scheduler](scheduler.md) · [Executor](executor.md) |
| Locate data | [Projects](project.md) · [Persistence](persistence.md) · [Storage](storage.md) |
| Run an agent | [Codex App Server integration](codex/README.md) |
| Operate and ship | [Security](security.md) · [Testing](testing.md) · [Build and release](build-and-release.md) |
