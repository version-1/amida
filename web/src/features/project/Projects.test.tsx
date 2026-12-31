// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { App } from "../../app/App";

const first = {
  instanceId: "11111111-1111-4111-8111-111111111111", projectId: "22222222-2222-4222-8222-222222222222",
  path: "/alpha", trusted: false, settings: { model: "old", effort: "high" },
};
const second = { ...first, instanceId: "33333333-3333-4333-8333-333333333333", path: "/beta", trusted: true };
const connected = { state: "ready", authenticated: true, requiresAuth: false, models: [{ id: "new", efforts: ["low"] }] };
const button = (name: string) => screen.getByRole<HTMLButtonElement>("button", { name });
afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks(); });

function setup(handle: (path: string, options: RequestInit) => Response | undefined) {
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value() { this.open = true; } },
    close: { configurable: true, value() { this.open = false; } },
  });
  vi.stubGlobal("fetch", vi.fn(async (url: string, options: RequestInit) => {
    const path = url.slice(8);
    const custom = handle(path, options);
    if (custom) return custom;
    if (path === "health") return Response.json({ status: "ok" });
    if (path === "codex") return Response.json(connected);
    if (path === "projects") return Response.json([first, second]);
    if (path.endsWith("/reopen")) return Response.json(path.includes(first.instanceId) ? first : second);
    return Response.json([]);
  }));
  render(<App />);
  return userEvent.setup();
}

it("rejects a bad directory, creates without granting trust and checks model compatibility", async () => {
  const calls: string[] = [];
  const user = setup((path, options) => {
    if (options.method === "GET") return;
    calls.push(options.method + " " + path + " " + options.body);
    if (String(options.body).includes("bad")) return new Response(null, { status: 400 });
    return Response.json({ ...first, ...JSON.parse(String(options.body)) });
  });
  await user.click(button("Create project"));
  const field = screen.getByLabelText("Local directory");
  await user.type(field, "/bad");
  await user.click(button("Create"));
  await screen.findByText(/Check the directory/);
  await user.clear(field);
  await user.type(field, first.path);
  await user.click(button("Create"));
  await screen.findByText(/Untrusted .*Review the files/);
  expect(calls).toHaveLength(2);
  expect(calls[1]).toBe('POST projects {"path":"/alpha"}');
  expect(button("Save defaults").disabled).toBe(true);
  await user.click(button("Trust this project"));
  await screen.findByText("Trusted");
  expect(calls[2]).toBe('PUT projects/' + first.instanceId + '/trust {"trusted":true}');
  await user.selectOptions(screen.getByLabelText("Default model"), "new");
  expect(screen.queryByRole("option", { name: "high" })).toBeNull();
  await user.selectOptions(screen.getByLabelText("Reasoning effort"), "low");
  await user.click(button("Save defaults"));
  expect(calls[3]).toContain('/settings {"model":"new","effort":"low"}');
});

it("isolates sibling instances, cancels draft loss and keeps editing available during disconnect", async () => {
  const user = setup(path => {
    if (path === "codex") return Response.json({ ...connected, state: "disconnected" });
    if (path.endsWith("/secrets") && path.includes(first.instanceId)) return Response.json([{ name: "ALPHA" }]);
  });
  await user.click(await screen.findByText(first.path));
  await screen.findByText("ALPHA");
  screen.getByRole("heading", { name: "Codex disconnected" });
  await user.click(button("New workflow"));
  await user.type(screen.getByLabelText("Draft"), "keep");
  await user.click(button("Projects"));
  vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValue(true);
  await user.click(await screen.findByText(second.path));
  screen.getByRole("tab", { name: /Untitled/ });
  await user.click(button(second.path));
  await screen.findByText("Trusted");
  expect(screen.queryByRole("tab", { name: /Untitled/ })).toBeNull();
  expect(screen.queryByText("ALPHA")).toBeNull();
});

it("never renders stored values or errors and clears input even on failed writes", async () => {
  const user = setup((path, options) => {
    if (path.endsWith("/secrets")) return Response.json([{ name: "TOKEN", value: "stored-marker" }]);
    if (options.method === "PUT") return new Response("stored-marker", { status: 500 });
  });
  await user.click(await screen.findByText(first.path));
  await screen.findByText("TOKEN");
  await user.type(screen.getByLabelText("Reference name"), "TOKEN");
  const input = screen.getByLabelText<HTMLInputElement>("New secret value");
  await user.type(input, "private-marker");
  await user.click(button("Save secret"));
  await screen.findByText(/Could not update/);
  expect(input.value).toBe("");
  expect(document.body.innerHTML + JSON.stringify(localStorage)).not.toMatch(/stored-marker|private-marker/);
  await user.click(button("Trust this project"));
  await screen.findByText(/Could not save/);
  screen.getByText(/Untrusted/);
});

it("refuses a reopen response for another instance", async () => {
  const user = setup(path => path.endsWith("/reopen") ? Response.json(second) : undefined);
  await user.click(await screen.findByText(first.path));
  await screen.findByText(/Check the directory/);
  expect(screen.queryByText("Trusted")).toBeNull();
});
