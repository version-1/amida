import { expect, test, type Page } from "@playwright/test";
test.use({ viewport: { width: 1440, height: 900 } });
const human = {
  requestId: "aeaafc41-720e-4777-87b1-e9235bd46d25",
  nodeId: "review",
  prompt: "Publish report?",
};
const turn = { ...human, threadId: "thread1", turnId: "turn1" };
const approval = { ...turn, kind: "approval", choices: ["Accept", "Decline"] };
const recovery = {
  ...turn,
  kind: "recovery",
  log: "Turn interrupted",
  diff: "+ report",
  history: "Write file",
};
async function open(
  page: Page,
  item:
    | typeof human
    | (typeof recovery & { stopped: boolean; inputUnavailable?: boolean }),
  status: number | (() => Promise<number>) = 204,
) {
  const deadline = new Date(Date.now() + 60000).toISOString();
  const state = { pending: true, offline: false, posts: [] as unknown[] };
  const run = {
    runId: "r1",
    workflow: { projectId: "demo", workflowId: "flow", version: 1 },
    status: "running",
    nodes: {
      ...(item === human ? { other: "waiting_recovery" } : {}),
      review:
        item === approval
          ? "waiting_approval"
          : "kind" in item && item.kind === "recovery"
            ? "waiting_recovery"
            : "waiting",
    },
    eventPosition: 1,
  };
  await page.addInitScript(() => {
    const original = window.fetch;
    window.fetch = (input, init) => {
      if (!String(input).endsWith("/runs/r1/events"))
        return original(input, init);
      const stream = new ReadableStream({
        start(controller) {
          window.addEventListener(
            "resume-run",
            () =>
              controller.enqueue(
                new TextEncoder().encode(
                  'id: 2\ndata: {"runId":"r1","eventId":2,"type":"node","version":1,"payload":{}}\n\n',
                ),
              ),
            { once: true },
          );
        },
      });
      return Promise.resolve(
        new Response(stream, {
          headers: { "Content-Type": "text/event-stream" },
        }),
      );
    };
  });
  await page.route("**/api/v1/**", (r) => {
    const path = new URL(r.request().url()).pathname;
    if (path.endsWith("/projects"))
      return r.fulfill({ status: 403, json: { code: "forbidden" } });
    if (path.endsWith("/health")) return r.fulfill({ json: { status: "ok" } });
    if (path.endsWith("/session"))
      return r.fulfill({ json: { csrfToken: "csrf" } });
    if (path.endsWith("/runs")) return r.fulfill({ json: [run] });
    if (path.endsWith("/runs/r1")) return r.fulfill({ json: run });
    if (path === "/api/v1/approvals")
      return state.offline
        ? r.abort()
        : r.fulfill({
            json:
              state.pending && item === approval
                ? [
                    {
                      ...approval,
                      id: item.requestId,
                      projectId: "demo",
                      runId: "r1",
                      method: "command",
                      operation: { command: "publish" },
                      deadline: deadline,
                      status: "waiting_approval",
                    },
                  ]
                : [],
          });
    const attempts = "/api/v1/runs/r1/history/attempts";
    if (path === attempts) {
      if (item === human) return r.fulfill({ status: 404 });
      return r.fulfill({
        json: [
          {
            attemptId: item.requestId,
            nodeRunId: item.nodeId,
            status: "waiting_recovery",
          },
        ],
      });
    }
    if ("stopped" in item && r.request().method() === "GET") {
      if (path === attempts + "/" + item.requestId + "/log" && !item.log)
        return r.abort();
      if (path === attempts + "/" + item.requestId + "/log")
        return r.fulfill({
          body: JSON.stringify({ message: item.log }),
          contentType: "application/x-ndjson",
        });
      if (path === "/api/v1/runs/r1/recovery/" + item.requestId)
        return state.pending
          ? r.fulfill({
              json: {
                attemptId: item.requestId,
                threadId: item.threadId,
                turnId: item.turnId,
                history: [item.history],
                diff: item.diff,
                stopped: item.stopped,
                inputUnavailable: item.inputUnavailable,
              },
            })
          : r.fulfill({ status: 404 });
    }
    if (path.endsWith("/approvals"))
      return state.offline
        ? r.abort()
        : r.fulfill({
            json: state.pending && item !== approval ? [item] : [],
          });
    if (path.endsWith("/" + item.requestId)) {
      expect(r.request().headers()["x-csrf-token"]).toBe("csrf");
      state.posts.push(r.request().postDataJSON());
      state.pending = false;
      expect(path).toBe(
        (item === approval ? "/api/v1" : "/api/v1/runs/r1") +
          ("kind" in item && item.kind === "recovery"
            ? "/recovery/"
            : "/approvals/") +
          item.requestId,
      );
      return typeof status === "number"
        ? r.fulfill({ status })
        : status().then((code) => r.fulfill({ status: code }));
    }
    return r.fulfill({ json: [] });
  });
  await page.goto("/");
  await page.getByText("Connect to daemon").click();
  await page
    .getByLabel("Instance ID")
    .fill("567d939b-53d3-40d0-a479-0547b3d1624c");
  await page.getByLabel("Local token").fill("test");
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await page.getByRole("button", { name: /r1 · running/ }).click();
  const trigger = page.getByLabel("Pending requests").getByRole("button");
  await trigger.click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  return {
    state,
    trigger,
    dialog,
    async resume() {
      run.nodes.review = "running";
      run.eventPosition++;
      await page.evaluate(() => window.dispatchEvent(new Event("resume-run")));
      await expect(page.getByLabel("Run monitor")).toContainText("1 running");
    },
  };
}
test("close preserves pending input, restores focus and requires a boolean", async ({
  page,
}) => {
  const { state, trigger, dialog, resume } = await open(page, human);
  await page.keyboard.press("Escape");
  await expect(trigger).toBeFocused();
  await trigger.click();
  await dialog.getByText("Submit").click();
  await expect(dialog.locator("select:invalid")).toBeVisible();
  expect(state.posts).toEqual([]);
  await dialog.getByLabel("Decision").selectOption("false");
  await dialog.getByText("Submit").click();
  await expect(dialog).toBeHidden();
  expect(state.posts).toEqual([{ approved: false }]);
  await resume();
});
test("R07 preserves text constraints across reconnect and submits once", async ({
  page,
}) => {
  const item = {
    ...human,
    prompt: "Name?",
    input: { type: "text", maxLength: 3 },
  };
  const { state, dialog, trigger } = await open(page, item);
  const field = dialog.getByRole("textbox", { name: /Answer/ });
  const submit = dialog.getByText("Submit");
  await expect(dialog.getByLabel("Decision")).toHaveCount(0);
  for (const text of ["", "　 ", "abcd"]) {
    await field.fill(text);
    await expect(submit).toBeDisabled();
  }
  expect(state.posts).toEqual([]);
  await field.fill("🍎東京");
  await expect(submit).toBeEnabled();
  state.offline = true;
  await expect(submit).toBeDisabled();
  state.offline = false;
  await expect(submit).toBeEnabled();
  await expect(field).toHaveValue("🍎東京");
  await submit.click();
  await expect(dialog).toBeHidden();
  await expect(trigger).toHaveCount(0);
  expect(state.posts).toEqual([{ value: "🍎東京" }]);
});
test("only offered choices, disconnected client cannot decline until refreshed", async ({
  page,
}) => {
  const { state, dialog } = await open(page, approval, 202);
  await expect(dialog.getByRole("button")).toHaveText([
    "Close",
    "Accept",
    "Decline",
  ]);
  state.offline = true;
  await expect(dialog.getByText("Decline")).toBeDisabled();
  state.offline = false;
  await dialog.getByText("Decline").click();
  await expect(dialog).toBeHidden();
  expect(state.posts).toEqual([{ decision: "Decline" }]);
});
test("two clients race for the same request", async ({ page, context }) => {
  const second = await context.newPage();
  let release!: () => void;
  const arrived = new Promise<void>((resolve) => {
    release = resolve;
  });
  let count = 0;
  async function race() {
    if (++count === 1) {
      await arrived;
      return 202;
    }
    release();
    return 409;
  }
  const [first, other] = await Promise.all([
    open(page, approval, race),
    open(second, approval, race),
  ]);
  await Promise.all([
    first.dialog.getByText("Accept").click(),
    other.dialog.getByText("Decline").click(),
  ]);
  await expect(first.dialog).toBeHidden();
  await expect(other.dialog).toBeHidden();
  const messages = await Promise.all(
    [page, second].map((p) => p.getByLabel("Pending requests").innerText()),
  );
  expect(messages.sort()).toEqual([
    "Request expired or resolved elsewhere.",
    "Response recorded.",
  ]);
  expect(count).toBe(2);
});
test("concurrent answer wins and conflict is final", async ({ page }) => {
  const { state, dialog } = await open(page, approval, 409);
  await dialog.getByText("Accept").click();
  await expect(page.getByText(/resolved elsewhere/)).toBeVisible();
  await expect(dialog).toBeHidden();
  expect(state.posts).toHaveLength(1);
});
for (const reason of ["remote", "deadline"]) {
  test(reason + " invalidates an open request", async ({ page }) => {
    const item = {
      ...human,
      deadline: new Date(Date.now() + 60000).toISOString(),
    };
    const { state, dialog } = await open(page, item);
    if (reason === "remote") state.pending = false;
    else item.deadline = new Date(0).toISOString();
    await expect(dialog).toBeHidden();
    expect(state.posts).toEqual([]);
  });
}
test("unavailable log does not block recovery", async ({ page }) => {
  const { dialog, state } = await open(
    page,
    { ...recovery, log: "", stopped: false },
    202,
  );
  await expect(dialog.getByText("Unavailable", { exact: true })).toBeVisible();
  await dialog.getByRole("button", { name: "Fail" }).click();
  await expect(dialog).toBeHidden();
  expect(state.posts).toEqual([{ decision: "fail" }]);
});
test("unknown turn cannot retry and a stale history entry cannot reopen it", async ({
  page,
}) => {
  const { state, dialog, trigger } = await open(
    page,
    { ...recovery, turnId: "", stopped: true },
    202,
  );
  await expect(dialog.getByRole("button", { name: "Retry" })).toBeDisabled();
  await expect(dialog.getByRole("checkbox")).toHaveCount(0);
  state.pending = false;
  await expect(dialog).toBeHidden();
  await expect(trigger).toHaveCount(0);
  expect(state.posts).toEqual([]);
});
test("a stopped turn without its input cannot retry", async ({ page }) => {
  const { dialog, state } = await open(
    page,
    { ...recovery, stopped: true, inputUnavailable: true },
    202,
  );
  await expect(dialog).toContainText("original input is unavailable");
  await expect(dialog.getByRole("button", { name: "Retry" })).toBeDisabled();
  await expect(dialog.getByRole("checkbox")).toHaveCount(0);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  expect(state.posts).toEqual([{ decision: "cancel" }]);
});
for (const action of ["Retry", "Fail", "Cancel"]) {
  test("recovery " + action, async ({ page }) => {
    const item = { ...recovery, stopped: false };
    const { state, dialog, resume } = await open(page, item, 202);
    for (const text of [item.log, item.diff, item.history])
      await expect(dialog).toContainText(text);
    const retry = dialog.getByRole("button", { name: "Retry" });
    await expect(retry).toBeDisabled();
    if (action === "Retry") {
      item.stopped = true;
      await expect(dialog.getByRole("checkbox")).toBeVisible();
      await expect(retry).toBeDisabled();
      await dialog.getByRole("checkbox").check();
    }
    await dialog.getByRole("button", { name: action }).click();
    await expect(dialog).toBeHidden();
    expect(state.posts).toEqual([{ decision: action.toLowerCase() }]);
    if (action === "Retry") await resume();
  });
}
