# 設定と認証

[English](configuration.md) · [日本語](configuration.ja.md) · [設計目次](../README.ja.md) · [Codex](README.ja.md)

モデルと推論強度は個別に解決する。初期は Action と Project のみで Codex の既定値を上書きできる。Daemon、Workflow、Graph の設定は延期する。

```text
Action > Project > Codex defaults
```

[`account/read` と `model/list`](https://learn.chatgpt.com/docs/app-server) で利用状態とモデルごとの推論強度を確認する。試行ごとに実効モデルと推論強度を記録する。利用できない指定や非互換の組み合わせは開始前に拒否し、別モデルに暗黙で切り替えない。

## 前の Turn の設定を引き継がないために

Codex はモデル、推論強度、作業ディレクトリの上書きを後続 Turn に引き継ぐことがある。上書き前に適用される既定値を把握し、毎回解決済みの `model`、`effort` と作業領域の `cwd` を渡す。必要な既定値を安全に確定できない場合は設定エラーを示す。出力スキーマは Turn ごとに指定する。

## 端末の Codex 設定

端末の利用者が設定した Codex の認証、グローバル設定、MCP、Skills を利用する。Amida は Sandbox、ネットワーク、承認設定を上書きしない。実効ポリシーは Codex が決定し、管理設定や信頼済みプロジェクトの設定も影響し得る。Codex の認証情報は Amida の DB に複製しない。
