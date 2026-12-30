# 承認の仲介

[English](approval.md) · [日本語](approval.ja.md) · [設計目次](../README.ja.md) · [Codex](README.ja.md)

Agent の承認は [Codex 側からの要求](https://learn.chatgpt.com/docs/app-server)を受けたときだけ開始する。子プロセスの世代とサーバー要求 ID をキーにし、Project、実行、Node、Thread、Turn と対応付ける。

1. 機密情報を除いた要求を保存し、Node を `waiting_approval` にする。SSE で通知する。既定では通常の制限時間から待機を除き、独立した経路は継続する。
2. CLI と Web UI に対象操作と実行元を表示する。対象版の仕様がその要求で許可する選択肢だけを提示する。有効範囲は Codex に委ね、過去の回答を自動適用しない。
3. DB の条件付き更新で権限のある最初の有効な応答を採用する。一度だけ送信し、回答の記録と Codex 側の確認を区別する。重複や期限切れの応答は拒否する。
4. 解決または取り消しで承認画面を閉じる。`serverRequest/resolved` だけで操作成功とは判定しない。子プロセスの切断で保留中の要求を無効にし、[復旧手順](recovery.ja.md)へ進む。
