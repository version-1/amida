import { QueryClient, keepPreviousData, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import {
  Content,
  Conversation,
  finalAnswer,
} from "../conversation/Conversation";
import { changes, attempts, log, type Attempt } from "./diagnostics";
import s from "./Details.module.css";

type Props = { id: string; node: string; position: number };
export function Details({ id, node, position }: Props) {
  const [cache] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: { retry: false, gcTime: 0, refetchOnWindowFocus: false },
        },
      }),
  );
  const events = useQuery(
    {
      queryKey: ["history", id, position],
      queryFn: ({ signal }) => changes(id, signal),
    },
    cache,
  );
  const list = useQuery(
    {
      queryKey: ["attempts", id, position],
      placeholderData: keepPreviousData,
      queryFn: ({ signal }) => attempts(id, signal),
      enabled: !!node,
    },
    cache,
  );
  const rows = list.data?.filter((a) => a.nodeRunId === node) ?? [];
  const [choice, choose] = useState("");
  const active = rows.find((a) => a.attemptId === choice) ?? rows.at(-1);
  return (
    <div className={s.details}>
      {node && (
        <aside aria-label="Node execution">
          <h2>{node} · Attempts</h2>
          {list.isPending ? (
            <p>Loading attempts…</p>
          ) : list.isError ? (
            <button type="button" onClick={() => list.refetch()}>
              Retry loading attempts
            </button>
          ) : !active ? (
            <p>
              No Codex attempts recorded. Check execution logs for node events.
            </p>
          ) : (
            <>
              <label>
                Attempt{" "}
                <select
                  value={active.attemptId}
                  onChange={(e) => choose(e.target.value)}
                >
                  {rows.map((a, i) => (
                    <option key={a.attemptId} value={a.attemptId}>
                      {i + 1} · {a.attemptId} · {a.status}
                    </option>
                  ))}
                </select>
              </label>
              <Inspector
                key={active.attemptId}
                id={id}
                attempt={active}
                cache={cache}
              />
            </>
          )}
        </aside>
      )}
      <section aria-label="Execution logs">
        <h2>Execution logs</h2>
        {events.isError ? (
          <button type="button" onClick={() => events.refetch()}>
            Retry loading events
          </button>
        ) : events.isPending ? (
          <p>Loading events…</p>
        ) : (
          <ol>
            {events.data
              .filter(
                (e) =>
                  (!node || !e.nodeRunId || e.nodeRunId === node) &&
                  (!active || !e.attemptId || active.attemptId === e.attemptId),
              )
              .map((e) => (
                <li key={e.position}>
                  #{e.position} ·{" "}
                  {[e.kind, e.nodeRunId, e.attemptId, e.status]
                    .filter(Boolean)
                    .join(" · ")}
                </li>
              ))}
          </ol>
        )}
      </section>
    </div>
  );
}
function Inspector({
  id,
  attempt: a,
  cache,
}: {
  id: string;
  attempt: Attempt;
  cache: QueryClient;
}) {
  const [view, set] = useState("Output");
  const lines = useQuery(
    {
      queryKey: ["log", id, a.attemptId, a.finishedAt],
      queryFn: ({ signal }) => log(id, a.attemptId, signal),
    },
    cache,
  );
  const output =
    view === "Output" && lines.data ? finalAnswer(lines.data) : undefined;
  return (
    <>
      <p>
        {a.status} · {a.startedAt} → {a.finishedAt ?? "In progress"}
      </p>
      <p>
        Graph {a.graphRunId} · {a.model} · {a.effort} · Generation{" "}
        {a.generation} · Thread {a.threadId} · Turn {a.turnId}
      </p>
      {a.failure && <p role="alert">{a.failure}</p>}
      <dl>
        {Object.entries({
          Input: a.usage.inputTokens,
          Output: a.usage.outputTokens,
          Cached: a.usage.cachedInputTokens,
          Reasoning: a.usage.reasoningOutputTokens,
        }).map(([name, n]) => (
          <div key={name}>
            <dt>{name} tokens</dt>
            <dd>{n ?? "Unknown"}</dd>
          </div>
        ))}
      </dl>
      <div role="tablist" aria-label="Attempt details">
        {["Output", "Conversation", "Masked log"].map((name) => (
          <button
            key={name}
            type="button"
            role="tab"
            aria-selected={view === name}
            onClick={() => set(name)}
          >
            {name}
          </button>
        ))}
      </div>
      <div role="tabpanel" aria-label={view}>
        {lines.isPending ? (
          <p>Loading log…</p>
        ) : lines.isError || !lines.data.length ? (
          <p>Log unavailable</p>
        ) : view === "Conversation" ? (
          <Conversation lines={lines.data} />
        ) : view === "Masked log" ? (
          <Content
            value={lines.data.map((l) => JSON.stringify(l)).join("\n")}
          />
        ) : output !== undefined ? (
          <Content value={output} />
        ) : (
          <p>No output recorded</p>
        )}
        <button
          type="button"
          disabled={lines.isFetching}
          onClick={() => lines.refetch()}
        >
          Refresh log
        </button>
      </div>
    </>
  );
}
