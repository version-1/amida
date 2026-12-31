import { parseDocument } from "yaml";
import type { Draft, Location } from "../workflows/definition";

export type Point = { x: number; y: number };
type Frame = { content?: string; positions?: Record<string, Point> };
export type CanvasState = Frame & { past?: Frame[]; future?: Frame[] };
export type Link = { from: string; to: string; trigger?: string; condition?: unknown };

const review = { type: "human", prompt: "Review" };
export const actions = {
  agent: { type: "agent", prompt: "Review" },
  graph: {
    type: "graph",
    inline: {
      input: {},
      output: {},
      publish: {},
      start: "review",
      nodes: [{ id: "review", action: review }],
    },
  },
  command: { type: "command", command: "echo" },
  http: { type: "http", method: "GET", url: "https://example.org" },
  human: review,
};
export type Kind = keyof typeof actions;

export function positionKey(graph: Location, id: string) {
  return JSON.stringify([...graph, id]);
}

function frame({ content, positions }: CanvasState): Frame {
  return { content, positions };
}

function commit(draft: Draft, next: Frame): Draft {
  return { ...draft, ...next, past: [...(draft.past ?? []).slice(-39), frame(draft)], future: [] };
}

export function step(draft: Draft, direction: "past" | "future"): Draft {
  const stack = draft[direction];
  if (!stack?.length) return draft;
  const other = direction === "past" ? "future" : "past";
  return {
    ...draft,
    ...frame(stack[stack.length - 1]),
    [direction]: stack.slice(0, -1),
    [other]: [...(draft[other] ?? []), frame(draft)],
  };
}

export function move(draft: Draft, graph: Location, nodes: { id: string; position: Point }[]) {
  const positions = { ...draft.positions };
  for (const node of nodes) positions[positionKey(graph, node.id)] = node.position;
  return commit(draft, { positions });
}

export function add(draft: Draft, graph: Location, kind: Kind, ids: string[], point: Point) {
  let suffix = 1;
  while (ids.includes(kind + suffix)) suffix++;
  const id = kind + suffix;
  const doc = parseDocument(draft.content ?? draft.base.content);
  doc.addIn(
    [...graph, "nodes"],
    doc.createNode({
      id,
      action: actions[kind],
      ...(kind === "agent" && { output: { type: "object" } }),
    }),
  );
  if (!ids.length) doc.setIn([...graph, "start"], id);
  const positions = { ...draft.positions, [positionKey(graph, id)]: point };
  return commit(draft, { content: doc.toString(), positions });
}

export function link(draft: Draft, graph: Location, edge: Link | number) {
  const doc = parseDocument(draft.content ?? draft.base.content);
  const path = [...graph, "edges"];
  if (typeof edge === "number") doc.deleteIn([...path, edge]);
  else {
    if (!doc.hasIn(path)) doc.setIn(path, doc.createNode([]));
    doc.addIn(path, doc.createNode(edge));
  }
  return commit(draft, { content: doc.toString() });
}

export function edgeLabel(edge: Link, index: number) {
  return `${edge.from} → ${edge.to} (#${index + 1})`;
}

export function configure(draft: Draft, path: Location, changes: Record<string, unknown>) {
  const doc = parseDocument(draft.content ?? draft.base.content);
  for (const [key, value] of Object.entries(changes)) {
    const field = [...path, ...key.split(".")];
    if (value === undefined) {
      if (doc.hasIn(field)) doc.deleteIn(field);
    } else doc.setIn(field, doc.createNode(value));
  }
  return commit(draft, { content: doc.toString() });
}
