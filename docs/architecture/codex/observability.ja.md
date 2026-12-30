# 使用量と診断

[English](observability.md) · [日本語](observability.ja.md) · [設計目次](../README.ja.md) · [Codex](README.ja.md)

各試行に Workflow Run、Graph Run、Node Run、Thread、Turn、プロセス世代を対応付ける。時刻、実効モデル、推論強度、最終状態、エラー分類を記録する。大きなツール出力は機密情報を除き、状態イベントと分けて JSON Lines ログに保存する。

## 集計

[`thread/tokenUsage/updated`](https://learn.chatgpt.com/docs/app-server) を取得できた場合に使う。入力、出力、キャッシュ済み入力、推論の報告値を分けて保持する。Turn に帰属を確認できた分だけを計上し、取得不能な値は不明とする。

再試行も含め、試行ごとにトークン数を保存する。累積値の重複加算を避ける。料金情報の管理と費用推定は延期する。
