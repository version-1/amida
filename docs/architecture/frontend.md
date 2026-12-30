# Browser client

[English](frontend.md) · [日本語](frontend.ja.md) · [Architecture](README.md)

The daemon serves the Vite build at `/`. During development, Vite proxies API requests and SSE to the daemon. React Router handles browser navigation.

## Editing a graph

1. TanStack Query loads the saved definition and its revision. Zustand holds the draft, selection and undo/redo history. React Flow renders the canvas.
2. Zod validates form state. On save, the generated API client sends the draft and original revision. A conflict keeps local edits intact for comparison.
3. Update the saved query after success. SSE updates run views without replacing unsaved edits.

Under `web/src`, keep composition in `app`, use cases in `features`, shared hooks in `hooks`, UI schemas in `schemas` and generated clients in `generated`. Build reusable `components` with CSS Modules and document their states in Storybook.
