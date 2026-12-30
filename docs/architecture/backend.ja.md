# バックエンドの依存関係

[English](backend.md) · [日本語](backend.ja.md) · [設計目次](README.ja.md)

Go パッケージは機能ごとに分ける。CLI は HTTP API を呼び出す。エンジン、保存処理、実行処理、共有する Codex 子プロセスの組み立てはデーモンに集約する。

```text
cmd/amida/
internal/
  workflow/
  engine/
  action/
  codex/
  project/
  workspace/
  artifact/
  store/
  api/
  cli/
  daemon/
```

| パッケージ | 責務 |
| --- | --- |
| `workflow` | 定義の型、読み込み、検証 |
| `engine` | 状態遷移、スケジューリング、復旧判断 |
| `action` | 組み込み Action の振り分け、実行、結果検証 |
| `codex` | [App Server クライアント](codex/README.ja.md)と通信形式の変換 |
| `project` | Project 登録、Instance、ファイル参照 |
| `workspace`、`artifact` | 作業ディレクトリと不変の成果物をそれぞれ管理 |
| `store` | SQLite、sqlc のクエリ、トランザクション |
| `api`、`cli`、`daemon` | REST・SSE、コマンド、プロセス管理をそれぞれ担当 |

`engine` 内で状態遷移の計算を入出力から分離し、スケジューラが保存と実行を調整する。SQL や通信の生成型は担当パッケージに閉じる。インターフェースは必要な箇所だけ利用側に置く。
