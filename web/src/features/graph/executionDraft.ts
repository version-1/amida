import { parseDocument } from "yaml";
import type { Draft, Location } from "../workflows/definition";
import type { Link } from "./model";

export function endpoints(edge: Link) {
  return edge.from + " → " + edge.to;
}

export function selectedEdge(links: Link[], selection: string) {
  const exact = links.findIndex((link, i) => edgeLabel(link, i) === selection);
  if (exact >= 0) return exact;
  // Canvas clicks identify endpoints only. Require a choice for parallel edges.
  const matches = links.map(endpoints);
  return matches.indexOf(selection) === matches.lastIndexOf(selection) ? matches.indexOf(selection) : -1;
}

export function edgeLabel(edge: Link, index: number) {
  return `${endpoints(edge)} (#${index + 1})`;
}

export function configure(draft: Draft, path: Location, changes: Record<string, unknown>) {
  const doc = parseDocument(draft.content ?? draft.base.content);
  for (const [key, value] of Object.entries(changes)) {
    const field = [...path, ...key.split(".")];
    if (value === undefined) {
      if (doc.hasIn(field)) doc.deleteIn(field);
    } else doc.setIn(field, doc.createNode(value));
  }
  const { content, positions, past = [] } = draft;
  return {
    ...draft,
    content: doc.toString(),
    past: [...past.slice(-39), { content, positions }],
    future: [],
  };
}
