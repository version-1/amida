// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { MemoryRouter } from "react-router";
import { Workbench } from "../workbench/Workbench";
import { createEditor } from "../workbench/store";
import { blank, inspect, type Snapshot } from "./definition";
import { runNotifications } from "../../api/events";

const api = vi.hoisted(() => ({
  recent: async () => [{ instanceId: "a", path: "A" }, { instanceId: "b", path: "B" }],
  list: async () => [{ path: "workflows/review.yaml", kind: "workflow" }],
  read: vi.fn(), save: vi.fn(),
}));
vi.mock("./files", () => ({ ...api, Conflict: class extends Error {} }));

afterEach(() => {
  cleanup();
  sessionStorage.clear();
});

async function open() {
  render(<MemoryRouter><Workbench grid settings={null} status="Online" /></MemoryRouter>);
  const project = await screen.findByLabelText("Project");
  fireEvent.change(project, { target: { value: "a" } });
  fireEvent.click(await screen.findByText("workflows/review.yaml"));
  await screen.findByLabelText("Name");
  return project;
}

it("retains later input when a save finishes after switching away and back", async () => {
  const base = { ...blank("First").base, version: "v1" };
  api.read.mockResolvedValue(base);
  let finish!: (file: Snapshot) => void;
  api.save.mockReturnValue(new Promise<Snapshot>(resolve => { finish = resolve; }));
  await open();
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Submitted" } });
  fireEvent.click(screen.getByText("Save"));
  await waitFor(() => expect(api.save).toHaveBeenCalled());
  for (const value of ["b", "a"]) fireEvent.change(screen.getByLabelText("Project"), { target: { value } });
  fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "Later" } });
  act(() => { runNotifications.dispatchEvent(new CustomEvent("run", { detail: { runId: "example", type: "finished" } })); });
  await screen.findByText("example · finished");
  finish({ ...blank("Submitted").base, version: "v2" });
  await waitFor(() => {
    const file = createEditor("a").getState().files["1"];
    expect(file.base.version).toBe("v2");
    expect(inspect(file, []).name.value).toBe("Later");
  });
});

it("does not persist an invalid child as the active tab", async () => {
  api.read.mockResolvedValue({ version: "v1", content:
    "name: Review\nroot:\n  nodes: [{id: broken, action: {type: graph, inline: {}}}]" });
  await open();
  fireEvent.click(screen.getByText("Child · broken"));
  await screen.findByText("Invalid child graph.");
  expect(createEditor("a").getState().tabs).toHaveLength(1);
  expect(sessionStorage.getItem("amida:active:a")).toBe("1");
});

it("moves the active field and its workflow into one project draft", async () => {
  render(<MemoryRouter><Workbench grid settings={null} status="Online" /></MemoryRouter>);
  fireEvent.click(screen.getByLabelText("New workflow"));
  fireEvent.click(await screen.findByText("Graph input"));
  fireEvent.change(screen.getByLabelText("Graph input"), { target: { value: "false" } });
  fireEvent.change(await screen.findByLabelText("Project"), { target: { value: "a" } });
  await waitFor(() => expect(screen.getByLabelText<HTMLTextAreaElement>("Graph input").value).toBe("false"));
  const state = createEditor("a").getState();
  expect(Object.keys(state.files)).toHaveLength(1);
  expect(state.tabs.map(tab => tab.location)).toEqual([[], ["root", "input"]]);
});
