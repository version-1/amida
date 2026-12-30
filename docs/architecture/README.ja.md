# Amida のアーキテクチャ

[English](README.md) · [日本語](README.ja.md)

Amida は単一マシンでワークフローを実行する。Go 製のデーモンがブラウザに UI を配信し、CLI からの操作も受け付ける。クライアントを閉じても処理を続ける。Agent Action はデーモンごとに 1 つの Codex App Server を共有する。

[概念設計](../design/README.ja.md)は将来を含む動作を示す。初期実装の範囲は次の表に従う。API は例示とし、厳密なスキーマと対応バージョンは詳細設計で定める。

## 初期実装の範囲

| 領域 | 初期実装 | 延期する機能 |
| --- | --- | --- |
| Shared Graph | ファイル参照と実行定義の固定 | SemVer、Draft、Publish、SHA-256 マニフェスト |
| 実行 | ローカルの組み込み Action、All 合流、Workflow と Node の期限 | 外部プロセス型プラグイン、コンテナ、リモート実行、Any・Each 合流、Graph と Action の期限 |
| Workspace | 分岐時にディレクトリをコピー | スナップショットの最適化 |
| Agent 設定 | Project の設定を Action で上書き | Daemon、Workflow、Graph での上書き |
| Session | Graph 内で共有し、並列経路は別 Thread | Workflow 全体の共有、Thread の自動 Fork |
| 運用 | トークン数の記録、Retry・Fail・Cancel | 費用推定、手動 Resume |

## 目的別の読み方

| 目的 | 参照先 |
| --- | --- |
| 全体像を把握する | [構成](overview.ja.md) · [技術選定](technology-stack.ja.md) |
| 操作の流れを追う | [フロントエンド](frontend.ja.md) · [API](api.ja.md) · [バックエンド](backend.ja.md) |
| 実行の流れを追う | [エンジン](engine.ja.md) · [スケジューラ](scheduler.ja.md) · [実行処理](executor.ja.md) |
| データの所在を確認する | [プロジェクト](project.ja.md) · [永続化](persistence.ja.md) · [ストレージ](storage.ja.md) |
| Agent を実行する | [Codex App Server 連携](codex/README.ja.md) |
| 運用・配布する | [セキュリティ](security.ja.md) · [テスト](testing.ja.md) · [ビルドとリリース](build-and-release.ja.md) |
