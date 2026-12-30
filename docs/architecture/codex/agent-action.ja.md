# Agent Action の契約

[English](agent-action.md) · [日本語](agent-action.ja.md) · [設計目次](../README.ja.md) · [Codex](README.ja.md)

次の Node はレポートと可変数のファイルを返す例である。出力スキーマでは相対パスの配列 `files` を必須にする。

```yaml
id: implement
input:
  specification: ${nodes.design.output}
action:
  type: agent
  session:
    name: developer
    scope: graph
  reasoning_effort: medium
  prompt_file: ./prompts/implement.md
output:
  $ref: ./schemas/implementation.json
artifacts:
  - name: report
    path: output/report.md
  - name: generated_files
    from: ${output.files}
```

## Turn の準備

1. `prompt` と `prompt_file` のどちらか一方を必須とする。Markdown と外部スキーマは定義ファイルからの相対パスで解決し、実行開始時に固定する。
2. 入力 Artifact のコピーを作業領域に置く。Agent に渡す参照は相対パスだけに置き換える。実体は添付も展開もしない。テンプレートを使わず、解決した Input を JSON として指示文に添える。
3. Node にインラインまたは外部参照の出力スキーマを必須とする。実行前に解決し、互換性を検証する。再試行を含む毎回の `turn/start` で [`outputSchema`](https://learn.chatgpt.com/docs/app-server) を渡す。文章も構造化したフィールドに収める。

## 結果の確定

Turn の最終状態を確認する。結果を公開する前に最終 JSON を Amida 側でも検証し、不一致は `validation` とする。宣言したパスも出力から取得したパスも存在と作業領域内への収まりを確認する。指定されたファイルだけを Amida が不変の Artifact として登録し、後続 Node に参照を渡す。
