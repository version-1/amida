# Amida

このプロジェクトでは、Graph Engineering をもとにワークフローを構築できるツール「Amida」を開発しています。
ソフトウェア開発、動画編集、記事作成などでの利用を想定しています。

[概念設計](docs/design/README.ja.md)では、ワークフローの構成と実行の流れを、テストとレビューの例で説明します。

[アーキテクチャ設計](docs/architecture/README.ja.md)では、ローカルのデーモンがワークフローを実行し、結果を保存して Codex App Server と連携する仕組みを説明します。

[デザインシステム](DESIGN.ja.md)に画面一覧を、[画面ギャラリー](docs/design/media/README.ja.md)に操作動画と画面例を掲載しています。

## ローカル起動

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
`make check-api` で生成物と Git インデックスの差分を確認し、`make test` で Go と TypeScript の両方から [共通のテストデータ](api/fixtures) を検証します。
