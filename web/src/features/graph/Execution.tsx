import { useState } from "react";
import { useQuery, type QueryClient } from "@tanstack/react-query";
import { isNode, parseDocument } from "yaml";
import { execution, json, type Collection } from "../../schemas/execution";
import { recent, status } from "../project/api";
import type { Draft, Location } from "../workflows/definition";
import type { Link } from "./model";
import { configure, selectedEdge, endpoints, edgeLabel } from "./executionDraft";
import s from "./Execution.module.css";

function unwrap(node: unknown): unknown {
  return isNode(node) ? node.toJSON() : undefined;
}
type Props = {
  draft: Draft;
  graph: Location;
  selection: string;
  children: { id: string }[];
  links: Link[];
  instance: string;
  cache: QueryClient;
  update: (next: Draft) => void;
};
type Changes = Record<string, unknown>;
type Pending = { key: string; source: string; values: Changes; raw: Record<string, string>; error: string };
const title = (v: string) => v.charAt(0).toUpperCase() + v.slice(1).replaceAll("_", " ");

type TargetProps = Pick<Props, "links" | "selection"> & {
  nodes: Props["children"];
  select: (value: string) => void;
};

export function ExecutionTarget({ nodes, links, selection, select }: TargetProps) {
  const edge = selectedEdge(links, selection);
  const parallel = edge < 0 && links.some((link) => endpoints(link) === selection);
  const value =
    edge >= 0
      ? edgeLabel(links[edge], edge)
      : nodes.some((node) => node.id === selection)
        ? selection
        : "Workflow";
  return (
    <label>
      Execution target
      <select value={value} onChange={(e) => select(e.target.value)}>
        <option value="Workflow">{parallel ? "Choose a parallel edge" : "Select a node or edge"}</option>
        {nodes.map((node) => (
          <option key={node.id}>{node.id}</option>
        ))}
        {links.map(edgeLabel).map((label) => (
          <option key={label}>{label}</option>
        ))}
      </select>
    </label>
  );
}

