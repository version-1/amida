// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { App } from "./App";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("opens an empty workspace and checks the daemon", async () => {
  const request = vi.fn().mockResolvedValue(Response.json({ status: "ok" }));
  vi.stubGlobal("fetch", request);
  render(<App />);
  screen.getByRole("heading", { name: "Welcome to Amida" });
  screen.getByText("No projects yet");
  await screen.findByText(/^Daemon connected · /);
  expect(request).toHaveBeenCalledWith("/api/v1/health", expect.anything());
});

it("shows a connection failure when the daemon is offline", async () => {
  vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("offline")));
  render(<App />);
  await screen.findByText(/^Daemon unavailable · /);
});
