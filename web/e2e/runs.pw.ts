import { expect, test } from "@playwright/test";
test.use({ viewport: { width: 1440, height: 900 } });
test("saved run, parallel progress, replay, cancellation and untouched editor", async ({
  page,
}) => {
  const instanceId = "567d939b-53d3-40d0-a479-0547b3d1624c";
  const path = "workflows/example/run.yaml";
  const content = JSON.stringify({
    name: "Report",
    root: {
      input: {
        type: "object",
        required: ["topic"],
        properties: { topic: { type: "string" } },
      },
      output: { type: "object" },
      publish: {},
      start: "test",
      nodes: ["test", "review"].map((id) => ({
        id,
        action: { type: "human", prompt: id },
      })),
    },
  });
  const workflow = {
    projectId: "demo",
    workflowId: Buffer.from(path).toString("base64url"),
    version: 2,
    path,
  };
  const run = {
    runId: "r1",
    workflow,
    status: "running",
    nodes: { test: "running", review: "running" },
    eventPosition: 1,
    waitReasons: {},
  };
  const requests: unknown[] = [];
  const cursors: string[] = [];
  let reads = 0;
  await page.route("**/api/v1/health", (r) =>
    r.fulfill({ json: { status: "ok" } }),
  );
  await page.route("**/api/v1/projects", (r) =>
    r.fulfill({ json: [{ instanceId, path: "/demo" }] }),
  );
  await page.route("**/files", (r) =>
    r.fulfill({ json: [{ path, kind: "workflow" }] }),
  );
  await page.route("**/file?*", (r) =>
    r.fulfill({ json: { content, version: "0000000000001" + "0".repeat(51) } }),
  );
  await page.route("**/api/v1/runs", (r) =>
    r.fulfill({ json: requests.length ? [run] : [] }),
  );
  await page.route("**/workflows/" + workflow.workflowId + "/runs", (r) => {
    requests.push(r.request().postDataJSON());
    return r.fulfill({ status: 201, json: run });
  });
  await page.route("**/runs/r1", (r) => {
    reads++;
    return r.fulfill({ json: run });
  });
  await page.route("**/runs/r1/events", async (r) => {
    cursors.push(r.request().headers()["last-event-id"]);
    if (cursors.length === 1) return r.abort();
    if (cursors.length === 2) {
      run.nodes.review = "waiting";
      run.eventPosition = 2;
      run.waitReasons = { review: "Approval required" };
    }
    const event =
      "id: 2\ndata: " +
      JSON.stringify({
        runId: "r1",
        eventId: 2,
        type: "node",
        version: 1,
        payload: {},
      }) +
      "\n\n";
    return r.fulfill({ contentType: "text/event-stream", body: event + event });
  });
  await page.route("**/runs/r1/cancel", (r) => {
    run.status = "cancelled";
    run.eventPosition = 3;
    run.nodes = { test: "cancelled", review: "cancelled" };
    run.waitReasons = {};
    return r.fulfill({ status: 202, json: run });
  });
  await page.goto("/");
  await page.getByLabel("Project", { exact: true }).selectOption(instanceId);
  await page.getByRole("button", { name: path, exact: true }).click();
  await page.getByText("Add node").click();
  await page.getByRole("button", { name: "Command", exact: true }).click();
  await page.getByLabel("Zoom in").click();
  const position = await page.locator("footer").innerText();
  await page.getByText("Run workflow", { exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByText("Start run").click();
  await expect(dialog.getByRole("alert")).toContainText("topic");
  expect(requests).toHaveLength(0);
  await dialog.getByLabel("Input JSON").fill('{"topic":"release"}');
  await dialog.getByText("Start run").click();
  const monitor = page.getByLabel("Run monitor");
  await expect(monitor).toContainText("2 running");
  expect(requests).toEqual([{ version: 2, input: { topic: "release" } }]);
  await expect(monitor).not.toContainText("command1");
  await expect(monitor).toContainText("Approval required");
  expect(cursors.slice(0, 2)).toEqual(["1", "1"]);
  expect(reads).toBe(3);
  await expect.poll(() => cursors[2]).toBe("2");
  await monitor.getByText("Cancel run").click();
  await expect(monitor).toContainText("cancelled");
  await page.getByLabel("Close Run · r1").click();
  await expect(page.locator('[data-id="command1"]')).toBeVisible();
  await expect(page.getByLabel("Unsaved")).toBeVisible();
  expect(await page.locator("footer").innerText()).toBe(position);
  await page.getByRole("button", { name: /r1 · cancelled/ }).click();
  await expect(monitor).toContainText("Finished");
  await expect(monitor.getByText("Cancel run")).toHaveCount(0);
  await expect(monitor.getByRole("button", { name: /review/ })).toBeVisible();
});
