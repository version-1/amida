# Project と定義ファイル

[English](project.md) · [日本語](project.ja.md) · [設計目次](README.ja.md)

1 ディレクトリを 1 つの Project Instance として登録する。Git は任意とする。共通の Project UUID を `.amida/project.yaml` に保存する。登録時にローカルの Instance UUID を発行し、SQLite でパスに対応付ける。別の Worktree では Project ID を共有し、履歴、作業領域、ローカル設定を分離できる。

```text
.amida/
  project.yaml
  workflows/development.yaml
  graphs/review/
    draft/graph.yaml
    1.0.0/
      graph.yaml
      prompts/review.md
      schemas/result.json
      manifest.json
```

## 編集と公開

YAML・JSON ファイルを正本とする。UI はデーモン経由で保存する。編集元のハッシュを照合してからファイルを原子的に置き換える。外部編集はファイル監視で検出し、定義のキャッシュを無効化する。

下書きを検証し、新しいセマンティックバージョンのディレクトリに公開する。マニフェスト自身を除く全構成ファイルの SHA-256 を記録する。上書きを禁止し、実行前に欠落、変更、未登録の追加があれば拒否する。マニフェストも書き換えられる場合、作者の真正性は保証できない。

## 実行開始時の解決

Shared Graph は既定で版を固定する。`latest` は公開済みの最新安定版を指す。入れ子でも Draft の明示的な参照は開発モードに限る。バイナリのビルド種別とは別に実行モードを記録する。解決済みの定義、プロンプト、スキーマは実行開始時に固定し、再開時にも使う。
