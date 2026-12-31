// @vitest-environment jsdom
import { createEditor } from "../workbench/store";
import { fields } from "../editors/fields";
import { expect, it } from "vitest";
import { parse } from "yaml";
import { afterSave, blank, change, inspect, serialize } from "../workflows/definition";
import { actions, add, link, move, step, type Kind } from "./model";

const root = ["root"];
const point = { x: 20, y: 30 };

it("exposes new agent fields and keeps a prompt reverted during save", () => {
  const draft = add(blank("Example"), root, "agent", ["review"], point);
  const prompt = fields(draft).find(field => field.label === "agent1 · Prompt");
  if (!prompt) throw Error("Missing agent prompt");
  const submitted = change(draft, prompt, "Submitted");
  const current = change(submitted, prompt, prompt.original);
  const next = afterSave(current, submitted, { version: "v2", content: serialize(submitted) });
  expect(parse(serialize(next)).root.nodes[1].action.prompt).toBe(prompt.original);
});

it("round-trips all actions, a nested edit and a conditional connection", () => {
  let draft = blank("Example");
  draft.base.content += "# keep\n";
  for (const kind of Object.keys(actions) as Kind[]) {
    draft = add(
      draft,
      root,
      kind,
      inspect(draft, []).children.map((n) => n.id),
      point,
    );
  }
  const child = ["root", "nodes", 2, "action", "inline"];
  draft = change(draft, inspect(draft, child).deadline, "400");
  draft = add(draft, child, "http", ["review"], point);
  const condition = { ref: "${nodes.review.output.ok}", op: "eq", value: true };
  draft = link(draft, root, { from: "review", to: "graph1", condition });
  const text = serialize(draft);
  expect(text).toContain("# keep");
  const graph = parse(text).root;
  expect(graph.nodes.map((n: { id: string }) => n.id)).toEqual([
    "review",
    "agent1",
    "graph1",
    "command1",
    "http1",
    "human1",
  ]);
  expect(graph.nodes[2].action.inline.timeout_ms).toBe(400);
  expect(graph.nodes[2].action.inline.nodes[1].id).toBe("http1");
  expect(graph.edges[0].condition).toEqual(condition);
  expect(inspect(link(draft, root, 0), []).links).toEqual([]);
});

it("undoes a group move in one step and branches without serializing positions", () => {
  const draft = add(blank("Example"), root, "human", ["human1"], point);
  const moved = move(draft, root, [
    { id: "review", position: point },
    { id: "human2", position: { x: 0, y: 0 } },
  ]);
  expect(serialize(moved)).toBe(serialize(draft));
  const restored = step(JSON.parse(JSON.stringify(moved)), "past");
  expect(restored.positions).toEqual(draft.positions);
  expect(step(restored, "future").positions).toEqual(moved.positions);
  expect(link(restored, root, { from: "review", to: "human2" }).future).toEqual([]);
  expect(step(restored, "past").content).toBeUndefined();
});

it("restores a large edited graph without serializing its undo stack", () => {
  const store = createEditor("large");
  const draft = blank("Large");
  draft.base.content += "# " + "x".repeat(3000000) + "\n";
  const file = store.getState().create();
  let current = add(draft, root, "command", ["review"], point);
  for (let x = 0; x < 39; x++) {
    current = move(current, root, [{ id: "command1", position: { x, y: 0 } }]);
  }
  store.getState().update(file, current);
  expect(store.getState().files[file].past).toHaveLength(40);
  const restored = createEditor("large").getState().files[file];
  expect(restored.past).toBeUndefined();
  expect(restored.positions).toEqual(current.positions);
  expect(inspect(restored, []).children[1].id).toBe("command1");
  sessionStorage.clear();
});

it("keeps a child removed during save out of the next draft", () => {
  const draft = add(blank("Test"), root, "graph", ["review"], point);
  const child = ["root", "nodes", 1, "action", "inline"];
  const field = inspect(draft, child).deadline;
  const submitted = change(draft, field, "42");
  const current = step(change(submitted, field, ""), "past");
  const next = afterSave(current, submitted, { version: "v2", content: serialize(submitted) });
  expect(next.base.version).toBe("v2");
  expect(inspect(next, []).children.map((n) => n.id)).toEqual(["review"]);
  expect(parse(serialize(next)).root.nodes).toHaveLength(1);
});
