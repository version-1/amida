# Amida デザインシステム

[English](DESIGN.md) · [日本語](DESIGN.ja.md) · [Architecture](docs/architecture/README.ja.md) · [画面ギャラリー](docs/design/media/README.ja.md)

Amida は PC ブラウザでグラフを編集・実行するための作業環境です。定義、実行状況、成果物を行き来しても、キャンバスの作業位置を保ちます。画像と動画は架空のプロジェクト「Orbit」を使ったデザインモックです。

**[25 秒の操作動画を見る](docs/design/media/walkthrough.mp4)** · 1440 × 900、音声なし

![Release check](docs/design/media/agent.png)

## リリース前チェックの操作例

| 時刻 | 画面の変化 | 静止画 |
| --- | --- | --- |
| 00:00 | Review changes を選択すると右の設定欄が切り替わります。 | [全体図](docs/design/media/base.png) |
| 00:04 | 推論強度を Medium から High に変更して保存します。 | [設定メニュー](docs/design/media/menu.png) |
| 00:08 | Run workflow を押し、保存した定義を確認します。 | [実行確認](docs/design/media/config.png) |
| 00:10 | 別タブで Run #42 が開き、テストとレビューが並列に進みます。 | [実行状況](docs/design/media/run.png) |
| 00:13 | コマンドを確認し、今回の実行だけを許可します。 | [承認](docs/design/media/wait.png) |
| 00:19 | 両方の処理が終わり、Write report が完了します。 | [完了状態](docs/design/media/done.png) |
| 00:21 | 実行タブを残してレポートを開きます。 | [成果物](docs/design/media/artifact.png) |

## 作業領域

Linear の控えめな視覚表現、VS Code のペイン構成、Figma のキャンバス操作を参考にします。既定はダークテーマと英語 UI です。[ライトテーマ](docs/design/media/light.png)でも配置を維持します。

| 領域 | 1440 × 900 での初期値 | 操作 |
| --- | --- | --- |
| ヘッダー | 高さ 40 px | プロジェクト切り替え、検索、通知 |
| アクティビティバー・サイドバー | 幅 44 / 220 px | 機能を選び対象を開く |
| タブ・ツールバー | 高さ 36 / 54 px | 作業対象を切り替え、対象ごとの操作を表示 |
| キャンバス | 可変 | 移動、拡大縮小、Node の選択と接続 |
| インスペクター | 幅 300 px | 選択対象の編集、試行結果の参照 |
| 下部パネル | 高さ 184 px | ログ、出力、検証エラーを確認 |
| ステータスバー | 高さ 24 px | デーモンと Codex の接続状態を表示 |

サイドバー、インスペクター、下部パネルは幅や高さを変更でき、折りたたみも可能です。狭い画面では補助パネルを先に畳みます。選択、倍率、表示位置、編集中の内容はタブごとに保持します。未保存タブには印を付け、破棄前に確認します。Run タブは実行開始時の定義を読み取り専用で表示し、実行通知で編集中の内容を上書きしません。

## 視覚表現

![UI tokens and components](docs/design/media/system.png)

| Token | Dark | Light |
| --- | --- | --- |
| Background | #101113 | #FFFFFF |
| Sidebar | #161719 | #F7F8FA |
| Surface | #1C1D20 | #FFFFFF |
| Elevated | #242529 | #F0F1F3 |
| Border | #2C2D31 | #E3E5E8 |
| Primary text | #EDEDEF | #191A1D |
| Secondary text | #999BA3 | #656873 |
| Accent | #818CF8 | #4F46E5 |

- 欧文は Inter、日本語は Noto Sans JP。本文は 13 px、補足は 12 px、見出しは 16 px Medium、ページタイトルは 20 px Semibold。コードとログは JetBrains Mono の 12 px とします。
- 余白は 4 px 刻み。境界線は 1 px、角丸は 4・6・8 px、Lucide アイコンは 14・16・20 px。影は重なる要素に限定し、白文字の主ボタンには濃いインディゴを使います。
- 共通部品は CSS Modules で自作します。通常、ホバー、フォーカス、押下、無効、読み込み、エラーの各状態を Storybook に用意します。フォーカス枠を明示し、遷移は 100〜200 ms とします。動きを減らす設定を尊重します。

## キャンバスと状態表示

ドットグリッドに小さな Node を左から右へ配置します。ポート間をドラッグしてベジェ曲線で接続し、条件は線上に表示します。Node や Edge の設定は選択してインスペクターで編集します。子 Graph はダブルクリックで別タブに開きます。複数選択、ドラッグ、右クリックメニュー、元に戻す・やり直し、パン、ズーム、全体表示に対応します。

アイコンの背景と形で Action を区別します。Agent は紫の Sparkles、Graph は藍の Workflow、Command は青灰の Terminal、HTTP はシアンの Globe、Human は琥珀色の User。実行状態は枠と下段に表示し、必ず文字とアイコンを併記します。

| Status | Color | Icon |
| --- | --- | --- |
| Pending | Gray | Circle |
| Running | Blue | Loader |
| Success | Green | CircleCheck |
| Failed | Red | CircleX |
| Waiting | Amber | Clock |
| Cancelled | Gray | Ban |
| Skipped | Gray | SkipForward |

