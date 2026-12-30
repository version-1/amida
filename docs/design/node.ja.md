# Node と Action

1 つの Node に 1 つの Action を指定する。複数の処理をひとまとめにする場合は、[Graph](graph.ja.md) を呼び出す。

Node は同じ定義、入力、実行状態、試行結果に対して同じ規則で次の処理を決める。Agent の生成内容や人間の応答など、Action の結果自体は毎回異なり得る。

## Action の種類

| 種類 | 処理 |
| --- | --- |
| Agent | AI Agent に作業を依頼する |
| Graph | 子 Graph を実行し、出力と成否を受け取る |
| Command | コマンドやスクリプトを実行する |
| HTTP | API にリクエストを送る |
| Human | 人間に入力や承認を依頼して応答を待つ |

新しい処理は Action の種類を追加して拡張する。どの種類も入力を受け取り、出力または分類したエラーを返す。

## Node の実行

1. [合流条件](execution.ja.md)が成立したら入力を解決し、検証する。
2. Action を呼び出す。出力が返ったら検証し、不一致は `validation` エラーとして扱う。
3. 試行結果を記録する。失敗した場合は [Retry Policy](error-handling.ja.md) に従って再試行を判断する。再試行する場合は手順 2 に戻る。
4. Node Run の結果を確定し、[Edge](edge.ja.md) の遷移条件を評価する。

子 Graph の失敗は呼び出し元 Node の失敗になる。Human による明示的な却下は応答の取得に成功しているため、例えば `approved: false` を返す。承認の有無は Edge の条件で判定する。
