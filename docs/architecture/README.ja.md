# Amida のアーキテクチャ

[English](README.md) · [日本語](README.ja.md)

Amida は単一マシンでワークフローを実行する。Go 製のデーモンがブラウザに UI を配信し、CLI からの操作も受け付ける。クライアントを閉じても処理を続ける。Agent Action はデーモンごとに 1 つの Codex App Server を共有する。

本書は設計方針を記録する。API の例は動作を説明するためのものとし、厳密なスキーマ、DB のテーブル、対応バージョンの範囲は詳細設計で定める。

## 目的別の読み方

| 目的 | 参照先 |
| --- | --- |
| 全体像を把握する | [構成](overview.ja.md) · [技術選定](technology-stack.ja.md) |
| 操作の流れを追う | [フロントエンド](frontend.ja.md) · [API](api.ja.md) · [バックエンド](backend.ja.md) |
| 実行の流れを追う | [エンジン](engine.ja.md) · [スケジューラ](scheduler.ja.md) · [実行処理](executor.ja.md) |
| データの所在を確認する | [プロジェクト](project.ja.md) · [永続化](persistence.ja.md) · [ストレージ](storage.ja.md) |
| Agent を実行する | [Codex App Server 連携](codex/README.ja.md) |
| 運用・配布する | [セキュリティ](security.ja.md) · [テスト](testing.ja.md) · [ビルドとリリース](build-and-release.ja.md) |
