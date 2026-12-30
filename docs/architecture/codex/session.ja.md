# Session・Thread・Turn

[English](session.md) · [日本語](session.ja.md) · [設計目次](../README.ja.md) · [Codex](README.ja.md)

Session は Amida が Thread を引くためのキーである。Thread が Codex の会話履歴を保持する。Agent Action の 1 試行で 1 Turn を開始する。Thread ID と Turn ID を試行に対応付けて SQLite に保存する。同じ Thread の Turn は直列化し、別の Thread は並列実行できる。

| 指定 | Instance 内の基本キー |
| --- | --- |
| Session なし | Node Run ID |
| 名前付き、`graph`（既定） | Graph Run ID と名前 |

初期実装では名前付き Session の共有を同一 Graph Run 内に限る。再試行は Thread と作業領域を維持する。Graph 上の復旧は新しい Node Run で Session を再解決する。

## 並列分岐

並列作業では独立した Thread を使い、並行する経路で同じ名前付き Session を共有しない。処理結果は Node の出力や Artifact で渡す。合流後の直列処理では親の Session を再利用できる。

`workflow` スコープと自動 `thread/fork` は延期する。並列経路での Session 共有を導入する段階で、分岐時に履歴を分離し、合流時にはマージせず元の Thread に戻す。
