import { useEffect, useMemo, useRef, useState } from "react";
import { Background, Handle, Position, ReactFlow, type Node, type ReactFlowInstance } from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import { Bot, Boxes, Globe, Maximize, Plus, Redo2, Terminal, Undo2, User } from "lucide-react";
import { useStore } from "zustand";
import { fields, selected as selectedField } from "../editors/fields";
import { change, inspect, type Draft } from "../workflows/definition";
import type { createEditor, DocumentTab } from "../workbench/store";
import { actions, add, edgeLabel, link, move, positionKey, step, type Kind, type Point } from "./model";
import s from "./Canvas.module.css";
import shell from "../workbench/Workbench.module.css";

const icons = { agent: Bot, graph: Boxes, http: Globe, command: Terminal, human: User };
const labels = { agent: "Agent", graph: "Graph", command: "Command", http: "HTTP", human: "Human" };
const kinds = Object.keys(actions) as Kind[];

function SymbolIcon({ kind }: { kind: Kind }) {
  const Icon = icons[kind];
  return (
    <span data-kind={kind}>
      <Icon />
    </span>
  );
}

function Card({ data, selected }: { data: { kind: Kind; id: string }; selected: boolean }) {
  return (
    <div className={s.card} data-selected={selected}>
      <Handle type="target" position={Position.Left} aria-label={"Input " + data.id} />
      <SymbolIcon kind={data.kind} />
      <div>
        <strong>{data.id}</strong>
        <small>{labels[data.kind]}</small>
      </div>
      <Handle type="source" position={Position.Right} aria-label={"Output " + data.id} />
    </div>
  );
}
const nodeTypes = { action: Card };
type Menu = Point & { edge?: number; at: Point };

function Palette({ menu, choose }: { menu: Menu; choose: (kind: Kind) => void }) {
  const [query, search] = useState("");
  const matches = kinds.filter((kind) => kind.includes(query.toLowerCase().trim()));
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current?.focus(), []);
  return (
    <div className={s.palette} style={{ left: menu.x, top: menu.y }}>
      <input
        ref={input}
        aria-label="Search nodes"
        placeholder="Search nodes…"
        value={query}
        onChange={(e) => search(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && matches.length) choose(matches[0]);
        }}
      />
      {matches.map((kind) => (
        <button type="button" key={kind} onClick={() => choose(kind)}>
          <SymbolIcon kind={kind} />
          {labels[kind]}
          <Plus />
        </button>
      ))}
      {!matches.length && <p>No matching actions</p>}
    </div>
  );
}

