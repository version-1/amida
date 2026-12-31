import { expect, test } from "@playwright/test";

import { parse } from "yaml";
import * as api from "../src/generated/client";

const instance = "567d939b-53d3-40d0-a479-0547b3d1624c";
const file = "workflows/review.yaml";
const shared = "graphs/gate/graph.yaml";
const graph = {
  input: {}, output: {}, publish: {}, start: "ok",
  nodes: [{ id: "ok", action: { type: "human", prompt: "Approve?" } }],
};
const workflow = {
  name: "Review", root: { ...graph, start: "child", nodes: [
    { id: "child", action: { type: "graph", inline: graph } },
    { id: "gate", action: { type: "graph", shared: { path: shared, version: "latest" } } },
  ] },
};

test.beforeEach(async ({ page }) => {
  await page.route("**/api/v1/health", r => r.fulfill({ json: { status: "ok" } }));
  await page.route("**/api/v1/projects", r => r.fulfill({ json: [] }));
  await page.goto("/");
});

test("retains separate drafts across a run notification and reload", async ({ page }) => {
  await page.getByLabel("New workflow").click();
  await page.getByLabel("Name", { exact: true }).fill("Local");
  await page.getByLabel("New workflow").click();
  await expect(page.getByRole("tab", { name: /Untitled 2/, selected: true })).toBeVisible();
  await page.getByLabel("Timeout (ms)").fill("300");
  const event = { runId: "r1", eventId: 1, type: "completed", version: 1, payload: {} };
  const received = await page.evaluate(async data => {
    const url = "/src/api/events.ts";
    const { readRunEvents } = await import(url);
    const response = new Response("id: 1\ndata: " + JSON.stringify(data) + "\n\n", {
      headers: { "Content-Type": "text/event-stream" },
    });
    return (await readRunEvents(response, "r1").getReader().read()).value;
  }, event);
  expect(received).toEqual(event);
  await expect(page.getByText("r1 · completed")).toBeVisible();
  await expect(page.getByLabel("Timeout (ms)")).toHaveValue("300");
  page.on("dialog", dialog => dialog.accept());
  await page.reload();
  await expect(page.getByLabel("Timeout (ms)")).toHaveValue("300");
  await page.getByRole("tab", { name: /Untitled 1/ }).click();
  await expect(page.getByLabel("Name", { exact: true })).toHaveValue("Local");
});

test("compares external changes without losing edits on failure", async ({ page }) => {
  test.skip(!("getProjectFile" in api), "Requires the generated project file API (#264)");
  let status = 500;
  let disk = { version: "a".repeat(64), content: JSON.stringify(workflow) };
  await page.route("**/api/v1/projects", r => r.fulfill({ json: [{ instanceId: instance, path: "/demo" }] }));
  await page.route("**/files", r => r.fulfill({ json: [{ path: file, kind: "workflow" }] }));
  await page.route("**/file?*", async r => {
    if (r.request().method() === "GET") {
      const path = new URL(r.request().url()).searchParams.get("path");
      return r.fulfill({ json: path === shared ? { ...disk, content: JSON.stringify(graph) } : disk });
    }
    const body = r.request().postDataJSON();
    expect(body.version).toEqual("a".repeat(64));
    expect(parse(body.content).root.nodes[0].action.inline.timeout_ms).toBe(180);
    if (status === 409) disk = { version: "b".repeat(64), content: JSON.stringify({ ...workflow, name: "External" }) };
    return r.fulfill({ status, json: { message: "Failed" } });
  });
  await page.reload();
  await page.getByLabel("Project", { exact: true }).selectOption(instance);
  await page.getByText(file).click();
  await page.getByLabel("Name", { exact: true }).fill("Mine");
  await page.getByText("Child · child").click();
  await expect(page.getByRole("tab", { name: /child/, selected: true })).toBeVisible();
  await page.getByLabel("Timeout (ms)").fill("180");
  await page.getByRole("tab", { name: /Review/ }).click();
  await page.getByText("Shared · gate").click();
  await expect(page.getByRole("tab", { name: /gate/, selected: true })).toBeVisible();
  await page.getByLabel("Timeout (ms)").fill("90");
  await page.getByRole("tab", { name: /Review/ }).click();
  const save = page.getByRole("button", { name: "Save", exact: true });
  await expect(page.getByRole("tab", { name: /Review/, selected: true })).toBeVisible();
  await save.click();
  await expect(page.getByRole("alert")).toContainText("500");
  await expect(page.getByLabel("Name", { exact: true })).toHaveValue("Mine");
  status = 409;
  await save.click();
  await expect(page.getByRole("textbox", { name: "Disk version" })).toHaveValue(/External/);
  await expect(page.getByRole("textbox", { name: "Local draft" })).toHaveValue(/Mine/);
  await expect(save).toBeDisabled();
  await page.getByRole("tab", { name: /gate/ }).click();
  await expect(page.getByLabel("Timeout (ms)")).toHaveValue("90");
});

test("creates a workflow and uses its returned version on the next save", async ({ page }) => {
  test.skip(!("getProjectFile" in api), "Requires the generated project file API (#264)");
  let disk = { version: "", content: "" };
  await page.route("**/api/v1/projects", r => r.fulfill({ json: [{ instanceId: instance, path: "/demo" }] }));
  await page.route("**/files", r => r.fulfill({ json: [] }));
  await page.route("**/file?*", async r => {
    const method = r.request().method();
    if (method !== "GET") {
      const body = r.request().postDataJSON();
      expect(method).toBe(disk.version ? "PUT" : "POST");
      expect(body.version).toBe(disk.version || undefined);
      disk = { content: body.content, version: (disk.version ? "b" : "a").repeat(64) };
    }
    return r.fulfill({ json: disk });
  });
  await page.reload();
  await page.getByLabel("New workflow").click();
  await page.getByLabel("Workflow file").fill(file);
  await page.getByLabel("Project", { exact: true }).selectOption(instance);
  await expect(page.getByLabel("Workflow file")).toHaveValue(file);
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByLabel("Unsaved")).toHaveCount(0);
  await page.getByLabel("Name", { exact: true }).fill("Changed");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByLabel("Unsaved")).toHaveCount(0);
  expect(parse(disk.content).name).toBe("Changed");
});
