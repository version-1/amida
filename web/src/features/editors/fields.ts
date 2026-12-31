import { parse } from "yaml";
import type { Draft, Location } from "../workflows/definition";

export type Kind = "schema" | "publish" | "markdown" | "prompt_file";
export type Field = {
  location: Location; graph: Location; key: string; label: string;
  kind: Kind; original: string; value: string;
};

export function asset(path: string) {
  if (path.endsWith(".md")) return "markdown";
  if (path.endsWith(".schema.json") || (path.includes("/schemas/") && path.endsWith(".json"))) return "schema";
}

type Graph = {
  input: unknown; output: unknown; publish: unknown;
  nodes: { id: string; output?: unknown; action: {
    type: string; inline?: Graph; prompt?: string; prompt_file?: string;
  } }[];
};

export function fields(draft: Draft) {
  const result: Field[] = [];
  function add(graph: Location, location: Location, label: string, kind: Kind, original: string) {
    const key = JSON.stringify(location);
    result.push({ graph, location, label, kind, key, original, value: draft.edits[key] ?? original });
  }
  const file = draft.base.version && asset(draft.path);
  if (file) {
    add([], [], file === "markdown" ? "Markdown" : "JSON Schema", file, draft.base.content);
    return result;
  }
  const ancestors = new Set<Graph>();
  function walk(data: Graph, graph: Location, group: string) {
    if (!Array.isArray(data?.nodes)) return;
    if (ancestors.has(data)) throw Error("Cyclic graph");
    ancestors.add(data);
    const json = (value: unknown) => JSON.stringify(value, null, 2) ?? "";
    add(graph, [...graph, "input"], group + "Graph input", "schema", json(data.input));
    add(graph, [...graph, "output"], group + "Graph output", "schema", json(data.output));
    add(graph, [...graph, "publish"], group + "Published values", "publish", json(data.publish));
    for (const [index, node] of data.nodes.entries()) {
      const path = [...graph, "nodes", index];
      const action = node?.action;
      const prefix = group + node?.id;
      if (action?.inline) walk(action.inline, [...path, "action", "inline"], prefix + " / ");
      if (action?.type !== "agent") continue;
      add(graph, [...path, "action", "prompt"], prefix + " · Prompt", "markdown", String(action.prompt ?? ""));
      add(graph, [...path, "action", "prompt_file"], prefix + " · Prompt file", "prompt_file", String(action.prompt_file ?? ""));
      add(graph, [...path, "output"], prefix + " · Output schema", "schema", json(node.output));
    }
    ancestors.delete(data);
  }
  const doc = parse(draft.content ?? draft.base.content);
  walk(doc.root ?? doc, doc.root ? ["root"] : [], "");
  return result;
}

export function selected(items: Field[], location: Location) {
  return items.find(item => item.key === JSON.stringify(location));
}
