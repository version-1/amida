# REST とイベント配信

[English](api.md) · [日本語](api.ja.md) · [設計目次](README.ja.md)

HTTP 契約を `api/openapi.yaml` に置く。oapi-codegen で Go の型とサーバーインターフェースを生成する。Orval で TypeScript クライアントと API 検証用の Zod スキーマを生成する。SSE のイベント内容も契約に定義し、ストリームの読み取り処理は分離する。

| 例 | 用途 |
| --- | --- |
| `GET /api/v1/workflows` | 選択した Instance の定義一覧 |
| `POST /api/v1/workflows/{id}/runs` | スナップショットから実行開始 |
| `GET /api/v1/runs/{id}` | 現在の状態とイベント位置の取得 |
| `POST /api/v1/runs/{id}/cancel` | キャンセル要求 |
| `GET /api/v1/runs/{id}/events` | 実行単位の SSE 配信 |

## 再接続時の欠落防止

状態とイベント位置を同じスナップショットから取得し、その位置より後を購読する。再接続時は `Last-Event-ID` を送る。追いつくまでの間に追加された分も含め、永続化したイベントを実行内の順序で読む。実行 ID とイベント ID で重複を除く。位置を復元できなければ状態と位置を再取得する。

例えばイベント 41 が二度届いても適用は一度だけとし、42 から続ける。大容量ログは別に取得する。承認の応答には認証済みの REST を使う。
