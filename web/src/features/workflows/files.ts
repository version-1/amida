import { fields } from "../editors/fields";
import { analyze, hasFragment } from "../editors/validate";
import * as client from "../../generated/client";
import { z } from "zod";
import { serialize, type Draft } from "./definition";

const snapshot = z.object({ content: z.string(), version: z.string().regex(/^[a-f0-9]{64}$/) });
const entries = z.array(z.object({ path: z.string(), kind: z.string() }));
const projects = z.array(z.object({ instanceId: z.string().uuid(), path: z.string() }));

// Project operations become available when the file API is included in the generated client.
type Params = { path: string };
type Operations = {
  recentProjects: [];
  listProjectFiles: [string];
  getProjectFile: [string, Params, RequestInit];
  createProjectFile: [string, { content: string }, Params];
  updateProjectFile: [string, { content: string; version: string }, Params];
};
type ProjectClient = {
  [K in keyof Operations]?: (...args: Operations[K]) => Promise<{ status: number; data: unknown }>;
};
const api: ProjectClient & typeof client = client;

export class Conflict extends Error {}

async function request<K extends keyof Operations>(name: K, ...args: Operations[K]) {
  const operations: ProjectClient = api;
  const call = operations[name];
  if (!call) throw Error("Project file API unavailable.");
  const result = await call(...args);
  if (result.status === 409) throw new Conflict("File changed on disk.");
  if (result.status !== 200) throw Error("Request failed (HTTP " + result.status + ").");
  return result.data;
}

export async function recent() {
  return projects.parse(await request("recentProjects"));
}

export async function list(instance: string) {
  return entries.parse(await request("listProjectFiles", instance));
}

export async function read(instance: string, path: string, signal?: AbortSignal) {
  return snapshot.parse(await request("getProjectFile", instance, { path }, { signal }));
}

async function checkReferences(instance: string, draft: Draft, content: string) {
  const seen = new Map([[draft.path, content]]);
  async function visit(current: Draft) {
    const { problems, links } = analyze(fields(current), current.path);
    if (problems.length) throw Error(current.path + " · " + problems[0].message);
    for (const link of links) {
      let text = seen.get(link.path);
      if (text === undefined) {
        const base = await read(instance, link.path).catch(() => {
          throw Error("Cannot read reference: " + link.path);
        });
        text = base.content;
        seen.set(link.path, text);
        await visit({ path: link.path, base, edits: {} });
      }
      for (const fragment of link.fragments) {
        if (fragment && !hasFragment(JSON.parse(text), fragment))
          throw Error("Missing reference: " + link.path + "#" + fragment);
      }
    }
  }
  await visit(draft);
}

export async function save(instance: string, draft: Draft) {
  const { path, base: { version } } = draft;
  const content = serialize(draft);
  if (!version && !/^workflows\/[\w-]+\.ya?ml$/.test(path)) throw Error("Choose a workflow filename.");
  await checkReferences(instance, draft, content);
  const data = version
    ? await request("updateProjectFile", instance, { content, version }, { path })
    : await request("createProjectFile", instance, { content }, { path });
  return snapshot.parse(data);
}
