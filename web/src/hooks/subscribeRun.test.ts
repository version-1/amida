import { afterEach, expect, it, vi } from "vitest";
import run from "../../../api/fixtures/run.json";
import { runNotifications } from "../api/events";
import { subscribeRun } from "./subscribeRun";

function events(...ids: number[]) {
  return new Response(
    ids
      .map(
        (eventId) =>
          `id: ${eventId}\ndata: ${JSON.stringify({ runId: run.runId, eventId, type: "started", version: 1, payload: {} })}\n\n`,
      )
      .join(""),
    { headers: { "Content-Type": "text/event-stream" } },
  );
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it("reconnects from the applied cursor and notifies once for duplicate 41", async () => {
  vi.useFakeTimers();
  const request = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ ...run, eventPosition: 40 }))
    .mockResolvedValueOnce(events(41))
    .mockResolvedValueOnce(events(41, 42));
  vi.stubGlobal("fetch", request);
  const controller = new AbortController();
  const seen: number[] = [];
  const notify = vi.fn();
  runNotifications.addEventListener("run", notify);
  try {
    const task = subscribeRun(run.runId, {
      signal: controller.signal,
      onSnapshot: vi.fn(),
      onEvent(event) {
        seen.push(event.eventId);
        if (event.eventId === 42) controller.abort();
      },
    });
    await vi.advanceTimersByTimeAsync(1100);
    await task;
    expect(seen).toEqual([41, 42]);
    expect(notify).toHaveBeenCalledTimes(2);
    expect(
      request.mock.calls
        .slice(1)
        .map(([, options]) => options.headers["Last-Event-ID"]),
    ).toEqual(["40", "41"]);
  } finally {
    runNotifications.removeEventListener("run", notify);
  }
});

it.each(["expired", "gap", "wrong run"])(
  "refreshes the snapshot for %s",
  async (reason) => {
    vi.useFakeTimers();
    const bad =
      reason === "expired"
        ? new Response(null, { status: 409 })
        : reason === "gap"
          ? events(43)
          : new Response((await events(42).text()).replace("r1", "other"), {
              headers: { "Content-Type": "text/event-stream" },
            });
    const request = vi
      .fn()
      .mockResolvedValueOnce(Response.json(run))
      .mockResolvedValueOnce(bad)
      .mockResolvedValueOnce(Response.json({ ...run, eventPosition: 45 }))
      .mockResolvedValueOnce(events(46));
    vi.stubGlobal("fetch", request);
    const controller = new AbortController();
    const onSnapshot = vi.fn();
    const onEvent = vi.fn(() => controller.abort());
    const task = subscribeRun(run.runId, {
      signal: controller.signal,
      onSnapshot,
      onEvent,
    });
    await vi.advanceTimersByTimeAsync(1100);
    await task;
    expect(onSnapshot).toHaveBeenCalledTimes(2);
    expect(onEvent).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ eventId: 46 }),
    );
    expect(request.mock.calls[3][1].headers["Last-Event-ID"]).toBe("45");
  },
);
