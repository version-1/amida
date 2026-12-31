# Amida

このプロジェクトでは、Graph Engineering をもとにワークフローを構築できるツール「Amida」を開発しています。
ソフトウェア開発、動画編集、記事作成などでの利用を想定しています。

[概念設計](docs/design/README.ja.md)では、ワークフローの構成と実行の流れを、テストとレビューの例で説明します。

[アーキテクチャ設計](docs/architecture/README.ja.md)では、ローカルのデーモンがワークフローを実行し、結果を保存して Codex App Server と連携する仕組みを説明します。

[デザインシステム](DESIGN.ja.md)に画面一覧を、[画面ギャラリー](docs/design/media/README.ja.md)に操作動画と画面例を掲載しています。

## バイナリで起動する

GitHub Actions の **Verify Amida** が成功した実行から Linux x86-64 用の成果物をダウンロードし、展開します。
開発版は `develop` の `amida-development-linux-amd64`、リリース版は `main` の `amida-release-linux-amd64` です。
`chmod +x amida` の後に `./amida --port 0` を実行し、表示された URL を開きます。Ctrl+C で停止します。
UI はバイナリに含まれるため、利用時に Bun や Node.js は不要です。Agent Action に限り、対応する Codex CLI が必要です。
CI は成果物を GitHub Actions に保存します。リリースの公開は行いません。

## ソースからビルドする

Make と [.tool-versions](.tool-versions) の Go、Bun、Node.js を用意します。
`make build` で UI を埋め込み、`./bin/amida` を起動して表示された URL を開きます。
既定は `http://127.0.0.1:8080` です。`--port 0` で空きポートを選べます。
初期画面にはバイナリだけでアクセスできます。Ctrl+C で停止します。

開発時は別のターミナルで `make dev` を実行します。Vite は SSE を含む `/api/` をデーモンに転送します。
ポートを変更した場合は `AMIDA_DAEMON_URL=http://127.0.0.1:9000 make dev` のように指定します。

`make test` は実バイナリの再起動を含む Go テストと Vitest を実行します。
個別に実行するには `make test-go` と `make test-web` を使います。

## HTTP 契約

REST と SSE の変更は [OpenAPI](api/openapi.yaml) に反映し、`make generate-api` で Go サーバー型、TypeScript クライアント、Zod スキーマを再生成します。
SSE は [専用のリーダー](web/src/api/events.ts) が各フレームの JSON を検証します。
`make check-api` で作業ツリーと一時ディレクトリに再生成したファイルを比較し、`make test` で Go と TypeScript の両方から [共通のテストデータ](api/fixtures) を検証します。

## クリーンな環境で検証する

上記のビルドツールを用意し、リポジトリ直下で `make verify` を実行します。初回は依存関係をダウンロードします。
Codex アダプターがある場合はスキーマ生成用に `npm install -g @openai/codex@0.180.0` も実行します。ログインは不要です。
PR と `develop`・`main` への push でも同じ検査を実行します。

- `make check-generated` は API と、導入済みの sqlc・Codex の生成物を比較します。差分があれば失敗します。`make generate` で再生成し、差分を確認して不要なファイルを削除し、入力と生成物を一緒にコミットします。
- `make verify` はさらに Biome、TypeScript、golangci-lint、Go テスト、Vitest を実行します。Vite でビルドした UI を Go に埋め込みます。
- `make smoke` はビルド後にバイナリの再起動テストだけを実行します。実行ファイルだけをコピーし、空のホームと検索パスで起動します。HTML、JS、CSS、ヘルスチェックを確認し、同じポートで再起動します。

非 Agent のシナリオは `AMIDA_BINARY` を使う Go テストとして追加すると `make test-go` で実行されます。
`web/playwright.config.*` を追加すると、`make verify` が Chromium を導入し、同じバイナリのパスを渡して `test:e2e` スクリプトを実行します。
