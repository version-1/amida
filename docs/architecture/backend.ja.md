# バックエンドの依存関係

[English](backend.md) · [日本語](backend.ja.md) · [設計目次](README.ja.md)

`cmd/amida` が Cobra のコマンドを振り分ける。クライアント操作は API を呼ぶ。`internal/daemon` はサーバー、ワーカー、リポジトリ、Codex プロセスの組み立てと停止順序を管理する。

| `internal/` 配下 | 責務 |
| --- | --- |
| `domain/{project,workflow,graph,execution,artifact}` | 値、識別子、不変条件 |
| `engine` | ドメインの値から状態遷移を計算 |
| `application` | ユースケース、トランザクション、外部処理の窓口を管理 |
| `scheduler`、`executor`、`action` | 処理の取得、試行の実行、種類別の Action への接続 |
| `api`、`cli` | HTTP とコマンドの入力を変換 |
| `infrastructure/{sqlite,filesystem,secret,codex}` | 外部処理の実装 |

Go の小さなインターフェースを利用側に置く。通信や SQL の生成型はアダプター内に閉じる。ドメインとエンジンはドライバー、HTTP ハンドラー、Codex の型に依存しない。
