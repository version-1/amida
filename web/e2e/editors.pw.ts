import { test, expect } from "@playwright/test";
import { parse } from "yaml";

const instance = "567d939b-53d3-40d0-a479-0547b3d1624c";
const path = "graphs/demo/graph.yaml";
const prompt = "graphs/demo/prompts/task.md";
const schema = "graphs/demo/schemas/out.json";
const content = JSON.stringify({
  input: {}, output: {}, publish: {}, start: "write",
  nodes: [{ id: "write", action: { type: "agent", prompt_file: "./prompts/task.md" },
    output: { $ref: "./schemas/out.json" } }],
});

test.beforeEach(async ({ page }) => {
  const disk = new Map([[path, content], [prompt, "# Hello"], [schema, "{}"]]);
  let conflict = false;
  await page.route("**/api/v1/health", r => r.fulfill({ json: { status: "ok" } }));
  await page.route("**/api/v1/projects", r => r.fulfill({ json: [{ instanceId: instance, path: "/demo" }] }));
  await page.route("**/files", r => r.fulfill({ json: [
    { path, kind: "graph" }, { path: prompt, kind: "markdown" }, { path: schema, kind: "schema" },
  ] }));
  await page.route("**/file?*", r => {
    const file = new URL(r.request().url()).searchParams.get("path") ?? "";
    if (r.request().method() !== "GET") {
      const body = r.request().postDataJSON();
      expect(body.version).toBe("a".repeat(64));
      if (file === prompt) {
        disk.set(file, "Changed externally");
        conflict = true;
        return r.fulfill({ status: 409, json: {} });
      }
      disk.set(file, body.content);
    }
    return r.fulfill({ json: { content: disk.get(file), version: (conflict ? "b" : "a").repeat(64) } });
  });
  await page.goto("/");
  await page.getByLabel("Project", { exact: true }).selectOption(instance);
  await page.getByText(path, { exact: true }).click();
});

test("navigates to broken JSON, fixes a missing reference and saves the graph", async ({ page }) => {
  const save = page.getByRole("button", { name: "Save", exact: true });
  await page.getByRole("button", { name: "Graph input", exact: true }).click();
  const input = page.getByLabel("Graph input", { exact: true });
  await input.fill('{\n  "type": !}');
  await expect(save).toBeDisabled();
  await page.getByRole("tab", { name: /graph.yaml/ }).click();
  await page.getByRole("button", { name: "Problems" }).click();
  await page.getByRole("button", { name: /Graph input .*Invalid JSON/ }).click();
  await expect(input).toBeFocused();
  expect(await input.evaluate(e => (e as HTMLTextAreaElement).selectionStart)).toBe(12);
  await input.fill('{"$ref":"./schemas/missing.json"}');
  await expect(page.getByRole("alert")).toContainText("Missing reference");
  await expect(save).toBeDisabled();
  await input.fill('{"type":"string"}');
  const sent = page.waitForRequest(r => r.method() === "PUT");
  await save.click();
  expect(parse((await sent).postDataJSON().content).input).toEqual({ type: "string" });
  await expect(save).toBeDisabled();
});

test("opens a referenced Markdown file and keeps local text on conflict", async ({ page }) => {
  await page.getByRole("button", { name: "write · Prompt file", exact: true }).click();
  await page.getByRole("button", { name: "Open " + prompt }).click();
  await page.getByLabel("Markdown", { exact: true }).fill("# Local");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByLabel("Disk version")).toHaveValue("Changed externally");
  await expect(page.getByLabel("Markdown", { exact: true })).toHaveValue("# Local");
});

test("opens and saves an external schema independently", async ({ page }) => {
  await page.getByRole("button", { name: "write · Output schema", exact: true }).click();
  await page.getByRole("button", { name: "Open " + schema }).click();
  await page.getByLabel("JSON Schema", { exact: true }).fill('{"type":"integer"}');
  const sent = page.waitForRequest(r => r.method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  const request = await sent;
  expect(new URL(request.url()).searchParams.get("path")).toBe(schema);
  expect(request.postDataJSON().content).toBe('{"type":"integer"}');
});