待機中は承認・人間の入力・手動復旧のどれが必要か明示します。Codex 切断時は Agent が使えない理由を示し、他の Action は利用可能にします。承認は要求ごとに有効な選択肢だけを表示します。ダイアログを閉じても保留を維持し、元の操作位置にフォーカスを戻します。

## 画面一覧（34 件）

タブ、パネル、ダイアログも個別に数えます。画像のある項目は名前から開けます。

### Project

| ID | 画面 | 形式 | 主な操作・遷移 |
| --- | --- | --- | --- |
| P01 | [Welcome / Project Selection](docs/design/media/welcome.png) | Page | 最近の Project を開くか P02・P03 へ |
| P02 | Create Project | Dialog | フォルダに Project を作成し W01 へ |
| P03 | Open Project | Dialog | ローカルの Project ディレクトリを確認して開く |
| P04 | [Project Settings](docs/design/media/settings.png) | Tab | モデル・推論強度の既定値を設定 |

### Workflow / Graph

| ID | 画面 | 形式 | 主な操作・遷移 |
| --- | --- | --- | --- |
| W01 | [Workflow Explorer](docs/design/media/base.png) | Sidebar | 定義を選んで W02・W04 を開く |
| W02 | [Workflow Editor](docs/design/media/base.png) | Tab | グラフを編集・保存して W11 へ |
| W03 | Workflow Settings | Inspector | キャンバスの余白を選び名前と期限を編集 |
| W04 | Graph Editor | Tab | 子 Graph・共有 Graph を開いて編集 |
| W05 | Graph Input / Output | Inspector | Graph の入出力を編集し W10 へ |
| W06 | [Node Palette](docs/design/media/palette.png) | Popover | Action を検索して Node を追加 |
| W07 | [Node Inspector](docs/design/media/agent.png) | Inspector | 入力・Action・出力スキーマを設定 |
| W08 | [Edge Inspector](docs/design/media/edge.png) | Inspector | 接続先を確認しトリガーと条件を設定 |
| W09 | [Prompt Editor](docs/design/media/prompt.png) | Tab | Agent の設定から Markdown を編集 |
| W10 | JSON Schema Editor | Tab | インライン定義・参照先のスキーマを検証 |
| W11 | [Run Configuration](docs/design/media/config.png) | Dialog | 保存済みの定義と入力を確認し R02 へ |

### Execution

| ID | 画面 | 形式 | 主な操作・遷移 |
| --- | --- | --- | --- |
| R01 | [Run History](docs/design/media/run.png) | Sidebar | 実行中・過去の Run を開く |
| R02 | [Run Monitor](docs/design/media/run.png) | Tab | 並列処理の進捗を追い Node を選択 |
| R03 | [Node Execution Detail](docs/design/media/done.png) | Inspector | 試行履歴・出力・エラーを確認 |
| R04 | [Agent Conversation](docs/design/media/chat.png) | Tab | Turn ごとの会話とツール操作を確認 |
| R05 | [Execution Logs](docs/design/media/run.png) | Bottom panel | 選択した Run のイベントを時刻順に確認 |
| R06 | [Approval Request](docs/design/media/wait.png) | Dialog | 依頼された操作と実行元を確認して応答 |
| R07 | Human Input | Dialog | 入力指定があれば必須のテキスト欄と文字数上限を表示し、なければ承認・却下を選択する |
| R08 | Manual Recovery | Dialog | 結果不明の処理を確認し Retry・Fail・Cancel を選択 |

### Artifact

| ID | 画面 | 形式 | 主な操作・遷移 |
| --- | --- | --- | --- |
| A01 | [Artifact Explorer](docs/design/media/artifact.png) | Sidebar | 実行ごとの成果物を参照 |
| A02 | [Artifact Preview](docs/design/media/artifact.png) | Tab | 選択した成果物を表示・ダウンロード |
| A03 | Artifact Metadata | Inspector | 生成元・入力履歴・サイズ・種類を表示 |

### Settings

| ID | 画面 | 形式 | 主な操作・遷移 |
| --- | --- | --- | --- |
| S01 | General Settings | Tab | テーマと作業画面の設定を変更 |
| S02 | Codex Settings / Status | Tab | 接続状態とアカウントの利用可否を確認 |
| S03 | Secret Management | Tab | 値を露出せずに Secret の参照を管理 |
| S04 | Keyboard Shortcuts | Tab | 操作名からショートカットを検索 |

### Common

| ID | 画面 | 形式 | 主な操作・遷移 |
| --- | --- | --- | --- |
| C01 | Command Palette | Overlay | キーボードから操作を検索・実行 |
| C02 | Global Search | Overlay | Workflow・Graph・Run・Artifact を横断検索 |
| C03 | Notifications | Popover | 未処理の承認や失敗した実行へ移動 |
| C04 | Problems | Bottom panel | 検証エラーから該当項目へ移動 |

## 画面例

[推論強度のメニュー](docs/design/media/menu.png)と[接続条件の設定](docs/design/media/edge.png)は、それぞれ W07 と W08 の選択状態です。

### Run #42

![Run #42](docs/design/media/run.png)

### Command approval

![Command approval](docs/design/media/wait.png)

### Release report

![Release report](docs/design/media/artifact.png)

### Light theme

![Light theme](docs/design/media/light.png)
