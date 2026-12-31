import { test, expect } from "@playwright/test";
import { readFile } from "node:fs/promises";
test.use({ viewport: { width: 1440, height: 900 } });
const uuid = (n: number) =>
  "567d939b-53d3-40d0-a479-" + String(n).padStart(12, "0");
const runId = uuid(1);
const report = "# Report\n<script>window.executed=true</script>";
const items = [2, 3, 4, 5, 6].map((n) => ({
  id: uuid(n),
  name: "report.md",
  mediaType: n === 3 ? "text/html" : "text/markdown",
  size: Buffer.byteLength(report),
  runId: n === 6 ? uuid(7) : runId,
  nodeRunId: "run/1",
  inputIds: n === 2 ? [uuid(3), uuid(6)] : [],
}));
test.beforeEach(async ({ page }) => {
  await page.addInitScript(
    (id) => sessionStorage.setItem("amida:instance", id),
    uuid(9),
  );
  const run = {
    runId,
    workflow: { workflowId: "report", projectId: "demo", version: 1 },
    status: "succeeded",
    eventPosition: 2,
    nodes: Object.fromEntries(
      Array.from({ length: 30 }, (_, i) => ["run/" + i, "succeeded"]),
    ),
  };
  await page.route("**/api/v1/health", (r) =>
    r.fulfill({ json: { status: "ok" } }),
  );
  await page.route("**/api/v1/projects", (r) => r.fulfill({ json: [] }));
  await page.route("**/files", (r) => r.fulfill({ json: [] }));
  await page.route("**/api/v1/runs", (r) => r.fulfill({ json: [run] }));
  await page.route("**/runs/" + runId, (r) => r.fulfill({ json: run }));
  await page.route("**/api/v1/artifacts", (r) => r.fulfill({ json: items }));
  for (const item of items) {
    const path = "**/api/v1/artifacts/" + item.id;
    await page.route(path, (r) =>
      item.id === uuid(4)
        ? r.fulfill({ status: 404, json: { code: "missing" } })
        : r.fulfill({ json: item }),
    );
    await page.route(path + "/content", (r) =>
      item.id === uuid(5)
        ? r.fulfill({ status: 403, json: { code: "forbidden" } })
        : r.fulfill({ body: report, contentType: "text/html" }),
    );
  }
  await page.route("**/api/v1/codex", (r) =>
    r.fulfill({ json: { state: "ready" } }),
  );
  await page.goto("/");
  await page.getByRole("button", { name: /report · .*succeeded/ }).click();
  await expect(page.getByLabel("Run monitor")).toContainText("Finished");
});
test("run-scoped report, distinct IDs, position and provenance", async ({
  page,
}) => {
  const list = page.getByLabel("Run artifacts");
  await expect(list.getByRole("button")).toHaveCount(4);
  await expect(list).not.toContainText(uuid(6));
  const scroll = page.getByLabel("Run monitor").locator("..");
  await scroll.evaluate((el) => (el.scrollTop = 240));
  await list.getByText(uuid(2)).click();
  await expect(page.locator("article pre")).toHaveText(report);
  await expect(page.locator("article script")).toHaveCount(0);
  await expect(page.getByLabel("Artifact metadata")).toContainText(
    Buffer.byteLength(report) + " bytes",
  );
  await page.getByRole("tab", { name: /Run ·/ }).click();
  await expect(scroll).toHaveJSProperty("scrollTop", 240);
  await page.getByRole("tab", { name: /Artifact ·/ }).click();
  await page.getByLabel("Artifact metadata").getByText(uuid(3)).click();
  await expect(page.getByText(/Preview unavailable/)).toBeVisible();
  await page.getByRole("button", { name: "run/1", exact: true }).click();
  await expect(
    page.getByLabel("Run monitor").locator("[aria-current=true]"),
  ).toBeFocused();
  await expect(page.getByText("Selected node · run/1")).toBeVisible();
});
test("the sidebar follows input artifacts across runs and tab switches", async ({
  page,
}) => {
  const list = page.getByLabel("Run artifacts");
  await list.getByText(uuid(2)).click();
  await page.getByLabel("Artifact metadata").getByText(uuid(6)).click();
  await expect(list.getByRole("button")).toHaveCount(1);
  await expect(list).toContainText(uuid(6));
  await page.getByRole("tab", { name: "Artifact · report.md" }).click();
  await expect(list.getByRole("button")).toHaveCount(4);
  await expect(list).not.toContainText(uuid(6));
});
test("unsupported HTML is downloaded as inert bytes only on request", async ({
  page,
}) => {
  let reads = 0;
  page.on("request", (r) => {
    if (r.url().endsWith("/content")) reads++;
  });
  const list = page.getByLabel("Run artifacts");
  await list.getByText(uuid(2)).click();
  await expect(page.locator("article pre")).toHaveText(report);
  await list.getByText(uuid(3)).click();
  await expect(page.getByText(/Preview unavailable/)).toBeVisible();
  await expect(
    page.getByRole("tab", { name: "Artifact · report.md" }),
  ).toHaveCount(2);
  expect(reads).toBe(1);
  const saved = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download", exact: true }).click();
  const file = await saved;
  expect(file.suggestedFilename()).toBe("report.md.bin");
  expect(await readFile(await file.path(), "utf8")).toBe(report);
  expect(await page.evaluate(() => "executed" in window)).toBe(false);
  expect(reads).toBe(2);
});
test("missing metadata and forbidden content clear the previous report", async ({
  page,
}) => {
  const list = page.getByLabel("Run artifacts");
  await list.getByText(uuid(2)).click();
  await expect(page.locator("article pre")).toHaveText(report);
  await list.getByText(uuid(4)).click();
  await expect(page.getByText("Artifact not found.")).toBeVisible();
  await list.getByText(uuid(5)).click();
  await expect(page.getByText("Access denied.")).toBeVisible();
  await expect(page.locator("article pre")).toHaveCount(0);
});
