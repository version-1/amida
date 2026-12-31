import { z } from "zod";
import { getRunHistory } from "../../generated/client";
import { getRunHistory200Response } from "../../generated/schemas";

// #286 exposes only attributed counters. Never fill gaps from thread totals.
const count = z.number().int().nonnegative().nullable();
const attempt = z.object({
  attemptId: z.string().min(1),
  nodeRunId: z.string(),
  graphRunId: z.string(),
  threadId: z.string(),
  turnId: z.string(),
  generation: z.number().int(),
  model: z.string(),
  effort: z.string(),
  startedAt: z.string(),
  finishedAt: z.string().nullable(),
  status: z.string(),
  failure: z.string(),
  usage: z.object({
    inputTokens: count,
    outputTokens: count,
    cachedInputTokens: count,
    reasoningOutputTokens: count,
  }),
});
export type Attempt = z.infer<typeof attempt>;

const line = z.object({
  at: z.string(),
  method: z.string(),
  data: z.unknown(),
});
export type Line = z.infer<typeof line>;
export function parseLog(text: string) {
  return text
    .split("\n")
    .filter((row) => row.trim())
    .map((row) => line.parse(JSON.parse(row)));
}
const options = (signal: AbortSignal): RequestInit => ({
  signal,
  cache: "no-store",
  redirect: "error",
});
export async function changes(id: string, signal: AbortSignal) {
  const response = await getRunHistory(id, options(signal));
  if (response.status !== 200) throw Error("History unavailable");
  return getRunHistory200Response.parse(response.data);
}
const path = (id: string) =>
  "/api/v1/runs/" + encodeURIComponent(id) + "/history/attempts";
export async function attempts(id: string, signal: AbortSignal) {
  const response = await fetch(path(id), options(signal));
  if (!response.ok) throw Error("Attempts unavailable");
  return attempt.array().parse(await response.json());
}
export async function log(id: string, attemptId: string, signal: AbortSignal) {
  if (attemptId === "." || attemptId === "..") throw Error("Invalid attempt");
  const response = await fetch(
    path(id) + "/" + encodeURIComponent(attemptId) + "/log",
    options(signal),
  );
  if (!response.ok) throw Error("Log unavailable");
  return parseLog(await response.text());
}
