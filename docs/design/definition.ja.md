# Workflow 定義の構文と実行規則

[English](definition.md) · [Workflow](workflow.ja.md) · [JSON Schema](../../schemas/workflow.schema.json)

YAML 1.2 または JSON の単一文書を、同じ JSON 値として検査する。キーは文字列に限り、重複キーは変換前に拒否する。構造は Draft 2020-12、名前の解決は読み込み時、結果の個数と値は実行時に検査する。

## 定義の読み方

[レビューの YAML](../../schemas/test/review.yaml) は全 Action と合流を、[ループの JSON](../../schemas/test/loop.json) は複数結果の選択を示す。外部ファイルやサービスは例示用である。

- Workflow は `name` と 1 個の `root` を持つ。`max_parallel` は同時実行枠の上限である。
- Graph は `start` に開始 Node の ID を 1 個指定し、`nodes` に Node を列挙する。`edges` の省略は空配列と同じ。ID は Graph 内で一意とし、開始点、Edge の両端、`join.fork`、結果参照は同じ Graph 内で解決する。未知の ID は拒否する。
- Graph の `input` と `output` は JSON Schema である。`publish` を解決したオブジェクトを出力として検査する。公開項目がなければ `publish: {}` とする。
- Node の `input` は値の割り当てで、省略時は空オブジェクト。`input_schema` は解決後の入力、`output` は各試行の出力を検査する。子には解決済み入力だけを渡す。

| action.type | 設定 |
| --- | --- |
| `agent` | `prompt` と `prompt_file` の一方、Node の `output` が必須。[Agent 契約](../architecture/codex/agent-action.ja.md)に従う |
| `command` | `command` を実行し、`args` の各要素を独立した引数として渡す |
| `http` | `method` と絶対 HTTP(S) URL の `url` を指定する |
| `human` | `prompt` への承認・却下を待つ。`input` を指定すると[テキスト回答](node.ja.md#human-の応答)を待つ |
| `graph` | `inline` に Graph を埋め込むか、`shared` で参照する。Workspace は既定で継承する |

`shared: {path: graphs/review/graph.yaml, version: v1}` のパスは Project の `.amida/` 起点とし、解決後もその配下に限る。ファイルは `$defs.graph` に適合する。版は必須で、`v1` などの固定版が見つからなければ開始しない。`latest` を明示した場合だけ開始時の最新版を選ぶ。入れ子も含めて内容を固定し、周回・再開時に再解決しない。プロンプトと外部スキーマの相対パスは定義ファイル起点とする。

## 値と複数結果

Node の `input` と Graph の `publish` は項目ごとに次の値を指定する。文字列の一部は展開しない。

| 値 | 意味 |
| --- | --- |
| `{literal: 42}` | 任意の JSON 値をそのまま使う |
| `{artifact_id: doc-1}` | 不変の Artifact 参照。実体のパスは含めない |
| `{secret: REVIEW_TOKEN}` | Node 入力専用。実行時に解決し、値を定義・履歴・ログに残さない |
| `${input.topic}` | 現在の Graph の入力。`${input}` で全体を得る |
| `${nodes.write.artifacts.report}` | Node が登録した名前付き参照。`path` は単一ファイル、`from` は出力のパス配列を参照し、登録順の参照配列を返す |
| `${nodes.ask.output.approved}` | 確定済みの成功結果がちょうど 1 件なら、その出力の項目を得る |

同じ Graph Run 内で解決時点までに成功した Node Run を、永続化した完了イベント順に並べる。並列でもこの順で決める。Retry の途中結果は含めない。Edge の評価前に遷移元の結果も確定する。

- 2 件以上で選択子を省くと `ambiguous`。Node ID の直後に `[1]`（先頭から 1 始まり）、`[latest]`（末尾）、`[all]`（各結果に残りのパスを適用した配列）を付ける。Artifact にも同じ規則を使う。
- 0 件、範囲外、項目の欠落は `unavailable`。`null` は存在する値である。参照は実行を待たせない。Any で未到達の結果にも同じ規則を適用する。
- 例として承認結果が順に false、true なら、`${nodes.ask[all].output.approved}` は `[false, true]`、`[latest]` で選ぶと true となる。

## 遷移と合流

[Retry](error-handling.ja.md) が終わってから、次の表で候補を選ぶ。明示した `success` は Continue より優先する。Continue は失敗記録も必須判定も変えない。

| 確定結果と on_failure | 省略 | success | failure | always |
| --- | --- | --- | --- | --- |
| 成功 | ○ | ○ | × | ○ |
| 失敗・stop_branch（既定） | × | × | ○ | ○ |
| 失敗・continue | ○ | × | ○ | ○ |
| 失敗・fail_fast | × | × | × | × |

候補だけで `condition` を評価する。例えば `{ref: '${nodes.approve.output.approved}', op: eq, value: true}` は真偽値の true に一致し、文字列の "true" には一致しない。`eq` は型変換なしの JSON スカラー比較、`ne` はその否定。省略は真。全候補を判定して真の Edge すべてへ進む。順序による優先はない。参照エラーや非スカラーの比較は検証失敗とし、条件判定エラー時は遷移せず Graph を失敗させる。

`join.fork` が指す分岐の実行ごとに、開始した経路だけを数える。`all`（既定）は全到達で 1 回、`any` は初回だけ、`each` は到達ごとに実行する。`remaining` は Any 専用で、既定の `continue` は残りを継続し、`cancel` は中断を要求する。[合流と終了](execution.ja.md)および[復旧](edge.ja.md)も参照。

## 上限と検証

`timeout_ms` は Workflow、Graph、Node、Action の各開始からの正のミリ秒数で、最も早い期限を適用する。Node は待機と再試行を含み、Action は試行単位。人間だけを待つ時間は `include_human_wait: true` のときだけ計上する。Human の `wait_timeout_ms` は独立して進み、超過は `wait_timeout`。Graph の `max_node_runs` を超える開始は Graph の失敗とし、再試行は加算しない。

`retry` 省略時は 1 回だけ試行する。`max_attempts` は初回を含む。対象エラーの既定は timeout、transient、rate_limit。第 n 回失敗後の待機は `interval_ms × multiplier^(n−1)` ミリ秒（既定は 0 と 1）。試行枠と期限が残る場合だけ再試行する。

リポジトリ直下で Node.js 20 を使って次を実行する。テストはスキーマをコンパイルし、適合例と不正例を検査する。実行規則は保存済み結果を模した値で検証する。

```sh
npm ci --prefix schemas
npm test --prefix schemas
```
