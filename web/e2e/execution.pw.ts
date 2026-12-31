import { test, expect } from "@playwright/test";
import { readFileSync } from "node:fs";
import { parse } from "yaml";

test("edit a branching workflow, save and fetch the execution settings again", async ({ page }) => {
  const instanceId = "567d939b-53d3-40d0-a479-0547b3d1624c";
  const path = "workflows/review.yaml";
  let content = readFileSync("../schemas/test/review.yaml", "utf8").replace(
    "type: agent",
    "type: agent\n        reasoning_effort: medium",
  );
  let version = "a";
  await page.route("**/api/v1/health", (r) => r.fulfill({ json: { status: "ok" } }));
  await page.route("**/api/v1/projects", (r) =>
    r.fulfill({
      json: [
        {
          instanceId,
          projectId: instanceId,
          path: "/demo",
          trusted: true,
          settings: { model: "demo", effort: "medium" },
        },
      ],
    }),
  );
  await page.route("**/api/v1/codex", (r) =>
    r.fulfill({
      json: {
        state: "ready",
        generation: 1,
        authenticated: true,
        requiresAuth: false,
        models: [{ id: "demo", efforts: ["medium", "high"] }],
      },
    }),
  );
  await page.route("**/files", (r) => r.fulfill({ json: [{ path, kind: "workflow" }] }));
  await page.route("**/file?*", (r) => {
    if (r.request().method() === "PUT") {
      content = r.request().postDataJSON().content;
      version = "b";
    }
    return r.fulfill({ json: { content, version: version.repeat(64) } });
  });
  await page.goto("/");
  await page.getByLabel("Project", { exact: true }).selectOption(instanceId);
  await page.getByRole("button", { name: path }).click();
  const select = page.getByRole("combobox", { name: "Execution target" });
  await select.selectOption("write");
  const effort = page.getByLabel("Reasoning effort");
  await expect(effort).toHaveValue("medium");
  await effort.selectOption("high");
  await select.selectOption("check");
  await expect(page.getByLabel("On failure")).toHaveValue("stop_branch");
  await page.getByLabel("Node timeout (ms)").fill("0");
  const save = page.getByRole("button", { name: "Save", exact: true });
  await expect(save).toBeDisabled();
  await page.getByLabel("Node timeout (ms)").fill("500");
  await select.selectOption("notify");
  await page.getByLabel("Method").selectOption("PUT");
  await select.selectOption("approve");
  await page.getByLabel("Join type").selectOption("any");
  await select.selectOption("archive");
  await page.getByRole("combobox", { name: "Workspace" }).selectOption("isolated");
  await select.selectOption("write → check (#1)");
  await expect(page.getByLabel("Trigger")).toHaveValue("success");
  await page.getByLabel("Trigger").selectOption("failure");
  await save.click();
  await expect(page.getByLabel("Unsaved")).toHaveCount(0);
  const { nodes, edges } = parse(content).root;
  expect(nodes[1].timeout_ms).toBe(500);
  expect(nodes[2].action.method).toBe("PUT");
  expect(nodes[3].join.type).toBe("any");
  expect(nodes[4].action.workspace).toBe("isolated");
  expect(edges[0].trigger).toBe("failure");
  await page.reload();
  await page.getByRole("button", { name: path }).click();
  await select.selectOption("write");
  await expect(effort).toHaveValue("high");
});
