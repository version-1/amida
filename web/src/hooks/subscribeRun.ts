import { readRunEvents, runNotifications } from "../api/events";
import {
  getRun,
  getGetRunUrl,
  type Run,
  type RunEvent,
} from "../generated/client";
import { getRun200Response, streamRunEventsParams } from "../generated/schemas";

type Subscription = {
  signal: AbortSignal;
  onSnapshot: (run: Run) => void;
  onEvent: (event: RunEvent) => void;
};

function retryDelay(signal: AbortSignal) {
  return new Promise<void>((resolve) => {
    function finish() {
      clearTimeout(timer);
      signal.removeEventListener("abort", finish);
      resolve();
    }
    const timer = setTimeout(finish, 1000);
    signal.addEventListener("abort", finish, { once: true });
  });
}

// A subscription owns one Run's cursor. Advance it only after application.
export async function subscribeRun(
  id: string,
  { signal, onSnapshot, onEvent }: Subscription,
) {
  streamRunEventsParams.parse({ id });
  let position: number | undefined;
  while (!signal.aborted) {
    if (position === undefined) {
      const result = await getRun(id, { signal }).catch((error) => {
        if (!signal.aborted && !(error instanceof TypeError)) throw error;
      });
      if (signal.aborted) return;
      if (!result || result.status >= 500) {
        await retryDelay(signal);
        continue;
      }
      if (result.status !== 200) throw new Error(`Run HTTP ${result.status}`);
      const snapshot = getRun200Response.parse(result.data);
      if (snapshot.runId !== id) throw new Error("Run ID mismatch");
      onSnapshot(snapshot);
      position = snapshot.eventPosition;
      if (signal.aborted) return;
    }
    const response = await fetch(getGetRunUrl(id) + "/events", {
      signal,
      headers: {
        Accept: "text/event-stream",
        "Last-Event-ID": String(position),
      },
    }).catch(() => undefined);
    if (signal.aborted) return;
    if (!response || response.status !== 200) {
      await response?.body?.cancel();
      if (response?.status === 409) {
        position = undefined;
      } else if (response && response.status < 500) {
        throw new Error(`Run events HTTP ${response.status}`);
      }
    } else {
      const reader = readRunEvents(response, id).getReader();
      try {
        while (!signal.aborted) {
          const next = await reader.read().catch((error) => {
            // A transport failure resumes at the last applied ID. A malformed
            // frame cannot safely advance the cursor.
            if (!(error instanceof TypeError)) position = undefined;
          });
          if (!next || next.done || signal.aborted) break;
          const event = next.value;
          if (event.eventId <= position) continue;
          if (event.eventId !== position + 1) {
            position = undefined;
            break;
          }
          onEvent(event);
          position = event.eventId;
          runNotifications.dispatchEvent(
            new CustomEvent("run", { detail: event }),
          );
        }
      } finally {
        await reader.cancel().catch(() => undefined);
      }
    }
    if (!signal.aborted) await retryDelay(signal);
  }
}