type Props = {
  tab: DocumentTab;
  store: ReturnType<typeof createEditor>;
  open: (id: string) => void;
  grid: boolean;
};
export function Canvas({ tab, store, open, grid }: Props) {
  const { files, edit, update, openTab, tabs } = useStore(store);
  const { id, file, location, x, y, zoom } = tab;
  const draft = files[file];
  const view = useMemo(() => inspect(draft, location), [draft, location]);
  const { graph, children, links } = view;
  const area = useRef<HTMLDivElement>(null);
  const flow = useRef<Pick<ReactFlowInstance, "fitView"> | null>(null);
  const [menu, setMenu] = useState<Menu>();
  const [drag, setDrag] = useState<Record<string, Point>>({});
  const [error, setError] = useState("");
  const selected = tab.selection.split(", ");
  const nodes: Node[] = children.map(({ id, action }, i) => ({
    id,
    type: "action",
    selected: selected.includes(id),
    position: drag[id] ??
      draft.positions?.[positionKey(graph, id)] ?? { x: 40 + (i % 3) * 230, y: 120 + Math.floor(i / 3) * 120 },
    data: { id, kind: kinds.find((k) => k === action.type) ?? "human" },
  }));
  function apply(next: Draft) {
    setMenu(undefined);
    setError("");
    update(file, next);
  }
  function history(direction: "past" | "future") {
    const next = step(draft, direction);
    if (next === draft) return;
    try {
      const items = fields(next);
      for (const t of tabs) {
        if (t.file === file && !selectedField(items, t.location)) inspect(next, t.location);
      }
      for (const key of Object.keys(next.edits)) {
        const path = JSON.parse(key);
        if (!selectedField(items, path)) inspect(next, path.slice(0, -1));
      }
    } catch {
      setError("Close related tabs and revert their edits before undoing node creation.");
      return;
    }
    apply(next);
    edit(id, { selection: "Workflow" });
  }
  useEffect(() => {
    function shortcut(e: KeyboardEvent) {
      if (e.key === "Escape") setMenu(undefined);
      if (
        !(e.ctrlKey || e.metaKey) ||
        e.key.toLowerCase() !== "z" ||
        (e.target instanceof HTMLElement && e.target.closest("input,textarea,dialog,[contenteditable]"))
      )
        return;
      e.preventDefault();
      history(e.shiftKey ? "future" : "past");
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  });
  function popup(event?: React.MouseEvent | MouseEvent, edge?: number) {
    event?.preventDefault();
    if (!area.current) return;
    const bounds = area.current.getBoundingClientRect();
    const left = event ? event.clientX - bounds.left : 130;
    const top = event ? event.clientY - bounds.top : 48;
    const at = event
      ? { x: ((left - x) * 100) / zoom, y: ((top - y) * 100) / zoom }
      : { x: ((bounds.width / 2 - x) * 100) / zoom - 85, y: ((bounds.height / 2 - y) * 100) / zoom - 32 };
    while (nodes.some((n) => Math.abs(n.position.x - at.x) < 180 && Math.abs(n.position.y - at.y) < 75))
      at.y += 90;
    setMenu({
      x: Math.max(0, Math.min(left, bounds.width - 250)),
      y: Math.max(0, Math.min(top, bounds.height - 250)),
      at,
      edge,
    });
  }
  return (
    <>
      <div className={shell.toolbar}>
        <select
          aria-label="Selection"
          value={tab.selection}
          onChange={(e) => edit(id, { selection: e.target.value })}
        >
          <option>Workflow</option>
          <option>Inputs</option>
          <option>Outputs</option>
          {children.map((node) => <option key={node.id}>{node.id}</option>)}
          {links.map(edgeLabel).map((label) => <option key={label}>{label}</option>)}
          {selected.length > 1 && <option>{tab.selection}</option>}
        </select>
        {view.workflow && (
          <textarea
            className={s.description}
            aria-label="Draft"
            placeholder="Add a workflow description…"
            value={view.description.value}
            onChange={(e) => update(file, change(draft, view.description, e.target.value))}
          />
        )}
        <button type="button" aria-label="Undo" disabled={!draft.past?.length} onClick={() => history("past")}>
          <Undo2 />
        </button>
        <button type="button" aria-label="Redo" disabled={!draft.future?.length} onClick={() => history("future")}>
          <Redo2 />
        </button>
        <button
          type="button"
          aria-label="Zoom out"
          disabled={zoom <= 10}
          onClick={() => edit(id, { zoom: Math.max(10, zoom - 10) })}
        >
          −
        </button>
        <button type="button" aria-label="Reset view" onClick={() => edit(id, { zoom: 100, x: 0, y: 0 })}>
          {zoom}%
        </button>
        <button
          type="button"
          aria-label="Zoom in"
          disabled={zoom >= 200}
          onClick={() => edit(id, { zoom: Math.min(200, zoom + 10) })}
        >
          +
        </button>
        <button type="button" aria-label="Fit view" onClick={() => flow.current?.fitView({ padding: 0.2 })}>
          <Maximize />
        </button>
      </div>
      <section
        ref={area}
        className={s.canvas}
        aria-label="Viewport"
        // biome-ignore lint/a11y/noNoninteractiveTabindex: Arrow keys pan the focused viewport.
        tabIndex={0}
        onKeyDown={(e) => {
          if (e.target !== e.currentTarget) return;
          if (e.key === "ArrowLeft" || e.key === "ArrowRight")
            edit(id, { x: x + (e.key === "ArrowLeft" ? -10 : 10) });
          if (e.key === "ArrowUp" || e.key === "ArrowDown") edit(id, { y: y + (e.key === "ArrowUp" ? -10 : 10) });
        }}
      >
        {typeof ResizeObserver !== "undefined" && (
          <ReactFlow
            nodes={nodes}
            nodeTypes={nodeTypes}
            edges={links.map(({ from, to, trigger, condition }, index) => ({
              id: String(index),
              source: from,
              target: to,
              label: condition ? JSON.stringify(condition) : trigger,
              labelStyle: { fill: "var(--text)" },
              labelBgStyle: { fill: "var(--surface)" },
            }))}
            onInit={(instance) => {
              flow.current = instance;
            }}
            minZoom={0.1}
            zoomOnDoubleClick={false}
            viewport={{ x, y, zoom: zoom / 100 }}
            onViewportChange={(v) =>
              edit(id, { x: Math.round(v.x), y: Math.round(v.y), zoom: Math.round(v.zoom * 100) })
            }
            deleteKeyCode={null}
            multiSelectionKeyCode={["Meta", "Control", "Shift"]}
            onNodesChange={(changes) => {
              const ids = new Set(nodes.filter((n) => n.selected).map((n) => n.id));
              const moving: Record<string, Point> = {};
              let selecting = false;
              for (const c of changes) {
                if (c.type === "select") {
                  selecting = true;
                  if (c.selected) ids.add(c.id);
                  else ids.delete(c.id);
                }
                if (c.type === "position" && c.position && c.dragging) moving[c.id] = c.position;
              }
              if (selecting) edit(id, { selection: [...ids].join(", ") || "Workflow" });
              if (Object.keys(moving).length) setDrag(moving);
            }}
            onNodeDragStop={(_, node, group) => {
              setDrag({});
              apply(move(draft, graph, group.length ? group : [node]));
            }}
            onConnect={({ source, target }) => {
              if (!links.some((l) => l.from === source && l.to === target))
                apply(link(draft, graph, { from: source, to: target }));
            }}
            onPaneClick={() => {
              setMenu(undefined);
              edit(id, { selection: "Workflow" });
            }}
            onPaneContextMenu={(e) => popup(e)}
            onNodeContextMenu={(e) => popup(e)}
            onEdgeContextMenu={(e, edge) => popup(e, Number(edge.id))}
            onEdgeClick={(_, edge) => edit(id, { selection: edgeLabel(links[Number(edge.id)], Number(edge.id)) })}
            onNodeDoubleClick={(_, node) => {
              const index = children.findIndex((n) => n.id === node.id);
              if (!children[index]?.action.inline) return;
              const child = [...graph, "nodes", index, "action", "inline"];
              try {
                inspect(draft, child);
                open(openTab(file, node.id, child));
              } catch {
                setError("Invalid child graph.");
              }
            }}
          >
            {grid && <Background gap={20} size={1.2} color="var(--border)" />}
          </ReactFlow>
        )}
        <button type="button" className={s.add} onClick={() => (menu ? setMenu(undefined) : popup())}>
          <Plus /> Add node
        </button>
        {menu &&
          (menu.edge === undefined ? (
            <Palette
              menu={menu}
              choose={(kind) =>
                apply(
                  add(
                    draft,
                    graph,
                    kind,
                    nodes.map((n) => n.id),
                    menu.at,
                  ),
                )
              }
            />
          ) : (
            <button
              type="button"
              className={s.palette}
              style={{ left: menu.x, top: menu.y }}
              onClick={() => {
                if (menu.edge !== undefined) apply(link(draft, graph, menu.edge));
              }}
            >
              Disconnect
            </button>
          ))}
        {error && <p role="alert">{error}</p>}
      </section>
    </>
  );
}
