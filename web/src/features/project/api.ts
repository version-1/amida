import { z } from "zod";

export const efforts = ["", "none", "minimal", "low", "medium", "high", "xhigh"] as const;
const profile = z.object({
  instanceId: z.string().uuid(), projectId: z.string().uuid(), path: z.string().min(1),
  trusted: z.boolean(), settings: z.object({ model: z.string(), effort: z.enum(efforts) }),
});
export type Profile = z.infer<typeof profile>;
const codex = z.object({
  state: z.enum(["idle", "starting", "ready", "unavailable", "disconnected", "backoff", "manual", "stopped"]),
  authenticated: z.boolean(), requiresAuth: z.boolean(),
  models: z.array(z.object({ id: z.string(), efforts: z.array(z.string()) })),
});
export type Codex = z.infer<typeof codex>;
export class RequestError extends Error {
  constructor(readonly status: number) { super("Request failed"); }
}

// Pending #263, #282 and #267 contracts until generated clients land.
async function request(path: string, method = "GET", body?: unknown, signal?: AbortSignal) {
  const response = await fetch("/api/v1/" + path, {
    method, signal, cache: "no-store", mode: "same-origin", redirect: "error",
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw new RequestError(response.status);
  return response;
}
export async function recent(signal: AbortSignal) {
  return profile.array().parse(await (await request("projects", "GET", undefined, signal)).json());
}
export async function openProject(create: boolean, path: string) {
  const res = await request(create ? "projects" : "projects/register", "POST", { path });
  return profile.parse(await res.json());
}
export async function update(p: Profile, action: "reopen" | "trust" | "settings", data?: Profile["settings"] | { trusted: boolean }) {
  const res = await request("projects/" + p.instanceId + "/" + action, action === "reopen" ? "POST" : "PUT", data);
  const next = profile.parse(await res.json());
  if (next.instanceId !== p.instanceId || next.projectId !== p.projectId || next.path !== p.path) throw new RequestError(409);
  return next;
}
export async function status(signal: AbortSignal) {
  return codex.parse(await (await request("codex", "GET", undefined, signal)).json());
}
const ref = z.string().regex(/^[A-Za-z_][A-Za-z0-9_.-]*$/);
export async function references(id: string, signal: AbortSignal) {
  const res = await request("projects/" + id + "/secrets", "GET", undefined, signal);
  return z.array(z.object({ name: ref })).parse(await res.json()).map(item => item.name);
}
export async function changeSecret(id: string, name: string, value?: string) {
  const path = "projects/" + id + "/secrets/" + ref.parse(name);
  if (value === undefined) await request(path, "DELETE");
  else await request(path, "PUT", { value });
}
