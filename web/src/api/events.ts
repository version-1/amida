import {
  EventSourceParserStream,
  type EventSourceMessage,
} from "eventsource-parser/stream";
import type { RunEvent, RunId } from "../generated/client";
import { streamRunEvents200Response } from "../generated/schemas";

export const runNotifications = new EventTarget();

export function readRunEvents(
  response: Response,
  runId: RunId,
): ReadableStream<RunEvent> {
  let lastId = 0;
  return parseRunEvents(response, runId).pipeThrough(
    new TransformStream<RunEvent, RunEvent>({
      transform(event, controller) {
        if (event.eventId <= lastId) return;
        lastId = event.eventId;
        controller.enqueue(event);
        notifyRun(event);
      },
    }),
  );
}

export function notifyRun(event: RunEvent) {
  runNotifications.dispatchEvent(new CustomEvent("run", { detail: event }));
}

// Reconnecting consumers own their cursor and notify only after applying a frame.
export function parseRunEvents(
  response: Response,
  runId: RunId,
): ReadableStream<RunEvent> {
  const media = response.headers
    .get("content-type")
    ?.split(";")[0]
    .trim()
    .toLowerCase();
  if (
    response.status !== 200 ||
    media !== "text/event-stream" ||
    !response.body
  ) {
    throw new Error(
      `Expected an event stream, got HTTP ${response.status} (${media})`,
    );
  }

  return response.body
    .pipeThrough(new TextDecoderStream())
    .pipeThrough(new EventSourceParserStream())
    .pipeThrough(
      new TransformStream<EventSourceMessage, RunEvent>({
        transform({ id, data }, controller) {
          const event = streamRunEvents200Response.parse(JSON.parse(data));
          if (event.runId !== runId || String(event.eventId) !== id) {
            throw new Error("Run or event ID mismatch");
          }
          controller.enqueue(event);
        },
      }),
    );
}
