import { afterEach, expect, it, vi } from "vitest";
import run from "../../../api/fixtures/run.json";
import event from "../../../api/fixtures/event.json";
import invalid from "../../../api/fixtures/invalid-events.json";
import { getRun, type Run, type RunEvent } from "../generated/client";
import {
  getRun200Response,
  streamRunEvents200Response,
} from "../generated/schemas";
import { readRunEvents } from "./events";

afterEach(() => {
  vi.unstubAllGlobals();
});

it("reads the run snapshot through the generated client", async () => {
  const request = vi.fn().mockResolvedValue(Response.json(run));
  vi.stubGlobal("fetch", request);
  const result = await getRun(run.runId);
  expect(request).toHaveBeenCalledWith("/api/v1/runs/r1", expect.anything());
  expect(result.status).toBe(200);
  expect(getRun200Response.parse(result.data)).toEqual(run satisfies Run);
});

it("preserves a failed HTTP status", async () => {
  const error = { code: "not_implemented", message: "Unavailable" };
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue(Response.json(error, { status: 501 })),
  );
  expect(await getRun(run.runId)).toMatchObject({ status: 501, data: error });
  expect(() =>
    readRunEvents(Response.json(error, { status: 501 }), run.runId),
  ).toThrow();
});

function stream(data: unknown, id = 42) {
  const bytes = new TextEncoder().encode(
    `: ping\r\n\r\nid: ${id}\r\ndata: ${JSON.stringify(data)}\r\n\r\n`,
  );
  const body = new ReadableStream({
    start(controller) {
      for (const byte of bytes) controller.enqueue(Uint8Array.of(byte));
      controller.close();
    },
  });
  return new Response(body, {
    headers: { "Content-Type": "text/event-stream; charset=utf-8" },
  });
}

it("decodes split UTF-8 and CRLF frames", async () => {
  const reader = readRunEvents(stream(event), run.runId).getReader();
  expect((await reader.read()).value).toEqual(event satisfies RunEvent);
  expect((await reader.read()).done).toBe(true);
});

it.each(invalid)("rejects invalid event %#", async (data) => {
  expect(streamRunEvents200Response.safeParse(data).success).toBe(false);
  await expect(
    readRunEvents(stream(data), run.runId).getReader().read(),
  ).rejects.toThrow();
});

it("rejects mismatched identifiers", async () => {
  await expect(
    readRunEvents(stream(event, 43), run.runId).getReader().read(),
  ).rejects.toThrow();
  await expect(
    readRunEvents(stream(event), "other").getReader().read(),
  ).rejects.toThrow();
});