export function useExecution({ draft, graph, selection, children, links, instance, cache, update }: Props) {
  const [pending, setPending] = useState<Pending>();
  const edge = selectedEdge(links, selection);
  const collection: Collection = edge < 0 ? "nodes" : "edges";
  const ids = children.map((node) => node.id);
  const index = edge < 0 ? ids.indexOf(selection) : edge;
  const path = [...graph, collection, index];
  const doc = index >= 0 ? parseDocument(draft.content ?? draft.base.content) : undefined;
  const get = (key: string): unknown => unwrap(doc?.getIn([...path, ...key.split(".")], true));
  const kind = index >= 0 && get("action.type");
  const enabled = kind === "agent" && !!instance;
  const projects = useQuery(
    { queryKey: ["execution-projects"], queryFn: ({ signal }) => recent(signal), enabled },
    cache,
  );
  const server = useQuery(
    { queryKey: ["execution-models"], queryFn: ({ signal }) => status(signal), enabled },
    cache,
  );
  if (index < 0) return {};
  const settings = projects.data?.find((p) => p.instanceId === instance)?.settings;
  const model = server.data?.models.find((m) => m.id === settings?.model);
  const efforts =
    kind === "agent" && settings?.model && server.data?.state === "ready"
      ? (model?.efforts ?? [])
      : undefined;
  const key = JSON.stringify([path, selection]);
  const source = draft.content ?? draft.base.content;
  const state = pending?.key === key && pending.source === source ? pending : undefined;
  function read(name: string) {
    return state && Object.hasOwn(state.values, name) ? state.values[name] : get(name);
  }
  function edit(changes: Changes, raw: Record<string, string> = {}) {
    const values = { ...state?.values, ...changes };
    const texts = { ...state?.raw, ...raw };
    if ("condition" in changes && !changes.condition) {
      delete texts["condition.value"];
      delete values["condition.value"];
    }
    function fail(error: string) {
      setPending({ key, source, values, raw: texts, error });
    }
    for (const [field, text] of Object.entries(texts)) {
      if (!text.trim()) {
        values[field] = undefined;
        continue;
      }
      const parsed = json.safeParse(text);
      if (!parsed.success) return fail(field + ": Enter valid JSON.");
      values[field] = parsed.data;
    }
    const next = configure(draft, path, values);
    const result = execution(collection, ids, efforts).safeParse(
      unwrap(parseDocument(next.content!).getIn(path, true)),
    );
    if (!result.success) return fail(result.error.issues[0].message);
    setPending(undefined);
    update(next);
  }
  function input(label: string, name: string, numeric = false) {
    return (
      <label>
        {label}
        <input
          inputMode={numeric ? "numeric" : "text"}
          value={String(read(name) ?? "")}
          onChange={(e) => {
            const v = e.target.value;
            edit({ [name]: !v ? undefined : numeric && /^\d+$/.test(v) ? Number(v) : v });
          }}
        />
      </label>
    );
  }
  function select(label: string, name: string, options: string[], fallback: string, optional = false) {
    const value = String(read(name) ?? fallback);
    return (
      <label>
        {label}
        <select value={value} onChange={(e) => edit({ [name]: e.target.value || undefined })}>
          {optional && <option value="">Inherit{settings?.effort && " · " + title(settings.effort)}</option>}
          {value && !options.includes(value) && <option disabled>{value}</option>}
          {options.map((v) => (
            <option key={v} value={v}>
              {title(v)}
            </option>
          ))}
        </select>
      </label>
    );
  }
  function area(label: string, name: string) {
    return (
      <label>
        {label}
        <textarea
          spellCheck={false}
          value={state?.raw[name] ?? JSON.stringify(read(name)) ?? ""}
          onChange={(e) => edit({}, { [name]: e.target.value })}
        />
      </label>
    );
  }
  function check(label: string, name: string, fallback = false) {
    return (
      <label>
        <input
          type="checkbox"
          checked={Boolean(read(name) ?? fallback)}
          onChange={(e) => edit({ [name]: e.target.checked })}
        />
        {label}
      </label>
    );
  }
  const retry = read("retry") as
    | { max_attempts?: number; interval_ms?: number; multiplier?: number; errors?: string[] }
    | undefined;
  const join = read("join") as { fork: string; type?: string; remaining?: string } | undefined;
  const condition = read("condition") as { ref: string; op: string; value: unknown } | undefined;
  const session = read("action.session") as { name: string } | undefined;
  const unsupported =
    efforts && get("action.reasoning_effort") && !efforts.includes(String(get("action.reasoning_effort")));
  const error =
    state?.error || (unsupported ? "Unsupported reasoning effort. Choose a compatible value." : "");
  const form = (
    <section className={s.execution}>
      <h2>{edge >= 0 ? "Edge" : title(String(kind))} settings</h2>
      {edge >= 0 ? (
        <>
          {select("Trigger", "trigger", ["success", "failure", "always"], "success")}
          {check("Recovery", "recovery")}
          <label>
            <input
              type="checkbox"
              checked={!!condition}
              onChange={(e) =>
                edit({ condition: e.target.checked ? { ref: "", op: "eq", value: true } : undefined })
              }
            />
            Condition
          </label>
          {condition && (
            <>
              <label>
                Reference
                <input
                  value={condition.ref}
                  onChange={(e) => edit({ condition: { ...condition, ref: e.target.value } })}
                />
              </label>
              <label>
                Operator
                <select
                  value={condition.op}
                  onChange={(e) => edit({ condition: { ...condition, op: e.target.value } })}
                >
                  <option value="eq">Equals</option>
                  <option value="ne">Does not equal</option>
                </select>
              </label>
              <label>
                Value (JSON)
                <input
                  value={state?.raw["condition.value"] ?? JSON.stringify(condition.value)}
                  onChange={(e) => edit({}, { "condition.value": e.target.value })}
                />
              </label>
            </>
          )}
        </>
      ) : (
        <>
          {kind === "agent" && (
            <>
              <small>Project model · {settings?.model || "Inherited"}</small>
              {!efforts?.length && (
                <small>Connect a project with a supported model to choose an effort.</small>
              )}
              {select("Reasoning effort", "action.reasoning_effort", efforts ?? [], "", true)}
              <label>
                Session name
                <input
                  placeholder="New thread"
                  value={session?.name ?? ""}
                  onChange={(e) =>
                    edit({
                      "action.session": e.target.value ? { name: e.target.value, scope: "graph" } : undefined,
                    })
                  }
                />
              </label>
            </>
          )}
          {kind === "human" && (
            <>
              {input("Request", "action.prompt")}
              {input("Wait timeout (ms)", "action.wait_timeout_ms", true)}
            </>
          )}
          {kind === "command" && (
            <>
              {input("Command", "action.command")}
              {area("Arguments (JSON)", "action.args")}
            </>
          )}
          {kind === "http" && (
            <>
              {select("Method", "action.method", ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"], "GET")}
              {input("URL", "action.url")}
            </>
          )}
          {kind === "graph" && (
            <>
              {select("Workspace", "action.workspace", ["inherit", "isolated"], "inherit")}
              {get("action.shared") != null && (
                <>
                  {input("Graph path", "action.shared.path")}
                  {input("Version", "action.shared.version")}
                </>
              )}
            </>
          )}
          {input("Action timeout (ms)", "action.timeout_ms", true)}
          {input("Node timeout (ms)", "timeout_ms", true)}
          {check("Required", "required", true)}
          {select("On failure", "on_failure", ["stop_branch", "fail_fast", "continue"], "stop_branch")}
          <details>
            <summary>Retry</summary>
            {(["max_attempts", "interval_ms", "multiplier"] as const).map((field) => (
              <label key={field}>
                {title(field)}
                <input
                  type="number"
                  min={field === "interval_ms" ? 0 : 1}
                  step={field === "multiplier" ? "any" : 1}
                  value={retry?.[field] ?? (field === "interval_ms" ? 0 : 1)}
                  onChange={(e) =>
                    edit({
                      retry: {
                        max_attempts: 1,
                        ...retry,
                        [field]: e.target.value === "" ? "" : Number(e.target.value),
                      },
                    })
                  }
                />
              </label>
            ))}
            {[
              "timeout",
              "transient",
              "rate_limit",
              "validation",
              "permission",
              "execution",
              "wait_timeout",
              "unknown",
            ].map((code) => {
              const errors = retry?.errors ?? ["timeout", "transient", "rate_limit"];
              return (
                <label key={code}>
                  <input
                    type="checkbox"
                    checked={errors.includes(code)}
                    onChange={(e) =>
                      edit({
                        retry: {
                          max_attempts: 1,
                          ...retry,
                          errors: e.target.checked ? [...errors, code] : errors.filter((c) => c !== code),
                        },
                      })
                    }
                  />
                  {title(code)}
                </label>
              );
            })}
          </details>
          <label>
            Join fork
            <select
              value={join?.fork ?? ""}
              onChange={(e) => edit({ join: e.target.value ? { ...join, fork: e.target.value } : undefined })}
            >
              <option value="">No join</option>
              {ids.map((id) => (
                <option key={id}>{id}</option>
              ))}
            </select>
          </label>
          {join && (
            <label>
              Join type
              <select
                value={join.type ?? "all"}
                onChange={(e) => edit({ join: { fork: join.fork, type: e.target.value } })}
              >
                {["all", "any", "each"].map((t) => (
                  <option key={t} value={t}>
                    {title(t)}
                  </option>
                ))}
              </select>
            </label>
          )}
          {join?.type === "any" && (
            <label>
              Remaining branches
              <select
                value={join.remaining ?? "continue"}
                onChange={(e) => edit({ join: { ...join, remaining: e.target.value } })}
              >
                <option value="continue">Continue</option>
                <option value="cancel">Cancel</option>
              </select>
            </label>
          )}
          <details>
            <summary>Input and output</summary>
            {area("Input bindings (JSON)", "input")}
            {area("Input schema (JSON)", "input_schema")}
            {kind !== "agent" && area("Output schema (JSON)", "output")}
          </details>
        </>
      )}
      {error && (
        <p role="alert">
          {error} {state && "Invalid changes are not applied to the draft."}
        </p>
      )}
      {state && (
        <button type="button" onClick={() => setPending(undefined)}>
          Discard invalid changes
        </button>
      )}
    </section>
  );
  return { form, invalid: !!error };
}
