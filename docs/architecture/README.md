# Amida architecture

[English](README.md) · [日本語](README.ja.md)

Amida runs workflows on one machine. A Go daemon serves the browser UI, accepts CLI commands and keeps running after either client disconnects. It shares one Codex App Server across Agent Actions.

This guide applies the [conceptual design](../design/README.md) to a single-machine deployment.

## Reading paths

| Task | Documents |
| --- | --- |
| Understand the system | [Overview](overview.md) · [Technology](technology-stack.md) |
| Follow a request | [Frontend](frontend.md) · [API](api.md) · [Backend](backend.md) |
| Trace a run | [Engine](engine.md) · [Scheduler](scheduler.md) · [Executor](executor.md) |
| Locate data | [Projects](project.md) · [Persistence](persistence.md) · [Storage](storage.md) |
| Run an agent | [Codex App Server integration](codex/README.md) |
| Operate and ship | [Security](security.md) · [Testing](testing.md) · [Build and release](build-and-release.md) |
