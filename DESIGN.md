# Amida design system

[English](DESIGN.md) · [日本語](DESIGN.ja.md) · [Architecture](docs/architecture/README.md) · [Gallery](docs/design/media/README.md)

Amida is a desktop-browser workspace for editing and running graphs. Keep the canvas in view as the user moves between a definition, a live run and its artifacts. These are design mockups using the fictional Orbit project.

**[Watch the 25-second walkthrough](docs/design/media/walkthrough.mp4)** · 1440 × 900, silent

![Release check](docs/design/media/agent.png)

## Follow one release check

| Time | What changes | Reference |
| --- | --- | --- |
| 00:00 | Select Review changes. The Inspector follows the selection. | [Workflow](docs/design/media/base.png) |
| 00:04 | Change reasoning effort from Medium to High and save. | [Menu](docs/design/media/menu.png) |
| 00:08 | Choose Run workflow and confirm the saved definition. | [Run configuration](docs/design/media/config.png) |
| 00:10 | Run #42 opens in a separate tab. Tests and review start in parallel. | [Monitor](docs/design/media/run.png) |
| 00:13 | Check the command and approve it once. | [Approval](docs/design/media/wait.png) |
| 00:19 | Both paths have finished. Write report completes the run. | [Completed run](docs/design/media/done.png) |
| 00:21 | Open the report without closing the run. | [Artifact](docs/design/media/artifact.png) |

## Workspace

Use the restraint of Linear, the pane layout of VS Code and the direct canvas interaction of Figma. Default to dark mode and English labels. Offer a [light theme](docs/design/media/light.png) with the same layout.

| Region | Default at 1440 × 900 | Behavior |
| --- | --- | --- |
| Header | 40 px | Switch project, search, open notifications |
| Activity bar / sidebar | 44 / 220 px | Choose a tool and open an item |
| Tabs / toolbar | 36 / 54 px | Switch documents and show contextual actions |
| Canvas | Flexible | Pan, zoom, select and connect Nodes |
| Inspector | 300 px | Edit the selection or inspect a recorded attempt |
| Bottom panel | 184 px | Inspect logs, output and problems |
| Status bar | 24 px | Show daemon and Codex connectivity |

Resize or collapse the sidebar, Inspector and bottom panel. On narrow windows, collapse secondary panels before shrinking the canvas. Retain selection, zoom, pan and edits per tab. Mark unsaved tabs and confirm before discarding changes. A Run tab always shows its read-only snapshot. Live events must never replace edits.

## Visual foundations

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

- Use Inter and Noto Sans JP at 13 px, 12 px for supporting labels, 16 px medium for headings and 20 px semibold for page titles. Use JetBrains Mono at 12 px for logs and code.
- Use 4 px spacing increments, 1 px borders, 4/6/8 px radii and Lucide icons at 14/16/20 px. Reserve shadows for overlays. Use a stronger indigo fill for white button labels.
- Build reusable controls with CSS Modules. In Storybook show default, hover, focus, pressed, disabled, loading and error states. Use visible focus rings. Keep transitions within 100–200 ms and honor reduced motion.

## Canvas and feedback

Arrange compact Nodes left to right on a dotted grid. Drag between ports to create Bézier edges. Show conditions on the edge. Select a Node or Edge to edit it in the Inspector. Double-click a child Graph to open a tab. Support multi-select, drag, context menus, undo/redo, pan, zoom and fit view.

Use the icon tile for Action identity. Agent uses violet Sparkles, Graph indigo Workflow, Command slate Terminal, HTTP cyan Globe and Human amber User. Use the border and footer for execution status. Pair every status color with a label and icon.

| Status | Color | Icon |
| --- | --- | --- |
| Pending | Gray | Circle |
| Running | Blue | Loader |
| Success | Green | CircleCheck |
| Failed | Red | CircleX |
| Waiting | Amber | Clock |
| Cancelled | Gray | Ban |
| Skipped | Gray | SkipForward |

Distinguish approval, human input and manual recovery in the waiting label. When Codex is offline, explain why Agent is unavailable and keep other Actions usable. Display only valid approval choices. Closing the dialog leaves the request pending. Return focus to the trigger on close.

## Screen inventory (34 views)

The inventory counts tabs, panels and dialogs individually. Linked names open representative images.

### Project

