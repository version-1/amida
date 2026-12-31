import { asset, fields } from "../editors/fields";
import { analyze } from "../editors/validate";
import { parseDocument, stringify, isSeq } from "yaml";
import type { CanvasState, Link } from "../graph/model";
import { z } from "zod";

export type Snapshot = { content: string; version: string };
export type Draft = CanvasState & { path: string; base: Snapshot; edits: Record<string, string> };
export type Location = (string | number)[];

export function blank(title: string): Draft {
  const root = {
    input: { type: "object" }, output: { type: "object" }, publish: {},
    start: "review", nodes: [{ id: "review", action: { type: "human", prompt: "Review" } }],
  };
  return { path: "", edits: {}, base: { content: stringify({ name: title, root }), version: "" } };
}

const nodes = z.array(z.object({
  id: z.string(), action: z.object({
    type: z.string().optional(),
    inline: z.unknown().optional(),
    shared: z.object({ path: z.string() }).optional(),
  }),
}));
const connections = z.array(z.object({
  from: z.string(), to: z.string(), trigger: z.string().optional(), condition: z.unknown().optional(),
}));
const timeout = z.string().regex(/^[1-9]\d*$/).refine(value => Number.isSafeInteger(Number(value)));

export function inspect(draft: Draft, location: Location) {
  if (!location.length) fields(draft);
  const related = draft.base.version && asset(draft.path);
  const doc = parseDocument(related ? "{}" : draft.content ?? draft.base.content);
  if (doc.errors.length) throw doc.errors[0];
  const workflow = doc.has("root") && !location.length;
  const graph = workflow ? ["root"] : location;
  const sequence = doc.getIn([...graph, "nodes"], true);
  if (!related && !isSeq(sequence)) throw Error("Expected graph nodes.");
  const children = isSeq(sequence) ? nodes.parse(sequence.toJSON()) : [];
  function field(name: string) {
    const key = JSON.stringify([...location, name]);
    const original = String(doc.getIn([...location, name]) ?? "");
    return { key, original, value: draft.edits[key] ?? original };
  }
  const edges = doc.getIn([...graph, "edges"], true);
  const links: Link[] = isSeq(edges) ? connections.parse(edges.toJSON()) : [];
  return { workflow, children, links, graph, name: field("name"), description: field("description"), deadline: field("timeout_ms") };
}

export function change(draft: Draft, field: { key: string; original: string }, value: string) {
  const edits = { ...draft.edits };
  if (value === field.original) delete edits[field.key];
  else edits[field.key] = value;
  return { ...draft, edits };
}

export function serialize(draft: Draft) {
  const items = fields(draft);
  const first = analyze(items, draft.path).problems[0];
  if (first) throw Error(first.field.label + " · " + first.message);
  if (draft.base.version && asset(draft.path)) return items[0].value;
  const doc = parseDocument(draft.content ?? draft.base.content);
  if (doc.errors.length) throw doc.errors[0];
  for (const [key, value] of Object.entries(draft.edits)) {
    const path = JSON.parse(key) as Location;
    const field = path.at(-1);
    if (field === "name" && !value.trim()) throw Error("Enter a workflow name.");
    if (field === "input" || field === "output" || field === "publish") doc.setIn(path, JSON.parse(value));
    else if (!value) doc.deleteIn(path);
    else if (field === "timeout_ms") {
      if (!timeout.safeParse(value).success) throw Error("Timeout must be a positive integer in milliseconds.");
      doc.setIn(path, Number(value));
    } else doc.setIn(path, value);
  }
  return draft.path.endsWith(".json") ? JSON.stringify(doc.toJS(), null, 2) + "\n" : doc.toString();
}

export function afterSave(current: Draft, submitted: Draft, saved: Snapshot): Draft {
  const { path, positions } = current;
  // Field paths from the submitted tree may no longer exist after an undo.
  if (current.content !== submitted.content) {
    return { ...current, base: saved, content: current.content ?? current.base.content, past: [], future: [] };
  }
  const edits = { ...current.edits };
  for (const [field, value] of Object.entries(submitted.edits)) {
    if (edits[field] === value) delete edits[field];
    else if (!(field in edits)) {
      const original = fields(submitted).find(item => item.key === field);
      if (original) {
        edits[field] = original.original;
        continue;
      }
      const location = JSON.parse(field);
      const name = location.pop();
      const view = inspect(submitted, location);
      edits[field] = (name === "name" ? view.name : name === "description" ? view.description : view.deadline).original;
    }
  }
  return { path, base: saved, edits, positions };
}
