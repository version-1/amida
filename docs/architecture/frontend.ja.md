# ブラウザクライアント

[English](frontend.md) · [日本語](frontend.ja.md) · [設計目次](README.ja.md)

デーモンは Vite のビルド成果物を `/` で配信する。開発時は Vite が API と SSE をデーモンへ中継する。画面遷移には React Router を使う。

## Graph の編集

1. TanStack Query が保存済みの定義と版を取得する。Zustand が下書き、選択状態、編集履歴を管理し、React Flow がキャンバスを描画する。
2. Zod がフォームの状態を検証する。保存時は生成した API クライアントが下書きと編集元の版を送る。競合したら比較用にローカルの編集を残す。
3. 保存成功後に取得済みデータを更新する。SSE で実行画面を更新するときも未保存の編集内容を維持する。

`web/src` 配下の `app` に画面構成、`features` に機能、`hooks` に共通フック、`schemas` に UI 用スキーマ、`generated` に生成クライアントを置く。`components` の共通部品は CSS Modules で自作し、Storybook で各状態を示す。
