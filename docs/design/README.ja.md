# Amida の概念設計

Amida は、作業を Node、作業を進める条件を Edge として定義する。複数の作業を Graph にまとめ、別の作業の一部として再利用できる。

この概念設計のうち初期に実装する範囲は[アーキテクチャ設計](../architecture/README.ja.md)にまとめています。

## 例：変更をテストしてレビューする

```mermaid
flowchart LR
    start[実装] --> test[テスト]
    test -->|失敗| fix[修正]
    fix -->|成功・復旧| test
    test -->|成功| review[コードレビュー]
    test -->|成功| docs[文書の確認]
    review --> report[結果の集約]
    docs --> report
```

1. テストが失敗したら修正し、同じ失敗に対するテストをやり直す。成功したら、その失敗を復旧済みにする。
2. テスト成功時は 2 本の Edge が条件を満たす。レビューと文書の確認は、それぞれ独立した作業領域で進む。
3. 「結果の集約」は「テスト」を分岐元に指定し、両方の到達を待つ。分岐前の作業領域で、各 Node の出力を参照して報告をまとめる。

## 設計の読み方

| 知りたいこと | 参照先 |
| --- | --- |
| 作業の定義と実行記録の違い | [概念モデル](concepts.ja.md) |
| 実行の入口と設定 | [Workflow](workflow.ja.md) |
| 処理のまとまりと再利用 | [Graph](graph.ja.md) |
| 処理を誰が実行するか | [Node と Action](node.ja.md) |
| 次の処理をどう選ぶか | [Edge](edge.ja.md) |
| 並列処理の待ち合わせと終了条件 | [実行制御](execution.ja.md) |
| データの受け渡しと検証 | [入出力](data.ja.md) |
| 作業中の変更の扱い | [Workspace](workspace.ja.md) |
| 成果物の保存と追跡 | [Artifact](artifact.ja.md) |
| 失敗、再試行、復旧、期限 | [エラー処理](error-handling.ja.md) |

この文書は設計上の振る舞いを定める。実装言語、永続化方式、実行基盤、定義ファイルの厳密な構文は後続の設計で扱う。
