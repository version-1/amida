// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { App } from "./App";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  localStorage.clear();
});

async function openWorkspace() {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ status: "ok" })));
  const result = render(<App />);
  await screen.findByText(/^Daemon connected · /);
  return result;
}

it("starts in English and dark mode and restores workspace choices", async () => {
  const user = userEvent.setup();
  const first = await openWorkspace();
  expect(first.container.firstElementChild?.getAttribute("data-theme")).toBe("dark");
  expect(screen.getByRole("main").className).toBeTruthy();
  await user.tab();
  await user.keyboard("{Enter}");
  expect(screen.getByLabelText<HTMLInputElement>("Dark").checked).toBe(true);
  await user.click(screen.getByLabelText("Light"));
  await user.click(screen.getByLabelText("Show dot grid"));
  await user.click(screen.getByLabelText("Reduce motion"));
  first.unmount();

  const second = await openWorkspace();
  expect(second.container.firstElementChild?.getAttribute("data-theme")).toBe("light");
  expect(second.container.firstElementChild?.getAttribute("data-reduce-motion")).toBe("true");
  expect(screen.getByRole("main").className).toBe("");
  await user.click(screen.getByText("General settings"));
  expect(screen.getByLabelText<HTMLInputElement>("Light").checked).toBe(true);
  expect(screen.getByLabelText<HTMLInputElement>("Show dot grid").checked).toBe(false);
  expect(screen.getByLabelText<HTMLInputElement>("Reduce motion").checked).toBe(true);
});

it("keeps working when storage is corrupted or unavailable", async () => {
  const user = userEvent.setup();
  localStorage.setItem("amida.workspace.v1", "{");
  const { container } = await openWorkspace();
  expect(container.firstElementChild?.getAttribute("data-theme")).toBe("dark");
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("full"); });
  await user.click(screen.getByText("General settings"));
  await user.click(screen.getByLabelText("Light"));
  expect(container.firstElementChild?.getAttribute("data-theme")).toBe("light");
  screen.getByRole("alert");
});
