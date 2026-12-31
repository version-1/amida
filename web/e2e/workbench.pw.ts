import { expect, test } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.route("**/api/v1/health", route => route.fulfill({ json: { status: "ok" } }));
  await page.route("**/api/v1/projects", route => route.fulfill({ json: [] }));
  await page.route("**/api/v1/codex", route => route.fulfill({ status: 503 }));
  await page.goto("/");
});

test("sizes, resizes and folds panels without losing the viewport", async ({ page }) => {
  await page.getByLabel("New workflow").click();
  await expect(page.locator("header")).toHaveCSS("height", "40px");
  await expect(page.locator("nav")).toHaveCSS("width", "44px");
  await expect(page.getByRole("tablist")).toHaveCSS("height", "36px");
  await expect(page.getByLabel("Viewport")).toHaveCSS("height", "562px");
  await expect(page.locator("footer")).toHaveCSS("height", "24px");
  for (const [name, size] of [["Sidebar", 220], ["Inspector", 300], ["Panel", 184]] as const) {
    const pane = page.getByRole("complementary", { name });
    const dimension = name === "Panel" ? "height" : "width";
    await expect(pane).toHaveCSS(dimension, size + "px");
    const handle = page.getByRole("separator", { name: "Resize " + name });
    await handle.hover();
    const box = (await handle.boundingBox())!;
    await page.mouse.down();
    await page.mouse.move(box.x + box.width / 2 + (name === "Sidebar" ? 30 : -30),
      box.y + box.height / 2 - 30);
    await page.mouse.up();
    await expect(pane).toHaveCSS(dimension, size + 30 + "px");
    const toggle = page.getByLabel("Toggle " + name.toLowerCase(), { exact: true });
    await toggle.click();
    await expect(pane).toBeHidden();
    await toggle.click();
    await expect(pane).toHaveCSS(dimension, size + 30 + "px");
  }
  await page.setViewportSize({ width: 390, height: 700 });
  await expect(page.getByRole("complementary")).toHaveCount(0);
  await expect(page.getByLabel("Viewport")).toHaveCSS("width", "346px");
  await page.getByLabel("Toggle sidebar").click();
  await expect(page.getByLabel("Sidebar", { exact: true })).toBeVisible();
  await page.getByLabel("Toggle inspector").click();
  await expect(page.getByRole("complementary")).toHaveCount(1);
  await expect(page.getByLabel("Inspector", { exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.body.scrollWidth)).toBe(390);
});

test("search, run, switch drafts and cancel discard", async ({ page }) => {
  await page.getByLabel("Keyboard shortcuts").click();
  await page.getByLabel("Search commands").fill("ctrl+alt+n");
  await page.keyboard.press("Enter");
  await page.getByLabel("Draft").fill("Keep this");
  await page.getByLabel("Selection").selectOption("Outputs");
  await page.getByLabel("Zoom in").click();
  await page.getByLabel("Viewport").press("ArrowDown");
  await page.keyboard.press("Control+k");
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByLabel("Search commands")).toBeFocused();
  await page.keyboard.type("new workflow");
  await page.keyboard.press("Enter");
  await expect(page.getByLabel("Draft")).toHaveValue("");
  await page.getByRole("tab", { name: /Untitled 1/ }).click();
  await expect(page.getByLabel("Unsaved")).toBeVisible();
  await page.getByLabel("Close Untitled 1").click();
  await dialog.getByText("Cancel").click();
  await expect(page.getByLabel("Close Untitled 1")).toBeFocused();
  await expect(page.getByLabel("Draft")).toHaveValue("Keep this");
  await expect(page.getByLabel("Selection")).toHaveValue("Outputs");
  await expect(page.locator("footer")).toContainText("0, 10 · 110%");
});
