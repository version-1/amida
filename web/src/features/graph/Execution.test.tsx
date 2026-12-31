// @vitest-environment jsdom
import { fireEvent, render, screen, cleanup } from "@testing-library/react";
import { QueryClient } from "@tanstack/react-query";
import { afterEach, expect, it } from "vitest";
import { useState } from "react";
import { parse } from "yaml";
import { readFileSync } from "node:fs";
const fixture = readFileSync("../schemas/test/review.yaml", "utf8");
import { inspect, serialize, type Draft } from "../workflows/definition";
import { execution } from "../../schemas/execution";
import { useExecution } from "./Execution";
import { edgeLabel, selectedEdge, configure } from "./executionDraft";
import { step } from "./model";

afterEach(cleanup);
const cache = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
cache.setQueryData(
  ["execution-projects"],
  [{ instanceId: "p", settings: { model: "demo", effort: "medium" } }],
);
cache.setQueryData(["execution-models"], {
  state: "ready",
  models: [{ id: "demo", efforts: ["medium", "high"] }],
});
const initial: Draft = { path: "workflows/review.yaml", base: { version: "1", content: fixture }, edits: {} };
function Editor({ selection }: { selection: string }) {
  const [draft, update] = useState(initial);
  const { form, invalid } = useExecution({
    ...inspect(draft, []),
    selection,
    draft,
    update,
    cache,
    instance: "p",
  });
  return (
    <>
      {form}
      <button
        type="button"
        disabled={invalid}
        onClick={() => update({ ...initial, base: { version: "2", content: serialize(draft) } })}
      >
        Save
      </button>
      <pre data-testid="data">{draft.base.content}</pre>
    </>
  );
}
function set(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}
function saved() {
  fireEvent.click(screen.getByText("Save"));
  return parse(screen.getByTestId("data").textContent!).root;
}
it("round trips all actions and validates model choices, defaults, joins and retry", () => {
  const view = render(<Editor selection="write" />);
  expect(screen.queryByText("Low")).toBeNull();
  set("Reasoning effort", "medium");
  set("Reasoning effort", "high");
  set("Session name", "bad name");
  expect(screen.getByRole("alert")).toBeTruthy();
  set("Session name", "review");
  view.rerender(<Editor selection="check" />);
  expect((screen.getByLabelText("Max attempts") as HTMLInputElement).value).toBe("1");
  set("Max attempts", "0");
  expect(screen.getByRole("alert")).toBeTruthy();
  set("Max attempts", "2");
  set("Command", "echo");
  set("Arguments (JSON)", '["hi"]');
  set("Input bindings (JSON)", '{"x":{"literal":5}}');
  view.rerender(<Editor selection="notify" />);
  set("URL", "bad");
  expect(screen.getByRole("alert")).toBeTruthy();
  set("URL", "https://example.com");
  set("Method", "PUT");
  view.rerender(<Editor selection="approve" />);
  set("Join type", "any");
  set("Remaining branches", "cancel");
  set("Wait timeout (ms)", "500");
  view.rerender(<Editor selection="archive" />);
  set("Workspace", "isolated");
  set("Version", "v2");
  const { nodes } = saved();
  expect(nodes[0].action).toMatchObject({
    reasoning_effort: "high",
    session: { name: "review", scope: "graph" },
  });
  expect(nodes[1]).toMatchObject({
    action: { command: "echo", args: ["hi"] },
    retry: { max_attempts: 2 },
    input: { x: { literal: 5 } },
  });
  expect(nodes[2].action).toMatchObject({ method: "PUT", url: "https://example.com" });
  expect(nodes[3]).toMatchObject({
    join: { fork: "write", type: "any", remaining: "cancel" },
    action: { wait_timeout_ms: 500 },
  });
  expect(nodes[4].action).toMatchObject({ workspace: "isolated", shared: { version: "v2" } });
});
it("edits the selected branch and checks the reference", () => {
  const links = inspect(initial, []).links;
  render(<Editor selection={edgeLabel(links[0], 0)} />);
  expect((screen.getByLabelText("Trigger") as HTMLSelectElement).value).toBe("success");
  set("Trigger", "always");
  fireEvent.click(screen.getByLabelText("Recovery"));
  fireEvent.click(screen.getByLabelText("Condition"));
  set("Reference", "${nodes.unknown.output}");
  expect(screen.getByRole("alert")).toBeTruthy();
  set("Reference", "${input.topic}");
  set("Value (JSON)", '"go"');
  const { edges } = saved();
  expect(edges[0]).toMatchObject({
    trigger: "always",
    recovery: true,
    condition: { ref: "${input.topic}", op: "eq", value: "go" },
  });
  expect(edges[1]).toEqual(parse(fixture).root.edges[1]);
});
it("rejects remaining outside any and incompatible effort", () => {
  const validate = execution("nodes", ["write"], ["medium"]);
  const node = parse(fixture).root.nodes[0];
  expect(
    validate.safeParse({ ...node, join: { fork: "write", type: "all", remaining: "cancel" } }).success,
  ).toBe(false);
  expect(validate.safeParse({ ...node, action: { ...node.action, reasoning_effort: "high" } }).success).toBe(
    false,
  );
});

it("uses the canvas endpoints only when unambiguous and preserves undo", () => {
  const edge = { from: "write", to: "check" };
  expect(selectedEdge([edge], "write → check")).toBe(0);
  expect(selectedEdge([edge, edge], "write → check")).toBe(-1);
  expect(selectedEdge([edge, edge], edgeLabel(edge, 1))).toBe(1);
  const next = configure(initial, ["root", "edges", 0], { trigger: "failure" });
  const previous = step(next, "past");
  expect(serialize(previous)).toBe(serialize(initial));
  expect(serialize(step(previous, "future"))).toBe(serialize(next));
});
