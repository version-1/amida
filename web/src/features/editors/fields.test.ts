import { beforeEach, expect, it, vi } from "vitest";
import { parse } from "yaml";
import { change, serialize, type Draft } from "../workflows/definition";
import { Conflict, save } from "../workflows/files";
import { fields } from "./fields";
import { analyze } from "./validate";

const api = vi.hoisted(() => ({ getProjectFile: vi.fn(), updateProjectFile: vi.fn() }));
vi.mock("../../generated/client", () => api);
beforeEach(() => { vi.resetAllMocks(); });

const version = "a".repeat(64);
function file(path: string, content: string): Draft {
  return { path, base: { content, version }, edits: {} };
}
const graph = file("graphs/g/graph.yaml", `input: {}
output: {}
publish: {}
start: write
nodes:
  - id: write
    action: {type: agent, prompt: Hello}
    output: {type: string}
`);

function edit(draft: Draft, label: string, value: string) {
  const item = fields(draft).find(f => f.label === label);
  if (!item) throw Error(label);
  return change(draft, item, value);
}

it("serializes typed graph schemas, published bindings and Markdown", () => {
  let draft = edit(graph, "Graph input", "false");
  draft = edit(draft, "Graph output", '{"type":"object"}');
  draft = edit(draft, "Published values", '{"result":"${nodes.write.output}"}');
  draft = edit(draft, "write · Prompt", "# Title\n\n**Write**");
  const saved = parse(serialize(draft));
  expect(saved.input).toBe(false);
  expect(saved.output).toEqual({ type: "object" });
  expect(saved.publish.result).toBe("${nodes.write.output}");
  expect(saved.nodes[0].action.prompt).toBe("# Title\n\n**Write**");
});

it("resolves prompt and schema paths relative to the graph and switches sources", async () => {
  let draft = edit(graph, "write · Prompt file", "./prompts/task.md");
  expect(() => serialize(draft)).toThrow("only one");
  draft = edit(draft, "write · Prompt", "");
  draft = edit(draft, "write · Output schema", '{"$ref":"./schemas/task.json"}');
  expect(analyze(fields(draft), draft.path, []).problems).toHaveLength(2);
  api.getProjectFile.mockResolvedValueOnce({ status: 200, data: { content: "# Test", version } })
    .mockResolvedValueOnce({ status: 200, data: { content: "{}", version } });
  api.updateProjectFile.mockResolvedValue({ status: 200, data: { version, content: serialize(draft) } });
  await save("demo", draft);
  expect(api.getProjectFile.mock.calls.map(call => call[1].path)).toEqual([
    "graphs/g/prompts/task.md", "graphs/g/schemas/task.json",
  ]);
  const body = api.updateProjectFile.mock.calls[0][1];
  expect(body.version).toBe(version);
  expect(parse(body.content).nodes[0].action).toEqual({ type: "agent", prompt_file: "./prompts/task.md" });
});

it.each([
  ["Graph input", '{"type":"unknown"}'],
  ["Graph output", '{"$ref":"#/$defs/missing"}'],
  ["Published values", '{"token":{"secret":"key"}}'],
  ["write · Prompt", "   "],
  ["write · Output schema", '{"type":'],
])("keeps invalid %s in the draft and never writes", async (label, text) => {
  const draft = edit(graph, label, text);
  await expect(save("demo", draft)).rejects.toThrow();
  expect(api.updateProjectFile).not.toHaveBeenCalled();
  expect(analyze(fields(draft), draft.path).problems[0].field.value).toBe(text);
});

it("locates a syntax error even without a position in the engine message", () => {
  const draft = edit(graph, "Graph input", '{\n  "type": !}');
  const [issue] = analyze(fields(draft), draft.path).problems;
  expect(issue.offset).toBe(12);
  expect(issue.field.location).toEqual(["input"]);
});

it("rechecks references on disk before writing", async () => {
  const draft = edit(graph, "Graph output", '{"$ref":"./schemas/out.json"}');
  api.getProjectFile.mockResolvedValueOnce({ status: 404 })
    .mockResolvedValueOnce({ status: 200, data: { version, content: "{" } });
  await expect(save("demo", draft)).rejects.toThrow("Cannot read reference");
  await expect(save("demo", draft)).rejects.toThrow("Invalid JSON");
  expect(api.updateProjectFile).not.toHaveBeenCalled();
});

it("preserves exact external text and base version on conflict", async () => {
  const draft = edit(file("graphs/g/task.md", "Before"), "Markdown", "# After\n");
  api.updateProjectFile.mockResolvedValue({ status: 409 });
  await expect(save("demo", draft)).rejects.toBeInstanceOf(Conflict);
  expect(api.updateProjectFile.mock.calls[0][1]).toEqual({ content: "# After\n", version });
  expect(serialize(draft)).toBe("# After\n");
});

it("checks each pointer into the same external document before saving", async () => {
  const draft = edit(graph, "Graph output", JSON.stringify({ allOf: [
    { $ref: "./schemas/out.json#/$defs/a~1b" }, { $ref: "./schemas/out.json#/$defs/missing" },
  ] }));
  const content = JSON.stringify({ $defs: { "a/b": false } });
  api.getProjectFile.mockResolvedValue({ status: 200, data: { version, content } });
  await expect(save("demo", draft)).rejects.toThrow("out.json#/$defs/missing");
  expect(api.getProjectFile).toHaveBeenCalledTimes(1);
  expect(api.updateProjectFile).not.toHaveBeenCalled();
});
