import { expect, test } from "@playwright/test";

const project = {
  projectId: "22222222-2222-4222-8222-222222222222",
  instanceId: "11111111-1111-4111-8111-111111111111",
  path: "/local/demo", trusted: false, settings: { model: "missing", effort: "high" },
};

test("create, trust, configure and revisit a project without exposing secrets", async ({ page }) => {
  let saved: typeof project | undefined;
  let disconnected = false;
  let secret = false;
  await page.route("**/api/v1/**", async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname.slice(8);
    const json = (json: unknown) => route.fulfill({ json });
    if (path === "health") return json({ status: "ok" });
    if (path === "codex") return json({
      state: disconnected ? "disconnected" : "ready", authenticated: true, requiresAuth: false,
      models: [{ id: "supported", efforts: ["low"] }],
    });
    if (path === "projects/register") return route.fulfill({ status: 400 });
    if (path === "projects") {
      if (req.method() === "GET") return json(saved ? [saved] : []);
      expect(req.postDataJSON()).toEqual({ path: project.path });
      return json(saved = project);
    }
    const prefix = "projects/" + project.instanceId + "/";
    if (path === prefix + "reopen") return json(saved);
    if (path === prefix + "trust") return json(saved = { ...saved!, ...req.postDataJSON() });
    if (path === prefix + "settings") {
      if (disconnected) return route.fulfill({ status: 500 });
      return json(saved = { ...saved!, settings: req.postDataJSON() });
    }
    if (path === prefix + "secrets") return json(secret ? [{ name: "TOKEN", value: "stored-marker" }] : []);
    if (path === prefix + "secrets/TOKEN") {
      secret = req.method() === "PUT";
      return route.fulfill({ status: 204 });
    }
    return route.abort();
  });
  await page.goto("/");
  const click = (name: string) => page.getByRole("button", { name, exact: true }).click();
  await click("Open project");
  await page.getByLabel("Local directory").fill("/bad");
  await click("Open");
  await expect(page.getByRole("alert")).toContainText("Check the directory");
  await click("Cancel");
  await click("Create project");
  await page.getByLabel("Local directory").fill(project.path);
  await click("Create");
  await expect(page.getByText(/Untrusted/)).toBeVisible();
  await expect(page.getByText(/Model or effort unavailable/)).toBeVisible();
  await click("Trust this project");
  await expect(page.getByText("Trusted", { exact: true })).toBeVisible();
  await page.getByLabel("Default model").selectOption("supported");
  await page.getByLabel("Reasoning effort").selectOption("low");
  await click("Save defaults");
  await page.getByLabel("Reference name").fill("TOKEN");
  await page.getByLabel("New secret value").fill("private-marker");
  await click("Save secret");
  await expect(page.getByLabel("New secret value")).toHaveValue("");
  await expect(page.getByText("TOKEN", { exact: true })).toBeVisible();
  await page.reload();
  await click(project.path);
  await expect(page.getByLabel("Reasoning effort")).toHaveValue("low");
  await expect(page.getByText("TOKEN", { exact: true })).toBeVisible();
  expect(await page.content()).not.toMatch(/stored-marker|private-marker/);
  page.once("dialog", dialog => dialog.accept());
  await click("Remove TOKEN");
  await expect(page.getByText("TOKEN", { exact: true })).toHaveCount(0);
  disconnected = true;
  await click("Refresh status");
  await expect(page.getByRole("heading", { name: "Codex disconnected" })).toBeVisible();
  await page.getByLabel("Default model").selectOption("");
  await click("Save defaults");
  await expect(page.getByText(/Could not save/)).toBeVisible();
  await click("New workflow");
  await expect(page.getByLabel("Draft")).toBeEditable();
});
