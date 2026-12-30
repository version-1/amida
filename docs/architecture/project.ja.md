# Project と定義ファイル

[English](project.md) · [日本語](project.ja.md) · [設計目次](README.ja.md)

1 ディレクトリを 1 つの Project Instance として登録する。Git は任意とする。共通の Project UUID を `.amida/project.yaml` に保存する。登録時にローカルの Instance UUID を発行し、SQLite でパスに対応付ける。別の Worktree では Project ID を共有し、履歴、作業領域、ローカル設定を分離できる。

```text
.amida/
  project.yaml
  workflows/development.yaml
  graphs/review/
    graph.yaml
    prompts/review.md
    schemas/result.json
```

## 読み込み・編集・実行

YAML と JSON ファイルを正本とする。定義を開くときと実行開始時にファイルを直接読む。定義キャッシュやファイル監視は設けない。保存時は編集元のハッシュを照合して外部変更を検出し、ファイルを原子的に置き換える。

Shared Graph はファイルパスで参照する。実行開始時に入れ子の定義、プロンプト、スキーマを解決し、内容を実行スナップショットに保存する。ファイルが変わっても中断からの再開時は同じスナップショットを使う。

## 将来の公開機能

Draft、Publish、セマンティックバージョン別のディレクトリ、版の固定、`latest` はまとめて延期する。導入時には Draft の実行を開発モードに限定し、公開ファイルを SHA-256 マニフェストで検証する。編集時の競合検知は公開機能に依存しない。
