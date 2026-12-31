import { test, expect } from "@playwright/test";

test("Run stays open across conversation, retries and missing logs", async ({
  page,
}) => {
  const instance = "567d939b-53d3-40d0-a479-0547b3d1624c";
  const run = {
    runId: "r1",
    workflow: { projectId: "demo", workflowId: "wf", version: 2 },
    status: "succeeded",
    nodes: { build: "succeeded", check: "failed" },
    eventPosition: 4,
  };
  const at = "2026-01-01T00:00:00Z";
  const attempt = {
    graphRunId: "g",
    nodeRunId: "build",
    threadId: "th",
    turnId: "turn-2",
    generation: 1,
    model: "model",
    effort: "low",
    startedAt: at,
    finishedAt: at,
    status: "succeeded",
    failure: "",
    usage: {
      inputTokens: 0,
      outputTokens: null,
      cachedInputTokens: 0,
      reasoningOutputTokens: 2,
    },
  };
  const output = "x".repeat(50000) + " end of output";
  await page.route("**/api/v1/**", (r) => {
    const path = new URL(r.request().url()).pathname;
    if (path.endsWith("/health")) return r.fulfill({ json: { status: "ok" } });
    if (path.endsWith("/session"))
      return r.fulfill({ json: { csrfToken: "csrf" } });
    if (path.endsWith("/projects"))
      return r.fulfill({ status: 403, json: { code: "forbidden" } });
    if (path.endsWith("/runs")) return r.fulfill({ json: [run] });
    if (path.endsWith("/r1")) return r.fulfill({ json: run });
    if (path.endsWith("/history"))
      return r.fulfill({
        json: [
          { kind: "start", position: 1 },
          {
            kind: "attempt_started",
            position: 2,
            nodeRunId: "build",
            attemptId: "a1",
          },
          {
            kind: "attempt_started",
            position: 3,
            nodeRunId: "build",
            attemptId: "a2",
          },
        ],
      });
    if (path.endsWith("/history/attempts"))
      return r.fulfill({
        json: [
          {
            ...attempt,
            attemptId: "a1",
            turnId: "turn-1",
            status: "failed",
            failure: "timeout",
          },
          { ...attempt, attemptId: "a2" },
          { ...attempt, attemptId: "a3", nodeRunId: "check" },
        ],
      });
    if (path === "/api/v1/runs/r1/history/attempts/a2/log")
      return r.fulfill({
        contentType: "application/x-ndjson",
        body: [
          { at, method: "turn/input", data: [{ text: "prepare" }] },
          {
            at,
            method: "item/completed",
            data: {
              item: { type: "commandExecution", aggregatedOutput: "[MASKED]" },
            },
          },
          {
            at,
            method: "item/completed",
            data: { item: { type: "agentMessage", text: output } },
          },
        ]
          .map((x) => JSON.stringify(x))
          .join("\n"),
      });
    if (path.endsWith("/log"))
      return r.fulfill({ status: 404, json: { message: "private error" } });
    return r.fulfill({ json: [] });
  });
  await page.goto("/");
  await page.getByText("Connect to daemon").click();
  await page.getByLabel("Instance ID").fill(instance);
  await page.getByLabel("Local token").fill("test");
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await page.getByRole("button", { name: /r1 · succeeded/ }).click();
  const monitor = page.getByLabel("Run monitor");
  await monitor
    .getByRole("button", { name: "Inspect build", exact: true })
    .click();
  await expect(monitor.getByRole("tabpanel")).toContainText("end of output");
  await monitor.getByRole("tab", { name: "Conversation" }).click();
  await expect(page.getByRole("tab", { name: "Run · r1" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect(monitor.getByRole("tabpanel")).toContainText("[MASKED]");
  await expect(monitor.getByRole("tabpanel")).toContainText("commandExecution");
  await monitor.getByRole("tab", { name: "Masked log" }).click();
  await expect(monitor.getByRole("tabpanel")).toContainText("turn/input");
  await monitor.getByRole("tab", { name: "Output" }).click();
  await expect(monitor.getByRole("tabpanel")).toContainText("end of output");
  await monitor.getByRole("combobox").selectOption("a1");
  await expect(monitor).toContainText("timeout");
  await expect(monitor).toContainText("Log unavailable");
  await expect(monitor).not.toContainText("private error");
  await expect(monitor.getByLabel("Execution logs")).not.toContainText("a2");
  await monitor
    .getByRole("button", { name: "Inspect check", exact: true })
    .click();
  await expect(monitor.getByRole("combobox")).toHaveValue("a3");
  await expect(monitor).not.toContainText("timeout");
});
