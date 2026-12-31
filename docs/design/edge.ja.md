# Edge

Edge は Node 間の実行順序を制御する。データの取得元は受け取り側の [Node の入力](data.ja.md)で指定する。

## 遷移の判定

遷移元を `from`、遷移先を `to` で指定する。Node の結果が確定したら、まず `trigger`、次に任意の `condition` を評価する。

| trigger | 対象 |
| --- | --- |
| [省略](definition.ja.md) | 成功、または Continue での失敗 |
| `success` | 成功 |
| `failure` | 失敗 |
| `always` | 成功と失敗の両方 |

条件式が省略された場合、トリガーが一致すれば遷移できる。条件式がある場合は真になることも必要となる。[失敗時の制御](error-handling.ja.md)を適用したうえで、該当するすべての Edge に遷移する。記述順による優先順位はない。

例えば承認後に公開するには、Human の成功に加えて「承認済み」という条件を付ける。却下時の差し戻しには逆の条件を付ける。どちらの場合も通知したければ、通知用の Edge には承認の条件を付けない。

## 復旧を伴う遷移

次の例は修正後の再テストを表す。記法は概念を示す例である。

```yaml
edges:
  - from: test
    to: fix
    trigger: failure
  - from: fix
    to: test
    recovery: true
```

失敗した実行の ID を修正経路に引き継ぐ。`recovery: true` で戻ったテストが成功したとき、その ID の失敗を復旧済みにする。修正の成功だけでは復旧は確定しない。
