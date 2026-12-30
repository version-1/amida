# Session・Thread・Turn

[English](session.md) · [日本語](session.ja.md) · [設計目次](../README.ja.md) · [Codex](README.ja.md)

Session は Amida が Thread を引くためのキーである。Thread が Codex の会話履歴を保持する。Agent Action の 1 試行で 1 Turn を開始する。Thread ID と Turn ID を試行に対応付けて SQLite に保存する。同じ Thread の Turn は直列化し、別の Thread は並列実行できる。

| 指定 | Instance 内の基本キー |
| --- | --- |
| Session なし | Node Run ID |
| 名前付き、`graph`（既定） | Graph Run ID と名前 |
| 名前付き、`workflow` | Workflow Run ID と名前 |

現在の分岐経路を対応付けに含める。Workflow Run 間では共有しない。再試行は Thread と作業領域を維持する。Graph 上の復旧は新しい Node Run で Session を再解決する。

## 分岐例

分岐 F の時点で developer の Thread T が Turn 7 を終えているとする。分岐点を記録し、各経路で Turn 7 までを [`thread/fork`](https://learn.chatgpt.com/docs/app-server) で複製する。T1 を W1、T2 を W2 に対応付ける。親 Thread がなければ経路ごとに独立した Thread を開始する。

対応する合流で T と親の作業領域に戻る。Any では別経路が T2 を使い続けても T を進められる。会話履歴はマージせず、出力と Artifact で必要な結果を渡す。