| ID | View | Surface | Action and destination |
| --- | --- | --- | --- |
| P01 | [Welcome / Project Selection](docs/design/media/welcome.png) | Page | Open a recent project or choose P02 / P03 |
| P02 | Create Project | Dialog | Create a project in a folder and open W01 |
| P03 | Open Project | Dialog | Select and confirm the local project directory |
| P04 | [Project Settings](docs/design/media/settings.png) | Tab | Set project defaults for model and effort |

### Workflow / Graph

| ID | View | Surface | Action and destination |
| --- | --- | --- | --- |
| W01 | [Workflow Explorer](docs/design/media/base.png) | Sidebar | Browse definitions and open W02 or W04 |
| W02 | [Workflow Editor](docs/design/media/base.png) | Tab | Edit a graph, save and start W11 |
| W03 | Workflow Settings | Inspector | Select the canvas to edit name and timeout |
| W04 | Graph Editor | Tab | Open a child or shared graph and edit its nodes |
| W05 | Graph Input / Output | Inspector | Edit graph contracts and open W10 |
| W06 | [Node Palette](docs/design/media/palette.png) | Popover | Search for an Action and add a Node |
| W07 | [Node Inspector](docs/design/media/agent.png) | Inspector | Edit inputs, Action and output schema |
| W08 | [Edge Inspector](docs/design/media/edge.png) | Inspector | Review endpoints and edit trigger and condition |
| W09 | [Prompt Editor](docs/design/media/prompt.png) | Tab | Edit Markdown from the Agent Inspector |
| W10 | JSON Schema Editor | Tab | Validate inline or referenced schemas |
| W11 | [Run Configuration](docs/design/media/config.png) | Dialog | Review saved definition and inputs, then open R02 |

### Execution

| ID | View | Surface | Action and destination |
| --- | --- | --- | --- |
| R01 | [Run History](docs/design/media/run.png) | Sidebar | Open a live or past run |
| R02 | [Run Monitor](docs/design/media/run.png) | Tab | Follow parallel execution and select a Node |
| R03 | [Node Execution Detail](docs/design/media/done.png) | Inspector | Inspect attempts, output and errors |
| R04 | [Agent Conversation](docs/design/media/chat.png) | Tab | Review messages and tool activity for a Turn |
| R05 | [Execution Logs](docs/design/media/run.png) | Bottom panel | Follow timestamped events for the selected run |
| R06 | [Approval Request](docs/design/media/wait.png) | Dialog | Inspect the requested operation and respond |
| R07 | Human Input | Dialog | Show a required text field and its character limit when input is specified. Otherwise offer approval or rejection. |
| R08 | Manual Recovery | Dialog | Inspect uncertain results before Retry, Fail or Cancel |

### Artifact

| ID | View | Surface | Action and destination |
| --- | --- | --- | --- |
| A01 | [Artifact Explorer](docs/design/media/artifact.png) | Sidebar | Browse outputs by run |
| A02 | [Artifact Preview](docs/design/media/artifact.png) | Tab | Preview or download the selected file |
| A03 | Artifact Metadata | Inspector | Trace producer, input lineage, size and type |

### Settings

| ID | View | Surface | Action and destination |
| --- | --- | --- | --- |
| S01 | General Settings | Tab | Choose theme and workspace preferences |
| S02 | Codex Settings / Status | Tab | Check connectivity and account availability |
| S03 | Secret Management | Tab | Manage references without displaying secret values |
| S04 | Keyboard Shortcuts | Tab | Find shortcuts by command |

### Common

| ID | View | Surface | Action and destination |
| --- | --- | --- | --- |
| C01 | Command Palette | Overlay | Run a command from the keyboard |
| C02 | Global Search | Overlay | Find workflows, graphs, runs and artifacts |
| C03 | Notifications | Popover | Return to pending requests and failed runs |
| C04 | Problems | Bottom panel | Jump from validation errors to the relevant field |

## Examples

The [effort menu](docs/design/media/menu.png) and [edge rules](docs/design/media/edge.png) show selections in W07 and W08.

### Run #42

![Run #42](docs/design/media/run.png)

### Command approval

![Command approval](docs/design/media/wait.png)

### Release report

![Release report](docs/design/media/artifact.png)

### Light theme

![Light theme](docs/design/media/light.png)
