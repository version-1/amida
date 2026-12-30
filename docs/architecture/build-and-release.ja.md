# ビルドとリリース

[English](build-and-release.md) · [日本語](build-and-release.ja.md) · [設計目次](README.ja.md)

Makefile をローカル開発と GitHub Actions の共通の入口とする。生成ツールの版と依存関係を固定し、再生成できるようにする。

1. API、SQL、Codex のコードを再生成し、差分を確認する。
2. golangci-lint、Biome、型検査、[テスト](testing.ja.md)を実行する。
3. Go のコンパイル前に Bun と Vite で UI をビルドする。静的ファイルを CLI とデーモン共通のバイナリに同梱する。
4. 新しいデータディレクトリで起動し、Codex がなくても UI と Agent 以外の処理を利用できることを確認する。

開発ビルドは `develop` から作成する。検証済みの変更を `main` に反映してリリースビルドを作成する。利用者にフロントエンドの開発環境は不要だが、Agent Action には対応する Codex CLI の別途インストールが必要となる。
