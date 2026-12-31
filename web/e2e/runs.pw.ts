import { expect, test } from "@playwright/test";
test.use({ viewport: { width: 1440, height: 900 } });
test("saved run, parallel progress, replay, cancellation and untouched editor", async ({
  page,
}) => {
  const instanceId = "567d939b-53d3-40d0-a479-0547b3d1624c";
  const path = "workflows/example/run.yaml";
  const content = JSON.stringify({
    name: "Report",
    max_parallel: 2,
    root: {
      input: {
        type: "object",
        required: ["topic"],
        properties: { topic: { type: "string" } },
      },
      output: { type: "object" },
      publish: {},
      start: "prepare",
      edges: ["test", "review"].map((to) => ({ from: "prepare", to })),
      nodes: ["prepare", "test", "review"].map((id) => ({
        id,
        action: { type: "command", command: "echo", args: [id] },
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
    nodes: { "r1/1": "succeeded", "r1/2": "running", "r1/3": "running" },
    eventPosition: 1,
  };
  const requests: unknown[] = [];
  const cursors: string[] = [];
  await page.route("**/navigation/" + instanceId + "**", (r) =>
    r.fulfill({
      json: [
        {
          kind: "Run",
          id: "r1",
          name: "Report",
          notice: "Approval",
          approvalId: "r1/3",
        },
      ],
    }),
  );
  let reads = 0;
  await page.route("**/api/v1/health", (r) =>
    r.fulfill({ json: { status: "ok" } }),
  );
  await page.route("**/api/v1/projects", (r) =>
    r.fulfill({ status: 403, json: { code: "forbidden" } }),
  );
  await page.route("**/api/v1/session", (r) => {
    expect(r.request().headers().authorization).toBe("Bearer local-test");
    return r.fulfill({ json: { csrfToken: "test-csrf" } });
  });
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
    expect(r.request().headers()["x-csrf-token"]).toBe("test-csrf");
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
      // Simulate an approval notice independently of the command executor.
      run.nodes["r1/3"] = "waiting";
      run.eventPosition = 2;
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
    run.nodes = {
      "r1/1": "succeeded",
      "r1/2": "cancelled",
      "r1/3": "cancelled",
    };
    return r.fulfill({ status: 202, json: run });
  });
  await page.goto("/");
  await page.getByText("Connect to daemon").click();
  await page.getByLabel("Instance ID").fill(instanceId);
  await page.getByLabel("Local token").fill("local-test");
  await page.getByRole("button", { name: "Connect", exact: true }).click();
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
