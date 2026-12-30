# システムの境界

[English](overview.md) · [日本語](overview.ja.md) · [設計目次](README.ja.md)

CLI とデーモンを 1 つの実行ファイルで配布する。デーモンはモジュラーモノリスとし、ブラウザに GUI を配信する。

```mermaid
flowchart TB
  CLI -->|REST| API
  Browser -->|REST| API
  subgraph Daemon
    subgraph Engine
      Scheduler --> Transitions
    end
    API --> Scheduler
    Scheduler --> Store
    Scheduler --> Action
    Action -->|results| Scheduler
    API -->|read events| Store
    Action --> Client[Codex Client]
  end
  Store --> SQLite
  Action --> Workspace
  Client <-->|stdio| Codex[Codex App Server]
  API -->|SSE| Browser
  API -->|SSE| CLI
```

## 操作から結果まで

1. API でアクセスを確認し、プロジェクトのファイルを解決して実行定義を固定する。
2. エンジン内の単一スケジューラが保存済みの状態から実行可能な Node を導出する。空き枠に応じて試行を Goroutine で開始する。
3. SQLite に状態とイベントをまとめて保存する。SSE は再接続時も同じイベント履歴から確定済みの行を直接読み出す。
