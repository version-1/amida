import { createPortal } from "react-dom";
import { useEffect, useState, useRef } from "react";
import { Download, FileText, ArrowUpRight } from "lucide-react";
import type { Artifact } from "../../generated/client";
import { content, list, message, metadata, previewable, save } from "./api";
import s from "./Artifacts.module.css";

type Open = (id: string, name: string) => void;

function useResource<T>(
  key: string,
  load: (key: string, signal: AbortSignal) => Promise<T>,
) {
  const [result, set] = useState<{ key: string; data?: T; error?: string }>();
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    load(key, signal)
      .then((data) => {
        if (!signal.aborted) set({ key, data });
      })
      .catch((e) => {
        if (!signal.aborted) set({ key, error: message(e) });
      });
    return () => controller.abort();
  }, [key, load]);
  return result?.key === key ? result : { data: undefined, error: undefined };
}

const loadList = (_: string, signal: AbortSignal) => list(signal);

export function ArtifactList({
  run,
  artifact,
  open,
}: {
  run?: string;
  artifact?: string;
  open: Open;
}) {
  const { data: items, error } = useResource("artifacts", loadList);
  const owner = items?.find((item) => item.id === artifact)?.runId ?? run;
  const data = items?.filter((item) => item.runId === owner);
  return (
    <section className={s.list} aria-label="Run artifacts">
      <h2>Artifacts</h2>
      {error ? (
        <p role="alert">{error}</p>
      ) : !data ? (
        <p>Loading…</p>
      ) : !data.length ? (
        <p>No artifacts</p>
      ) : (
        data.map((a) => (
          <button type="button" key={a.id} onClick={() => open(a.id, a.name)}>
            <FileText />
            <span>
              {a.name}
              <small>{a.id}</small>
            </span>
          </button>
        ))
      )}
    </section>
  );
}

export function Preview({
  id,
  open,
  source,
  inspector,
}: {
  inspector: HTMLElement | null;
  id: string;
  open: Open;
  source: (run: string, node: string) => void;
}) {
  const { data: item, error } = useResource(id, metadata);
  if (error) return <p role="alert">{error}</p>;
  if (!item) return <p>Loading artifact…</p>;
  const details = (
    <section className={s.metadata} aria-label="Artifact metadata">
      <h2>Properties</h2>
      <dl>
        <dt>ID</dt>
        <dd>{id}</dd>
        <dt>Type</dt>
        <dd>{item.mediaType}</dd>
        <dt>Size</dt>
        <dd>{item.size} bytes</dd>
        <dt>Run</dt>
        <dd>{item.runId}</dd>
        <dt>Source node</dt>
        <dd>
          <button
            type="button"
            onClick={() => source(item.runId, item.nodeRunId)}
          >
            {item.nodeRunId}
            <ArrowUpRight />
          </button>
        </dd>
        <dt>Inputs</dt>
        <dd>
          {item.inputIds.length
            ? item.inputIds.map((input) => (
                <button
                  type="button"
                  key={input}
                  onClick={() => open(input, input)}
                >
                  {input}
                  <ArrowUpRight />
                </button>
              ))
            : "None"}
        </dd>
      </dl>
    </section>
  );
  return (
    <article className={s.preview}>
      <h1>{item.name}</h1>
      <Body key={id} item={item} />
      {inspector ? createPortal(details, inspector) : details}
    </article>
  );
}

function Body({ item }: { item: Artifact }) {
  const [text, show] = useState<string>();
  const [error, fail] = useState("");
  const [busy, setBusy] = useState(false);
  const request = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    request.current = controller;
    const { signal } = controller;
    if (previewable(item))
      content(item, signal)
        .then((data) => data.text())
        .then((value) => {
          if (!signal.aborted) show(value);
        })
        .catch((e) => {
          if (!signal.aborted) fail(message(e));
        });
    return () => controller.abort();
  }, [item]);
  async function download() {
    const signal = request.current?.signal;
    if (!signal) return;
    setBusy(true);
    try {
      const data = await content(item, signal);
      if (!signal.aborted) save(item, data);
    } catch (e) {
      if (!signal.aborted) fail(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <button type="button" disabled={busy} onClick={download}>
        <Download />
        Download
      </button>
      {error ? (
        <p role="alert">{error}</p>
      ) : !previewable(item) ? (
        <p>Preview unavailable. Download to save this file.</p>
      ) : (
        <pre>{text ?? "Loading preview…"}</pre>
      )}
    </>
  );
}
