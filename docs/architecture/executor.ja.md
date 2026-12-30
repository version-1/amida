# Action の実行

[English](executor.md) · [日本語](executor.ja.md) · [設計目次](README.ja.md)

`internal/action` でローカルの組み込み Action の種類に応じて Go の switch で静的に振り分ける。未対応の種類は検証時に拒否する。各実装は解決済み入力、作業領域、試行 ID、キャンセル用 context を受け取り、出力または分類済みの失敗を返す。

| Action | 処理の境界 |
| --- | --- |
| Agent | [Codex アダプター](codex/agent-action.ja.md)が Turn を開始 |
| Graph | 子の実行を開始し、待機中は実行枠を解放する |
| Command | 引数を明示してローカルプロセスを起動 |
| HTTP | 中断可能なリクエストを送り応答を分類 |
| Human | 依頼を保存し、応答または `wait_timeout` を待つ |

呼び出し前に入力を検証する。各試行の出力検証後に再試行を判定する。既定では再試行しない。有効時はタイムアウト、一時障害、レート制限を標準対象とする。全試行の履歴を残し、Node の結果が確定するまで遷移しない。
