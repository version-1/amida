# 概念モデル

Workflow は作業全体の定義、Graph は作業の構造を表す。同じ定義を何度実行しても、実行記録はそれぞれ独立する。

## 定義と実行の対応

| 定義 | 実行時の概念 | 役割 |
| --- | --- | --- |
| [Workflow](workflow.ja.md) | Workflow Run | 1 つのルート Graph を起点に作業全体を管理する |
| [Graph](graph.ja.md) | Graph Run | 開始 Node、Node 群、Edge 群、入出力をひとまとめにする |
| [Node](node.ja.md) | Node Run | 入力を解決し、1 つの Action の実行を制御する |
| Action | Action Attempt | 実際の処理を 1 回試みる |
| [Edge](edge.ja.md) | Edge Transition | ある Node の実行結果に基づいて次の Node への遷移を記録する |

例えばテスト用 Node が通信障害で 1 回再試行し、その後、修正作業を経てもう一度呼ばれたとする。最初の Node Run には 2 回の Action Attempt がある。修正後の呼び出しは別の Node Run になる。

Graph を実行する Action は子の Graph Run を開始する。親は子の入出力と成否を扱い、子の内部構造には依存しない。

## 作業中のデータと成果物

[Workspace](workspace.ja.md) は実行中に変更できる作業領域を表す。[Artifact](artifact.ja.md) は内容を固定した成果物を表す。実行記録には、どの処理がどの Artifact を使い、何を生成したかを残す。
