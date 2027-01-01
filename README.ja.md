# Amida

[English](README.md) · [日本語](README.ja.md)

Amida は、シェルコマンド、Codex による作業、人の判断を組み合わせて、ローカルで実行できるワークフローツールです。たとえば、テストに失敗したら修正に戻り、成功したらコードレビューと文書の確認を並行して進められます。

**開発中です。** `main` からリリース版を、`develop` から開発版をビルドしています。

[![作業のつながりを示すワークフロー編集画面のイメージ](docs/design/media/base.png)](docs/design/media/README.ja.md)

*画面イメージ · [画面ギャラリーと操作動画を見る](docs/design/media/README.ja.md)*

## 主な機能

- ブラウザーでワークフローを編集し、定義を YAML で保存できます。
- 結果に応じた分岐、失敗した作業の再試行、並行して進めた作業の待ち合わせを設定できます。
- CLI から実行状況を確認し、承認依頼への回答や成果物のダウンロードができます。

## インストール

以下のいずれかの方法で `~/.local/bin` に `amida` をインストールします。バイナリにはブラウザー用の UI が含まれます。Agent Action を使う場合に限り、別途 Codex CLI が必要です。

### Amida v0.1.0 をインストールする

[GitHub Releases](https://github.com/version-1/amida/releases/tag/v0.1.0) から、OS と CPU に合うファイルをダウンロードします。以下の例では、空のディレクトリでアーカイブとチェックサムを取得し、検証してからインストールします。

```sh
(
  set -e
  case "$(uname -s)-$(uname -m)" in
    Darwin-arm64) platform=darwin-arm64 ;;
    Darwin-x86_64) platform=darwin-amd64 ;;
    Linux-aarch64) platform=linux-arm64 ;;
    Linux-x86_64) platform=linux-amd64 ;;
    *) echo "Unsupported platform" >&2; exit 1 ;;
  esac
  url=https://github.com/version-1/amida/releases/download/v0.1.0
  archive="amida-v0.1.0-$platform.tar.gz"
  curl -fLO "$url/$archive"
  curl -fLO "$url/SHA256SUMS"
  if command -v sha256sum >/dev/null; then
    grep -F "  $archive" SHA256SUMS | sha256sum -c -
  else
    grep -F "  $archive" SHA256SUMS | shasum -a 256 -c -
  fi
  tar -xzf "$archive" amida
  mkdir -p "$HOME/.local/bin"
  install -m 755 ./amida "$HOME/.local/bin/amida"
)
```

### develop ブランチからビルドする

Git と Make を用意します。macOS では `xcode-select --install` でインストールできます。Go、Bun、Node.js はクローンしたディレクトリの `.tool-versions` に記載されたバージョンを使ってください。

GitHub に `develop` がある場合は、次の手順で取得します。未公開でもローカルに `develop` がある場合は、そのクローンで `git switch develop` を実行し、`make build` から始めてください。

```sh
git clone --branch develop https://github.com/version-1/amida.git
cd amida
make build
mkdir -p "$HOME/.local/bin"
install -m 755 ./bin/amida "$HOME/.local/bin/amida"
```

## クイックスタート

`~/.local/bin` にパスが通っていない場合は、以下で使う各ターミナルで `export PATH="$HOME/.local/bin:$PATH"` を実行してください。

**ターミナル 1** で空のディレクトリを作り、プロジェクト管理画面を起動します。

```sh
mkdir "$HOME/amida-demo" && cd "$HOME/amida-demo" &&
amida --manage-projects
```

**ターミナル 2** でデモ専用のプロジェクト定義を作成し、登録します。以下の固定 UUID はこの例でのみ使います。

```sh
cd "$HOME/amida-demo" &&
mkdir .amida &&
printf '%s\n' 'id: 01952754-03ad-772d-9dd7-41337c36f397' > .amida/project.yaml
amida project register "$(pwd -P)"
amida project list
```

一覧から `amida-demo` の `instanceId` をコピーします。次の例で使います。

## 最初のワークフローを実行する

`/bin/echo` が出力した JSON から、メッセージを取り出して実行結果にする例です。Codex のアカウントや外部サービスは不要です。

**ターミナル 1** で Ctrl+C を押してプロジェクト管理画面を停止します。デモ用ディレクトリで次のコマンドを実行し、このプロジェクト用に Amida を起動します。

```sh
amida --instance "$(pwd -P)"
```

**ターミナル 2** でワークフローを保存します。

```sh
cd "$HOME/amida-demo"
mkdir -p .amida/workflows/hello
cat > .amida/workflows/hello/run.yaml <<'YAML'
name: hello
root:
  input: {type: object}
  output: {type: object}
  publish:
    result: ${nodes.greet.output.result}
  start: greet
  nodes:
    - id: greet
      action:
        type: command
        command: /bin/echo
        args: ['{"result":"Hello, Amida!"}']
YAML
```

プロジェクトを信頼すると、ワークフローがこのマシンでコマンドを実行できるようになります。ファイルの内容を確認し、今回作成したデモ用プロジェクトだけを信頼してください。起動時の `--instance` にはディレクトリのパスを、CLI の各操作には `project list` の `instanceId` を指定します。以下の `<...>` は山括弧ごと実際の値に置き換えます。

```sh
INSTANCE_ID='<instanceId>'
amida project trust --instance "$INSTANCE_ID"
amida workflow list --instance "$INSTANCE_ID"
```

ワークフロー一覧の `workflowId` と `version` を指定して実行します。

```sh
amida run start '<workflowId>' '<version>' --instance "$INSTANCE_ID"
```

返された `runId` で結果を確認します。

```sh
amida run status '<runId>' --instance "$INSTANCE_ID"
```

`status` が `succeeded` になり、`output.result` に `Hello, Amida!` が表示されたら成功です。終了するにはターミナル 1 で Ctrl+C を押します。

## 設定とトラブルシューティング

- **ポート 8080 が使用中の場合**は、起動時に `--port 0` を追加します。表示された URL のポート番号を CLI にも指定します。たとえば 9000 なら `amida project list --port 9000` です。
- **プロジェクトが見つからない場合**は、プロジェクト管理モードで `amida project list` を確認します。登録情報は `~/.amida` に、ワークフローはプロジェクト内の `.amida/workflows/` に保存されます。
- **コマンドの詳細**は `amida --help` や `amida run --help` で確認できます。

## ドキュメント

- [ワークフローの概念とテスト・レビューの例](docs/design/README.ja.md)
- [アーキテクチャ、ローカル実行、データの保存](docs/architecture/README.ja.md)
- [Codex App Server との連携](docs/architecture/codex/README.ja.md)

## 開発・コントリビュート

不具合報告や機能提案は [Issues](https://github.com/version-1/amida/issues) にお寄せください。不具合の報告には、OS、ビルドまたはコミット、再現手順、期待した結果と実際の結果を添えてください。

作業ブランチは `develop` から作成し、PR の送り先も `develop` にします。リポジトリ直下で `make test` を実行してください。

<details>
<summary>開発サーバー、コード生成、CI の検証手順</summary>

開発時は別のターミナルで `make dev` を実行します。Vite は SSE を含む `/api/` をデーモンに転送します。
ポートを変更した場合は `AMIDA_DAEMON_URL=http://127.0.0.1:9000 make dev` のように指定します。

`make test` は実バイナリの再起動を含む Go テストと Vitest を実行します。
個別に実行するには `make test-go` と `make test-web` を使います。

### HTTP 契約

REST と SSE の変更は [OpenAPI](api/openapi.yaml) に反映し、`make generate-api` で Go サーバー型、TypeScript クライアント、Zod スキーマを再生成します。
SSE は [専用のリーダー](web/src/api/events.ts) が各フレームの JSON を検証します。
`make check-api` で作業ツリーと一時ディレクトリに再生成したファイルを比較し、`make test` で Go と TypeScript の両方から [共通のテストデータ](api/fixtures) を検証します。

### クリーンな環境で検証する

上記のビルドツールを用意し、リポジトリ直下で `make verify` を実行します。初回は依存関係をダウンロードします。
Codex アダプターがある場合はスキーマ生成用に `npm install -g @openai/codex@0.180.0` も実行します。ログインは不要です。
PR と `develop`・`main` への push でも同じ検査を実行します。

- `make check-generated` は API と、導入済みの sqlc・Codex の生成物を比較します。差分があれば失敗します。`make generate` で再生成し、差分を確認して不要なファイルを削除し、入力と生成物を一緒にコミットします。
- `make verify` はさらに Biome、TypeScript、golangci-lint、Go テスト、Vitest を実行します。Vite でビルドした UI を Go に埋め込みます。
- `make smoke` はビルド後にバイナリの再起動テストだけを実行します。実行ファイルだけをコピーし、空のホームと検索パスで起動します。HTML、JS、CSS、ヘルスチェックを確認し、同じポートで再起動します。

非 Agent のシナリオは `AMIDA_BINARY` を使う Go テストとして追加すると `make test-go` で実行されます。
`web/playwright.config.*` を追加すると、`make verify` が Chromium を導入し、同じバイナリのパスを渡して `test:e2e` スクリプトを実行します。

</details>

## ライセンス

このリポジトリでは、ライセンスはまだ明示されていません。
