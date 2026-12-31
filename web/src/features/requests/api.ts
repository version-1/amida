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
  base.extend({ kind: z.literal("human").optional() }).strict(),
  turn.extend({
    kind: z.literal("approval"),
    choices: z.array(z.string().min(1)).nonempty(),
  }),
  turn.extend({
    kind: z.literal("recovery"),
    log: z.string(),
    diff: z.string(),
    history: z.string().optional(),
    stopped: z.boolean().default(false),
  }),
]);
export type Pending = z.infer<typeof request>;
function body(item: Pending, value: string) {
  switch (item.kind) {
    case "approval":
      if (item.choices.includes(value)) return { decision: value };
      break;
    case "recovery":
      if (
        value === "cancel" ||
        value === "fail" ||
        (value === "retry" && item.stopped)
      )
        return { action: value };
      break;
    default:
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
function path(run: string, recovery = false) {
  if (!/^[\w-]+$/.test(run)) throw Error("Invalid run");
  return "/api/v1/runs/" + run + (recovery ? "/recoveries" : "/approvals");
}
async function read(url: string, signal: AbortSignal): Promise<unknown> {
  const r = await fetch(url, {
    signal,
    cache: "no-store",
    redirect: "error",
  });
  if (!r.ok) throw Error("Requests unavailable");
  return r.json();
}
export async function list(
  run: string,
  project: string,
  sources: { approval: boolean; human: boolean; recovery: boolean },
  signal: AbortSignal,
) {
  const [human, records, recoveries] = await Promise.all([
    sources.human ? read(path(run), signal) : [],
    sources.approval ? read(approvalPath, signal) : [],
    sources.recovery ? read(path(run, true), signal) : [],
  ]);
  const items = request.array().parse(human);
  if (items.some((i) => i.kind && i.kind !== "human"))
    throw Error("Invalid human request source");
  for (const item of request.array().parse(recoveries)) {
    if (item.kind !== "recovery") throw Error("Invalid recovery source");
    items.push(item);
  }
  for (const r of record.array().parse(records)) {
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
      : path(run, item.kind === "recovery")) +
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
