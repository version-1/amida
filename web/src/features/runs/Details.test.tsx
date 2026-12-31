// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import {
  cleanup,
  render,
  screen,
  fireEvent,
  waitFor,
} from "@testing-library/react";
import { Details } from "./Details";
import { parseLog } from "./diagnostics";
import { finalAnswer } from "../conversation/Conversation";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
const row = {
  graphRunId: "g",
  nodeRunId: "n",
  threadId: "thread",
  turnId: "t",
  generation: 1,
  model: "model",
  effort: "low",
  startedAt: "2026-01-01T00:00:00Z",
  finishedAt: null,
  status: "running",
  failure: "",
  usage: {
    inputTokens: 0,
    outputTokens: null,
    cachedInputTokens: 0,
    reasoningOutputTokens: 2,
  },
};
const line = (text: string) =>
  JSON.stringify({
    at: row.startedAt,
    method: "item/completed",
    data: { item: { type: "agentMessage", text } },
  });
it("uses only the last final answer, including Turn-only and repeated messages", () => {
  const comment = {
    type: "agentMessage",
    text: "working",
    phase: "commentary",
  };
  const final = { type: "agentMessage", text: "done", phase: "final_answer" };
  const progress = {
    at: row.startedAt,
    method: "item/completed",
    data: { item: comment },
  };
  const turn = {
    at: row.startedAt,
    method: "turn/completed",
    data: { turn: { items: [comment, final] } },
  };
  expect(finalAnswer([progress])).toBeUndefined();
  expect(finalAnswer([turn])).toBe("done");
  expect(
    finalAnswer([...parseLog(line("earlier")), progress, turn, turn]),
  ).toBe("done");
  expect(finalAnswer([...parseLog(line("only")), progress])).toBe("only");
});
it("keeps delayed logs scoped to the selected attempt and node", async () => {
  let release!: (r: Response) => void;
  const late = new Promise<Response>((resolve) => {
    release = resolve;
  });
  const fetcher = vi.fn(async (url: string) => {
    if (url.endsWith("/history"))
      return Response.json([{ kind: "started", position: 1 }]);
    if (url.endsWith("/history/attempts"))
      return Response.json([
        { ...row, attemptId: "first", failure: "timeout", status: "failed" },
        { ...row, attemptId: "second" },
        { ...row, attemptId: "third", nodeRunId: "other" },
      ]);
    if (url.endsWith("/second/log")) return late;
    if (url.endsWith("/third/log")) return new Response("", { status: 404 });
    return new Response(line("[MASKED]"));
  });
  vi.stubGlobal("fetch", fetcher);
  const view = render(<Details key="n" node="n" id="r" position={1} />);
  const select = await screen.findByRole("combobox");
  expect((select as HTMLSelectElement).value).toBe("second");
  expect(screen.getAllByText("0")).toHaveLength(2);
  expect(screen.getByText("Unknown")).toBeTruthy();
  await waitFor(() =>
    expect(
      fetcher.mock.calls.some(([url]) => url.endsWith("/second/log")),
    ).toBe(true),
  );
  fireEvent.change(select, { target: { value: "first" } });
  expect(await screen.findByText("[MASKED]")).toBeTruthy();
  release(new Response(line("late")));
  fireEvent.click(screen.getByRole("tab", { name: "Conversation" }));
  expect(await screen.findByText("[MASKED]")).toBeTruthy();
  expect(screen.queryByText("late")).toBeNull();
  expect(screen.getByRole("alert").textContent).toBe("timeout");
  view.rerender(<Details key="other" node="other" id="r" position={1} />);
  expect(await screen.findByText("Log unavailable")).toBeTruthy();
  expect(screen.queryByText("[MASKED]")).toBeNull();
  expect(screen.getByText(/#1 · started/)).toBeTruthy();
});
it("preserves long masked JSON Lines in order and rejects malformed records", () => {
  const text = "x".repeat(100000) + "[MASKED]";
  const lines = parseLog(line(text) + "\r\n" + line("end") + "\n");
  expect(lines.map((l) => l.data)).toEqual(
    [text, "end"].map((text) => ({ item: { type: "agentMessage", text } })),
  );
  expect(() => parseLog("broken")).toThrow();
  expect(parseLog("")).toEqual([]);
});
