// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, expect, it, vi } from "vitest";
import { Workbench } from "./Workbench";

afterEach(() => {
  cleanup();
  sessionStorage.clear();
  vi.restoreAllMocks();
});

function setup() {
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value() { this.open = true; } },
    close: { configurable: true, value() { this.open = false; } },
  });
  render(<MemoryRouter><Workbench status="Offline" settings={null} grid /></MemoryRouter>);
  return userEvent.setup();
}

const button = (name: string) => screen.getByRole("button", { name });
const draft = () => screen.getByLabelText<HTMLTextAreaElement>("Draft");

it("searches the same commands by name and key in both surfaces", async () => {
  const user = setup();
  await user.click(button("Keyboard shortcuts"));
  await user.type(screen.getByLabelText("Search commands"), "ctrl+b");
  expect(screen.getByText("Toggle sidebar")).toBeTruthy();
  expect(screen.queryByText("Toggle inspector")).toBeNull();
  await user.keyboard("{Enter}");
  expect(screen.queryByLabelText("Sidebar")).toBeNull();
  await act(async () => { fireEvent.keyDown(window, { ctrlKey: true, key: "k" }); });
  await user.type(screen.getAllByLabelText("Search commands").at(-1)!, "new work");
  await act(async () => { fireEvent.keyDown(document.activeElement!, { key: "Enter" }); });
  expect(draft().value).toBe("");
});

it("keeps tab edits and view state through switching and cancelling a close", async () => {
  const user = setup();
  await user.click(button("New workflow"));
  await user.type(draft(), "First draft");
  await user.selectOptions(screen.getByLabelText("Selection"), "Inputs");
  await user.click(button("Zoom in"));
  screen.getByLabelText("Viewport").focus();
  await user.keyboard("{ArrowRight}{ArrowUp}");
  await user.click(button("New workflow"));
  expect(draft().value).toBe("");
  expect(button("Reset view").textContent).toBe("100%");
  await user.type(draft(), "Second draft");
  await user.click(screen.getByRole("tab", { name: /Untitled 1/ }));
  await user.click(button("Close Untitled 1"));
  await user.click(button("Cancel"));
  expect(draft().value).toBe("First draft");
  expect(screen.getByLabelText<HTMLSelectElement>("Selection").value).toBe("Inputs");
  screen.getByText("10, -10 · 110%");
  await user.click(button("Close Untitled 1"));
  await user.click(button("Discard"));
  expect(draft().value).toBe("Second draft");
  expect(screen.getAllByRole("tab")).toHaveLength(1);
});

it("resizes each auxiliary pane from its keyboard separator", async () => {
  const user = setup();
  for (const [name, key, size] of [
    ["Sidebar", "ArrowRight", "230"], ["Inspector", "ArrowLeft", "310"], ["Panel", "ArrowUp", "194"],
  ]) {
    const separator = screen.getByLabelText("Resize " + name);
    separator.focus();
    await user.keyboard("{" + key + "}");
    expect(separator.getAttribute("aria-valuenow")).toBe(size);
    await user.click(button("Toggle " + name.toLowerCase()));
    expect(screen.queryByLabelText(name)).toBeNull();
  }
});
