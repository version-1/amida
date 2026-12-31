// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import { parse } from "yaml";
import { createEditor, dirty } from "../workbench/store";
import { blank, change, inspect, serialize } from "./definition";
import { Conflict, save } from "./files";

const api = vi.hoisted(() => ({ updateProjectFile: vi.fn(), createProjectFile: vi.fn() }));
vi.mock("../../generated/client", () => api);

afterEach(() => {
  sessionStorage.clear();
  vi.clearAllMocks();
});

it("restores independent drafts, view positions and original versions within one instance", () => {
  const editor = createEditor("one").getState();
  const base = { ...blank("Review").base, version: "a".repeat(64) };
  const id = editor.openFile("workflows/a.yaml", base);
  editor.edit(id, { zoom: 180 });
  const local = { path: "workflows/a.yaml", base, edits: {} };
  editor.update(id, change(local, inspect(local, []).name, "Mine"));
  const second = editor.create();
  editor.edit(second, { zoom: 80 });
  const restored = createEditor("one");
  expect(restored.getState().tabs.map(t => t.zoom)).toEqual([180, 80]);
  expect(createEditor("two").getState().tabs).toEqual([]);
  expect(restored.getState().openFile(local.path, blank("External").base)).toBe(id);
  const draft = restored.getState().files[id];
  expect(draft.base).toEqual(base);
  expect(inspect(draft, []).name.value).toBe("Mine");
  expect(dirty(restored.getState().files[second])).toBe(false);
});

it("preserves unknown data and comments and removes an optional timeout", () => {
  const draft = blank("Review");
  draft.base.content += "timeout_ms: 30\n# note\nmax_parallel: 2\n";
  const edited = change(draft, inspect(draft, []).deadline, "");
  const result = serialize(edited);
  expect(result).toContain("# note");
  expect(parse(result).max_parallel).toBe(2);
  expect(parse(result).timeout_ms).toBeUndefined();
  expect(dirty(change(edited, inspect(edited, []).deadline, "30"))).toBe(false);
});

it.each(["-2", "0", "2.5", "9007199254740992"])("rejects invalid timeout %s before sending", async value => {
  const draft = blank("Review");
  await expect(save("one", change(draft, inspect(draft, []).deadline, value))).rejects.toThrow("positive");
  expect(api.createProjectFile).not.toHaveBeenCalled();
});

it("retains edits and sends the same base version after failed and conflicting saves", async () => {
  const initial = blank("Review");
  initial.path = "workflows/review.yaml";
  initial.base.version = "a".repeat(64);
  const draft = change(initial, inspect(initial, []).name, "Mine");
  api.updateProjectFile.mockResolvedValueOnce({ status: 500 }).mockResolvedValueOnce({ status: 409 });
  await expect(save("one", draft)).rejects.toThrow("500");
  await expect(save("one", draft)).rejects.toThrow(Conflict);
  expect(api.updateProjectFile).toHaveBeenCalledTimes(2);
  for (const [id, body, params] of api.updateProjectFile.mock.calls) {
    expect(id).toBe("one");
    expect(params.path).toBe(initial.path);
    expect(body.version).toBe(initial.base.version);
    expect(parse(body.content).name).toBe("Mine");
  }
  expect(dirty(draft)).toBe(true);
});
