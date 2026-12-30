# Codex App Server 連携

[English](README.md) · [日本語](README.ja.md) · [設計目次](../README.ja.md)

デーモンごとに `codex app-server` の子プロセスを 1 つ共有する。エンジンは Agent を Action として扱い、通信仕様は Codex アダプター内に閉じる。Codex 自体の動作は[公式ガイド](https://learn.chatgpt.com/docs/app-server)を参照。以下の管理方法、対応付け、復旧手順は Amida の設計方針である。

```mermaid
sequenceDiagram
    participant E as Executor
    participant A as Agent Action
    participant M as Codex Manager
    participant C as App Server
    E->>A: Input + Workspace + Attempt ID
    A->>M: Resolve session and settings
    M->>C: thread/start, resume or fork
    M->>C: turn/start
    opt Approval
        C->>M: Server request
        M->>E: waiting_approval
        E->>M: User decision
        M->>C: Response
    end
    C->>M: turn/completed
    M->>A: Status and final output
    A->>E: Validated result or error
```

## 連携の境界

- [ライフサイクル](lifecycle.ja.md)と[通信](protocol.ja.md)で起動、振り分け、停止を扱う。
- [Session](session.ja.md)、[Agent Action](agent-action.ja.md)、[設定](configuration.ja.md)で試行ごとの動作を定める。
- [承認](approval.ja.md)、[復旧](recovery.ja.md)、[観測と使用量](observability.ja.md)で実行中と終了後の運用を扱う。

`internal/action/agent` は入力、出力、Action の設定を扱う。`internal/infrastructure/codex` は管理処理、プロセス、クライアント、通信、生成型、Session、Thread、Turn、イベント、承認、復旧、使用量を扱う。
