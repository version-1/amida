import { useEffect, useRef, useState } from "react";
import Ajv from "ajv/dist/2020";
import { parse } from "yaml";
import { z } from "zod";
import { Requests } from "../requests/Requests";
import { Modal } from "../workbench/Commands";
import { list as listFiles, read } from "../workflows/files";
import { ReactFlow, Background } from "@xyflow/react";
import type { Draft } from "../workflows/definition";
import {
  authenticate,
  cancel,
  csrf,
  finished,
  follow,
  history,
  savedVersion,
  start,
  type Snapshot,
} from "./api";
import s from "./Runs.module.css";
import { Details } from "./Details";

const graph = z.object({
  nodes: z.array(
    z.object({ id: z.string(), action: z.object({ type: z.string() }) }),
  ),
  edges: z.array(z.object({ from: z.string(), to: z.string() })).default([]),
});
const key = (instance: string, id: string) =>
  "amida:graph:" + instance + ":" + id;
function load(instance: string, id: string) {
  try {
    return graph.parse(
      JSON.parse(localStorage.getItem(key(instance, id)) ?? "null"),
    );
  } catch {
    return undefined;
  }
}
type Props = { instance: string; open: (run: Snapshot) => void };
export function Launch({ draft, instance, open }: Props & { draft: Draft }) {
  const [visible, set] = useState(false);
  const [input, edit] = useState("{}");
  const [error, fail] = useState("");
  const [busy, wait] = useState(false);
  const { path } = draft;
  const [base, saved] = useState(draft.base);
  async function prepare() {
    fail("");
    set(true);
    wait(true);
    try {
      const disk = await read(instance, path);
      if (disk.version !== draft.base.version) {
        fail("Saved version changed. Reload the workflow.");
        return;
      }
      saved(disk);
    } catch {
      fail("Unable to verify saved version.");
    } finally {
      wait(false);
    }
  }
  if (!draft.base.version || !path.startsWith("workflows/")) return null;
  async function submit() {
    if (busy) return;
    fail("");
    wait(true);
    try {
      const root = parse(base.content).root;
      const definition = graph.parse(root);
      const value = z.record(z.unknown()).parse(JSON.parse(input));
      const validator = new Ajv({ strict: false, ownProperties: true }).compile(
        root.input ?? {},
      );
      if (!validator(value)) {
        fail(
          "Invalid input: " +
            validator.errors
              ?.map((e) => e.instancePath + " " + e.message)
              .join(", "),
        );
        return;
      }
      const run = await start(path, base.version, value);
      try {
        localStorage.setItem(
          key(instance, run.runId),
          JSON.stringify(definition),
        );
      } catch {
        /* Storage may be disabled. */
      }
      set(false);
      open(run);
    } catch (e) {
      fail(
        (e instanceof Error && e.message.startsWith("Run rejected")) ||
          (e instanceof Error && e.message.startsWith("Saved version"))
          ? e.message
          : "Invalid input or unavailable workflow. Check JSON and connection.",
      );
    } finally {
      wait(false);
    }
  }
  return (
    <>
      <button type="button" onClick={prepare}>
        Run workflow
      </button>
      {visible && (
        <Modal
          title="Run workflow"
          close={() => {
            if (!busy) set(false);
          }}
        >
          <div className={s.config}>
            <strong>{path}</strong>
            <small>Saved version · {base.version}</small>
            <p>Unsaved edits are excluded.</p>
            <details>
              <summary>Saved definition</summary>
              <pre>{base.content}</pre>
            </details>
            <label>
              Input JSON
              <textarea value={input} onChange={(e) => edit(e.target.value)} />
            </label>
            {error && <p role="alert">{error}</p>}
            <button
              type="button"
              disabled={
                busy ||
                error.startsWith("Saved version") ||
                error.startsWith("Unable")
              }
              onClick={submit}
            >
              Start run
            </button>
          </div>
        </Modal>
      )}
    </>
  );
}

export function History({
  open,
  instance,
  revision,
  connected,
}: Props & { revision: number; connected: (id: string) => void }) {
  const [runs, list] = useState<Snapshot[]>([]);
  const [error, fail] = useState("");
  const [tick, reload] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: revision and tick explicitly invalidate server history.
  useEffect(() => {
    if (!instance) return;
    const controller = new AbortController();
    history(controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) {
          list(items);
          fail("");
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) fail("History unavailable");
      });
    return () => controller.abort();
  }, [instance, revision, tick]);
  return (
    <section className={s.history}>
      <h2>Run history</h2>
      {instance && (
        <button type="button" onClick={() => reload((t) => t + 1)}>
          Refresh runs
        </button>
      )}
      {error && <p>{error}</p>}
      <details>
        <summary>Connect to daemon</summary>
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            const form = e.currentTarget;
            const data = new FormData(form);
            const token = String(data.get("token"));
            const id = instance || String(data.get("instance")).trim();
            form.reset();
            try {
              z.string().uuid().parse(id);
              await authenticate(token);
              await listFiles(id);
              connected(id);
              reload((t) => t + 1);
            } catch {
              fail("Check the local token and instance ID.");
            }
          }}
        >
          {!instance && (
            <label>
              Instance ID
              <input name="instance" required />
            </label>
          )}
          <input
            type="password"
            name="token"
            aria-label="Local token"
            required
            autoComplete="off"
          />
          <button type="submit">Connect</button>
        </form>
      </details>
      {runs.map((run) => (
        <button type="button" key={run.runId} onClick={() => open(run)}>
          {run.workflow.path ?? run.workflow.workflowId} · {run.runId} ·{" "}
          {run.status}
        </button>
      ))}
    </section>
  );
}

