import { z } from "zod";
import { readRunEvents } from "../../api/events";
import {
  cancelRun,
  createSession,
  getRun,
  listRuns,
  startRun,
} from "../../generated/client";
import { getRun200Response } from "../../generated/schemas";

const snapshot = getRun200Response.extend({
  waitReasons: z.record(z.string()).optional(),
});
export type Snapshot = z.infer<typeof snapshot>;
export const finished = (s: string) =>
  ["failed", "succeeded", "cancelled", "canceled"].includes(s);
let csrf = "";
export async function authenticate(token: string) {
  const r = await createSession({
    headers: { Authorization: "Bearer " + token },
    redirect: "error",
  });
  if (r.status !== 200) throw Error("Session unavailable");
  csrf = z.object({ csrfToken: z.string() }).parse(r.data).csrfToken;
}
const mutation = () => ({ headers: { "X-CSRF-Token": csrf } });
export async function start(
  path: string,
  hash: string,
  input: Record<string, unknown>,
) {
  // Match workflowInfo in the daemon.
  const id = btoa(
    Array.from(new TextEncoder().encode(path), (b) =>
      String.fromCharCode(b),
    ).join(""),
  )
    .replaceAll("+", "-")
    .replaceAll("/", "_")
    .replace(/=+$/, "");
  const version = savedVersion(hash);
  const r = await startRun(id, { version, input }, mutation());
  if (r.status === 409)
    throw Error("Saved version changed. Reload the workflow.");
  if (r.status !== 201) throw Error("Run rejected (HTTP " + r.status + ").");
  return snapshot.parse(r.data);
}
export function savedVersion(hash: string) {
  return Number.parseInt(hash.slice(0, 13), 16) + 1;
}
export async function cancel(id: string) {
  const r = await cancelRun(id, mutation());
  if (r.status !== 202) throw Error("Cancellation rejected");
  return snapshot.parse(r.data);
}
export async function history(signal: AbortSignal) {
  const r = await listRuns({ signal, cache: "no-store" });
  if (r.status !== 200) throw Error("History unavailable");
  return snapshot.array().parse(r.data);
}
export async function follow(
  id: string,
  signal: AbortSignal,
  show: (run: Snapshot) => void,
  connection: (message: string) => void,
) {
  let position = -1;
  async function refresh(minimum = position) {
    const r = await getRun(id, { signal, cache: "no-store" });
    if (r.status !== 200) throw Error("Snapshot unavailable");
    const run = snapshot.parse(r.data);
    if (run.runId !== id || run.eventPosition < minimum)
      throw Error("Stale snapshot");
    if (signal.aborted) return true;
    if (run.eventPosition > position) show(run);
    position = run.eventPosition;
    return finished(run.status);
  }
  while (!signal.aborted) {
    try {
      if (await refresh()) {
        connection("");
        return;
      }
      const response = await fetch("/api/v1/runs/" + id + "/events", {
        signal,
        headers: {
          Accept: "text/event-stream",
          "Last-Event-ID": String(position),
        },
      });
      const reader = readRunEvents(response, id).getReader();
      try {
        connection("Live");
        while (!signal.aborted) {
          const { done, value } = await reader.read();
          if (done) break;
          if (value.eventId <= position) continue;
          // Atomic snapshots also cover gaps and concurrent changes.
          if (await refresh(value.eventId)) {
            connection("");
            return;
          }
        }
      } finally {
        await reader.cancel().catch(() => {});
      }
    } catch {
      if (signal.aborted) return;
    }
    if (signal.aborted) return;
    connection("Reconnecting…");
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
}
