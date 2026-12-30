# 技術選定

[English](technology-stack.md) · [日本語](technology-stack.ja.md) · [設計目次](README.ja.md)

| 責務 | 採用技術 |
| --- | --- |
| デーモン、CLI、HTTP、静的ファイル | Go、Cobra、chi、`embed` |
| API 契約とコード生成 | OpenAPI、oapi-codegen、Orval |
| データベース | SQLite（WAL）、modernc.org/sqlite、sqlc、goose |
| 識別子と診断 | UUID v7、slog、JSON Lines |
| ブラウザ | TypeScript、React、Vite、React Router、React Flow |
| UI と状態 | 自作コンポーネント、CSS Modules、TanStack Query、Zustand、Zod |
| 開発ツール | Bun、Makefile、GitHub Actions、Storybook |

## 正本と生成物

クライアント向け HTTP 契約は OpenAPI、ワークフロー定義と入出力は JSON Schema、ブラウザ固有の検証は Zod で管理する。SQL のアクセスコードはクエリとマイグレーションから生成する。[Codex プロトコル](codex/protocol.ja.md)は対象の Codex リリースから独立して生成する。
