import { expect, test } from "@playwright/test";

const a = "00000000-0000-4000-8000-000000000001";
const b = "00000000-0000-4000-8000-000000000002";
const run = { kind: "Run", id: "r1", name: "Report" };
const workflow = { kind: "Workflow", id: "w1", name: "Report" };

test.beforeEach(async ({ page }) => {
  await page.route("**/api/v1/health", route => route.fulfill({ json: { status: "ok" } }));
  await page.route("**/api/v1/projects", route => route.fulfill({ json: [a, b].map(instanceId => ({
    projectId: a, instanceId, path: "/test", trusted: true, settings: { model: "", effort: "" },
  })) }));
  await page.goto("/");
});

test("isolates same-name targets and restores their editor across instances", async ({ page }) => {
  const search = page.getByLabel("Global search", { exact: true }).first();
  const dialog = page.getByRole("dialog");
  const input = dialog.getByRole("textbox");
  await page.route("**/navigation/" + a + "**", route => {
    const q = new URL(route.request().url()).searchParams.get("q");
    return route.fulfill({ json: q === "none" ? [] : [workflow, { ...workflow, id: "w2" }, run] });
  });
  let release!: () => void;
  const gate = new Promise<void>(resolve => { release = resolve; });
  await page.route("**/navigation/" + b + "**", async route => {
    await gate;
    await route.fulfill({ json: [{ ...workflow, name: "Other" }] });
  });
  await search.click();
  await input.fill("none");
  await expect(dialog.getByText("No matches")).toBeVisible();
  await input.fill("report");
  await expect(dialog.getByRole("button", { name: /Report/ })).toHaveCount(3);
  await dialog.getByText("w2").click();
  await page.getByLabel("Draft").fill("draft");
  await page.getByLabel("Zoom in").click();
  await search.click();
  await dialog.getByText("w1").click();
  await expect(page.getByLabel("Draft")).toHaveValue("");
  await search.click();
  await expect(dialog.getByText("w2")).toBeVisible();
  await dialog.getByLabel("Instance").selectOption(b);
  await expect(dialog.getByText("w2")).toHaveCount(0);
  release();
  await dialog.getByText("w1").click();
  await expect(page.getByRole("tab", { selected: true })).toContainText("Other");
  await search.click();
  await dialog.getByLabel("Instance").selectOption(a);
  await dialog.getByText("w2").click();
  await expect(page.getByLabel("Draft")).toHaveValue("draft");
  await expect(page.getByLabel("Reset view")).toHaveText("110%");
  await expect(page.getByRole("tab")).toHaveCount(3);
});

test("replaces notifications on reconnect and returns to the searched Run", async ({ page }) => {
  const approval = { ...run, notice: "Approval", approvalId: "request1" };
  const failure = { ...run, id: "r2", notice: "Failed" };
  let notices = [approval, failure];
  await page.route("**/navigation/" + a + "**", route =>
    route.fulfill({ json: new URL(route.request().url()).searchParams.has("q") ? [run] : notices }));
  const dialog = page.getByRole("dialog");
  await page.getByLabel("Global search").click();
  await dialog.getByText("r1").click();
  await page.getByLabel("Zoom in").click();
  await page.getByLabel("Notifications").click();
  await dialog.getByText("r2").click();
  await page.getByLabel("Notifications").click();
  await dialog.getByText(/request1/).click();
  await expect(page.getByRole("tab")).toHaveCount(2);
  await expect(page.getByLabel("Reset view")).toHaveText("110%");
  await expect(page.getByRole("main")).toContainText("request1");
  await page.getByLabel("Notifications").click();
  await expect(dialog.getByText(/request1/)).toBeVisible();
  notices = [failure, failure];
  const reconnect = () => page.evaluate(() => { window.dispatchEvent(new Event("online")); });
  await reconnect();
  await expect(dialog.getByText(/request1/)).toHaveCount(0);
  await expect(dialog.getByText("r2")).toHaveCount(1);
  notices = [];
  await reconnect();
  await expect(dialog.getByText("No notifications")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("main")).not.toContainText("request1");
});

test("keeps Graph and Artifact targets distinct even with the same ID", async ({ page }) => {
  const graph = { kind: "Graph", id: "shared", name: "Report" };
  const artifact = { ...graph, kind: "Artifact" };
  await page.route("**/navigation/" + a + "**", route => route.fulfill({ json: [graph, artifact] }));
  const dialog = page.getByRole("dialog");
  for (const kind of ["Graph", "Artifact", "Graph"]) {
    await page.getByLabel("Global search").click();
    await dialog.getByRole("button", { name: new RegExp(kind) }).click();
    await expect(page.getByRole("tab", { selected: true })).toContainText(kind);
    await expect(page.getByLabel("Draft")).toHaveCount(kind === "Graph" ? 1 : 0);
  }
  await expect(page.getByRole("tab")).toHaveCount(2);
});