export function Monitor({
  instance,
  id,
  changed,
  source,
}: {
  source?: string;
  instance: string;
  id: string;
  changed: () => void;
}) {
  const [run, show] = useState<Snapshot>();
  const [state, connection] = useState("Connecting…");
  const [selection, select] = useState("");
  const [pending, wait] = useState(false);
  const [error, fail] = useState("");
  const [definition, restore] = useState(() => load(instance, id));
  const path = run?.workflow.path;
  const version = run?.workflow.version;
  useEffect(() => {
    if (definition || !path || !version) return;
    const controller = new AbortController();
    read(instance, path, controller.signal)
      .then((file) => {
        if (
          !controller.signal.aborted &&
          savedVersion(file.version) === version
        )
          restore(graph.parse(parse(file.content).root));
      })
      .catch(() => {
        /* Never substitute a newer graph for an old run. */
      });
    return () => controller.abort();
  }, [definition, instance, path, version]);
  const done = !!run && finished(run.status);
  useEffect(() => {
    if (done) return;
    const controller = new AbortController();
    follow(
      id,
      instance,
      controller.signal,
      (next) => {
        show((old) =>
          old && old.eventPosition > next.eventPosition ? old : next,
        );
        changed();
      },
      connection,
    );
    return () => controller.abort();
  }, [id, instance, done, changed]);
  async function stop() {
    wait(true);
    try {
      const next = await cancel(id);
      show((old) =>
        old && old.eventPosition > next.eventPosition ? old : next,
      );
      changed();
      fail("");
    } catch {
      fail("Cancellation failed. Refresh the session and retry.");
    } finally {
      wait(false);
    }
  }
  const sourceRow = useRef<HTMLDivElement>(null);
  const sourceAvailable = !!source && Object.hasOwn(run?.nodes ?? {}, source);
  useEffect(() => {
    if (!source) return;
    select(source);
    if (sourceAvailable) sourceRow.current?.focus();
  }, [source, sourceAvailable]);
  const nodes = run?.nodes ?? {};
  const statuses = Object.entries(nodes);
  const total = statuses.filter(([, status]) => status === "running").length;
  return (
    <section className={s.monitor} aria-label="Run monitor">
      <h1>Run · {id}</h1>
      <div aria-live="polite">
        {run?.status} · {done ? "Finished" : state} · {total} running
      </div>
      {run && (
        <small>
          {run.workflow.path} · Version {run.workflow.version} · Event{" "}
          {run.eventPosition}
        </small>
      )}
      {run && !done && (
        <button type="button" disabled={pending} onClick={stop}>
          Cancel run
        </button>
      )}
      {error && <p role="alert">{error}</p>}
      {run &&
        !done &&
        (["waiting", "waiting_approval", "waiting_recovery"] as const).map(
          (source) =>
            statuses.some(([, status]) => status === source) && (
              <Requests
                key={id + source}
                run={id}
                project={run.workflow.projectId}
                source={source}
                csrf={csrf}
                live={state === "Live"}
              />
            ),
        )}
      <h2>Graph · Read only</h2>
      {!definition && <p>Saved graph unavailable on this device.</p>}
      <div className={s.graph}>
        {definition && (
          <ReactFlow
            fitView
            nodesDraggable={false}
            nodesConnectable={false}
            deleteKeyCode={null}
            nodes={definition.nodes.map((node, i) => ({
              initialWidth: 150,
              initialHeight: 80,
              id: node.id,
              position: { x: 240 * (i % 3), y: 140 * Math.floor(i / 3) },
              selected: node.id === selection,
              data: {
                label: (
                  <button type="button" onClick={() => select(node.id)}>
                    {node.id} · {node.action.type}
                  </button>
                ),
              },
            }))}
            edges={definition.edges.map((edge, i) => ({
              id: String(i),
              source: edge.from,
              target: edge.to,
            }))}
            onNodeClick={(_, node) => select(node.id)}
          >
            <Background />
          </ReactFlow>
        )}
      </div>
      {selection && (
        <p>
          Selected node · {selection}{" "}
          <button type="button" onClick={() => select("")}>
            Show all events
          </button>
        </p>
      )}
      {selection && !Object.hasOwn(nodes, selection) && (
        <p>Select a Node Run below to inspect its attempts.</p>
      )}
      <h2>Node progress</h2>
      {statuses.map(([name, status]) => (
        <div className={s.progress} key={name} data-status={status}
          tabIndex={-1} aria-current={selection === name}
          ref={source === name ? sourceRow : undefined}>
          <strong>{name}</strong>
          <span>{status}</span>
          <small>
            {run?.waitReasons?.[name] ??
              (status === "waiting" ? "Waiting reason unavailable" : "")}
          </small>
          <button
            type="button"
            aria-label={`Inspect ${name}`}
            aria-pressed={selection === name}
            onClick={() => select(selection === name ? "" : name)}
          >
            Inspect
          </button>
        </div>
      ))}
      {run && (
        <Details
          key={selection}
          id={id}
          node={Object.hasOwn(nodes, selection) ? selection : ""}
          position={run.eventPosition}
        />
      )}
    </section>
  );
}
