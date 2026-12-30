# ファイルと成果物

[English](storage.md) · [日本語](storage.ja.md) · [設計目次](README.ja.md)

利用者のデータは `~/.amida/` に置き、各プロジェクトで版管理する定義と分ける。

| パス | 内容 |
| --- | --- |
| `config.yaml`、`amida.db` | デーモン設定と[永続状態](persistence.ja.md) |
| `workspaces/` | Instance と実行ごとに分けた変更可能なファイル |
| `artifacts/<instance-id>/<artifact-id>/` | Artifact ID ごとに保存する不変のファイル |
| `logs/`、`run/` | JSON Lines ログと一時的なプロセス管理ファイル |

## 分離と登録

実行ごとに作業領域を作り、子 Graph は独立指定がなければ継承する。複数の Edge が成立したら、実行枠が 1 つでも各経路の開始前に親ディレクトリを経路ごとにコピーする。成立が 1 本なら同じ領域を使う。All 合流時はファイルをマージせず親に戻る。

ファイルを検証し、新しい Artifact ID を発行する。実体を保存してから参照と生成履歴を確定する。既存 ID の内容は上書きしない。書き込み中断後は未参照ファイルを照合する。
