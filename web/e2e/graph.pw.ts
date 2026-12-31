import { expect, test, type Page } from "@playwright/test";
import { parse } from "yaml";
import * as api from "../src/generated/client";

test.use({ viewport: { width: 1440, height: 900 } });
test.beforeEach(async ({ page }) => {
  await page.route("**/api/v1/health", (r) => r.fulfill({ json: { status: "ok" } }));
  await page.route("**/api/v1/projects", (r) => r.fulfill({ json: [] }));
});

async function start(page: Page) {
  await page.goto("/");
  await page.getByLabel("New workflow").click();
}
async function connect(page: Page) {
  await page.getByText("Add node").click();
  await page.getByLabel("Search nodes").fill("gra");
  await page.getByLabel("Search nodes").press("Enter");
  await page.getByLabel("Output review").dragTo(page.getByLabel("Input graph1"));
  await expect(page.locator(".react-flow__edge-path")).toHaveCount(1);
}

test("connect, undo, redo and return from a child tab", async ({ page }) => {
  await start(page);
  await connect(page);
  const edge = page.locator(".react-flow__edge-path");
  await page.getByLabel("Undo", { exact: true }).click();
  await expect(edge).toHaveCount(0);
  await page.getByLabel("Redo", { exact: true }).click();
  await expect(edge).toHaveCount(1);
  await page.locator('.react-flow__node[data-id="graph1"]').dblclick({ delay: 80 });
  await expect(page.getByRole("tab", { name: /graph1/, selected: true })).toBeVisible();
  await page.getByLabel("Viewport").click({ button: "right", position: { x: 380, y: 200 } });
  await page.getByRole("button", { name: "Command", exact: true }).click();
  await page.getByRole("tab", { name: /Untitled/ }).click();
  await expect(edge).toHaveCount(1);
  await page.getByRole("tab", { name: /graph1/ }).click();
  await expect(page.locator('[data-id="command1"]')).toBeVisible();
});

test("save and reopen from the returned file", async ({ page }) => {
  test.skip(!("getProjectFile" in api), "Requires #264");
  const instance = "567d939b-53d3-40d0-a479-0547b3d1624c";
  const path = "workflows/canvas.yaml";
  let content = "";
  await page.route("**/api/v1/projects", (r) => r.fulfill({ json: [{ instanceId: instance, path: "/demo" }] }));
  await page.route("**/files", (r) => r.fulfill({ json: [{ path, kind: "workflow" }] }));
  await page.route("**/file?*", (r) => {
    if (r.request().method() === "POST") content = r.request().postDataJSON().content;
    return r.fulfill({ json: { content, version: "a".repeat(64) } });
  });
  await page.goto("/");
  await page.getByLabel("Project", { exact: true }).selectOption(instance);
  await page.getByLabel("New workflow").click();
  await page.getByLabel("Workflow file").fill(path);
  await connect(page);
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByLabel("Unsaved")).toHaveCount(0);
  expect(parse(content).root.edges).toEqual([{ from: "review", to: "graph1" }]);
  await page.getByLabel("Close Untitled 1").click();
  await page.getByRole("button", { name: path }).click();
  await expect(page.locator(".react-flow__edge-path")).toHaveCount(1);
});

for (const theme of ["dark", "light"])
  test(theme + " canvas and palette", async ({ page }) => {
    await page.addInitScript(
      (theme) => localStorage.setItem("amida.workspace.v1", JSON.stringify({ theme })),
      theme,
    );
    await start(page);
    await connect(page);
    const area = page.getByLabel("Viewport", { exact: true });
    await expect(area).toHaveScreenshot(theme + "-base.png", { maxDiffPixels: 1400 });
    await page.getByText("Add node").click();
    await expect(area.getByLabel("Search nodes")).toBeFocused();
    for (const name of ["Agent", "Graph", "Command", "HTTP", "Human"]) {
      await expect(area.getByRole("button", { name, exact: true })).toBeVisible();
    }
    // Linux Chromium differed from the shared palette baseline by up to 2,745 pixels.
    await expect(area).toHaveScreenshot(theme + "-palette.png", {
      maxDiffPixels: process.platform === "linux" ? 2900 : 2400,
    });
  });

test("move a selection, undo, pan, zoom and fit", async ({ page }) => {
  await start(page);
  await connect(page);
  const first = page.locator('.react-flow__node[data-id="review"]');
  const second = page.locator('.react-flow__node[data-id="graph1"]');
  await first.click();
  await expect(first).toHaveClass(/selected/);
  await second.click({ modifiers: ["Shift"] });
  await expect(page.locator(".react-flow__node.selected")).toHaveCount(2);
  const a = (await first.boundingBox())!;
  const b = (await second.boundingBox())!;
  async function drag(x: number, y: number) {
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + 40, y + 30, { steps: 8 });
    await page.mouse.up();
  }
  await drag(a.x + 30, a.y + 25);
  await expect.poll(async () => (await second.boundingBox())?.x).toBeGreaterThan(b.x + 25);
  expect((await first.boundingBox())!.x - a.x).toBe((await second.boundingBox())!.x - b.x);
  await page.getByLabel("Undo", { exact: true }).click();
  await expect.poll(async () => (await second.boundingBox())?.x).toBe(b.x);
  await drag(a.x + 400, a.y + 260);
  await expect.poll(async () => (await first.boundingBox())?.x).toBe(a.x + 40);
  await page.getByLabel("Zoom in").click();
  await expect(page.getByLabel("Reset view")).toHaveText("110%");
  await page.getByLabel("Fit view").click();
  await expect(page.getByLabel("Reset view")).not.toHaveText("110%");
});
