# システムの境界

[English](overview.md) · [日本語](overview.ja.md) · [設計目次](README.ja.md)

単一の実行ファイルに CLI とデーモンを収める。デーモンはモジュラーモノリスとする。初期構成では外部 DB や分散ワーカーを必要としない。GUI にはブラウザを使い、デスクトップアプリは作らない。

```mermaid
flowchart TB
  CLI -->|REST| API
  Browser -->|REST| API
  subgraph Daemon
    API --> Application
    Application --> Engine
    Application --> Repository
    Scheduler --> Repository
    Scheduler --> Executor
    Executor -->|results| Application
    Publisher -->|read events| Repository
    Executor --> Agent
  end
  Repository --> SQLite
  Executor --> Workspace
  Agent <-->|stdio| Codex[Codex App Server]
  Publisher -->|SSE| Browser
  Publisher -->|SSE| CLI
```

## 操作から結果まで

1. API がアクセスを確認する。アプリケーション層がプロジェクトのファイルを解決し、実行定義を固定する。
2. エンジンが実行可能な処理を決める。アプリケーション層が状態、キュー、イベントをまとめて確定する。
3. スケジューラが処理を割り当てる。実行結果もアプリケーション層を通して反映する。クライアントは再接続時にイベントを再取得できる。

API、実行処理、保存処理の境界を保ち、将来のサーバー配置に備える。リモートワーカー、コンテナ分離、PostgreSQL は将来の選択肢とする。
