import { z } from "zod";
const base = z.object({
  requestId: z.string().uuid(),
  nodeId: z.string().min(1),
  prompt: z.string().min(1),
  deadline: z.string().datetime({ offset: true }).optional(),
});
const turn = base.extend({
  threadId: z.string().min(1),
  turnId: z.string().min(1),
});
const request = z.discriminatedUnion("kind", [
  base
    .extend({
      kind: z.literal("human").optional(),
      input: z
        .object({
          type: z.literal("text"),
          maxLength: z.number().int().min(1).max(1024),
        })
        .strict()
        .optional(),
    })
    .strict(),
  turn.extend({
    kind: z.literal("approval"),
    choices: z.array(z.string().min(1)).nonempty(),
  }),
  turn.extend({
    kind: z.literal("recovery"),
    turnId: z.string(),
    diff: z.string(),
    history: z.string().optional(),
    retryBlocked: z.string(),
  }),
]);
export type Pending = z.infer<typeof request>;
export function validText(value: string, limit: number) {
  return (
    /\P{White_Space}/u.test(value) &&
    !/\p{Surrogate}/u.test(value) &&
    Array.from(value).length <= limit
  );
}
function body(item: Pending, value: string) {
  switch (item.kind) {
    case "approval":
      if (item.choices.includes(value)) return { decision: value };
      break;
    case "recovery":
      if (
        value === "cancel" ||
        value === "fail" ||
        (value === "retry" && !item.retryBlocked)
      )
        return { decision: value };
      break;
    default:
      if (item.input) {
        if (validText(value, item.input.maxLength)) return { value };
        break;
      }
      if (value === "true" || value === "false")
        return { approved: value === "true" };
  }
  throw Error("Invalid response");
}
const approvalPath = "/api/v1/approvals";
const record = z.object({
  id: z.string().uuid(),
  runId: z.string(),
  projectId: z.string(),
  nodeId: z.string(),
  threadId: z.string(),
  turnId: z.string(),
  status: z.string(),
  method: z.string(),
  operation: z.record(z.unknown()),
  choices: z.array(z.string()),
  deadline: z.string(),
});
function path(run: string) {
  if (!/^[\w-]+$/.test(run)) throw Error("Invalid run");
  return `/api/v1/runs/${run}`;
}
function get(url: string, signal: AbortSignal) {
  return fetch(url, {
    signal,
    cache: "no-store",
    redirect: "error",
  });
}
async function read(url: string, signal: AbortSignal): Promise<unknown> {
  const r = await get(url, signal);
  if (!r.ok) throw Error("Requests unavailable");
  return r.json();
}
const attempts = z.array(
  z.object({
    attemptId: z.string().uuid(),
    nodeRunId: z.string().min(1),
    status: z.string(),
  }),
);
const evidence = z.object({
  attemptId: z.string().uuid(),
  threadId: z.string().min(1),
  turnId: z.string(),
  stopped: z.boolean(),
  inputUnavailable: z.boolean().optional(),
  diff: z.string(),
  history: z.array(z.string()),
  decision: z.string().optional(),
});
async function recoveries(run: string, signal: AbortSignal) {
  const root = path(run);
  const history = `${root}/history/attempts`;
  const rows = attempts.parse(await read(history, signal));
  const pending = rows.filter((a) => a.status === "waiting_recovery");
  const items = await Promise.all(
    pending.map(async ({ attemptId, nodeRunId }) => {
      const response = await get(`${root}/recovery/${attemptId}`, signal);
      // A decision may already be recorded while history still shows a wait.
      if (response.status === 404) return;
      if (!response.ok) throw Error("Recovery unavailable");
      const data = evidence.parse(await response.json());
      if (data.attemptId !== attemptId)
        throw Error("Unexpected recovery attempt");
      if (data.decision) return;
      return request.parse({
        kind: "recovery",
        requestId: attemptId,
        nodeId: nodeRunId,
        prompt:
          "The outcome of the previous turn is unknown. Retrying may repeat external changes.",
        threadId: data.threadId,
        turnId: data.turnId,
        retryBlocked: data.inputUnavailable
          ? "Retry unavailable because the original input is unavailable."
          : !data.stopped || !data.turnId
            ? "Retry unavailable until the previous turn is confirmed stopped."
            : "",
        diff: data.diff,
        history: data.history.join("\n"),
      });
    }),
  );
  return items.filter((i) => i !== undefined);
}
export async function attemptLog(
  run: string,
  attempt: string,
  signal: AbortSignal,
) {
  const id = base.shape.requestId.parse(attempt);
  const log = await get(`${path(run)}/history/attempts/${id}/log`, signal);
  return log.ok ? log.text() : "";
}
export type Source = "waiting" | "waiting_approval" | "waiting_recovery";
export async function list(
  run: string,
  project: string,
  source: Source,
  signal: AbortSignal,
) {
  const items: Pending[] = [];
  if (source === "waiting_recovery")
    items.push(...(await recoveries(run, signal)));
  else if (source === "waiting") {
    const data = await read(path(run) + "/approvals", signal);
    for (const item of request.array().parse(data)) {
      if ((item.kind ?? "human") !== "human")
        throw Error("Unexpected request type");
      items.push(item);
    }
  } else
    for (const r of record.array().parse(await read(approvalPath, signal))) {
      if (
        r.runId !== run ||
        r.projectId !== project ||
        r.status !== "waiting_approval"
      )
        continue;
      items.push(
        request.parse({
          ...r,
          kind: "approval",
          requestId: r.id,
          prompt: r.method + "\n" + JSON.stringify(r.operation, null, 2),
        }),
      );
    }
  if (new Set(items.map((i) => i.requestId)).size !== items.length)
    throw Error("Duplicate request");
  return items;
}
export async function respond(
  run: string,
  item: Pending,
  value: string,
  csrf: string,
) {
  const r = await fetch(
    (item.kind === "approval"
      ? approvalPath
      : path(run) + (item.kind === "recovery" ? "/recovery" : "/approvals")) +
      "/" +
      item.requestId,
    {
      method: "POST",
      redirect: "error",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
      body: JSON.stringify(body(item, value)),
    },
  );
  return r.status;
}
