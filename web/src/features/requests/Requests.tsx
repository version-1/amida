import { useEffect, useRef, useState } from "react";
import {
  attemptLog,
  list,
  respond,
  validText,
  type Pending,
  type Source,
} from "./api";
import s from "./Requests.module.css";
type Props = {
  run: string;
  project: string;
  csrf: string;
  live: boolean;
  source: Source;
};
function title(i: Pending) {
  return i.kind === "approval"
    ? "Approval request"
    : i.kind === "recovery"
      ? "Manual recovery"
      : "Human input";
}
function expired(i: Pending) {
  return !!i.deadline && Date.parse(i.deadline) <= Date.now();
}
export function Requests({ run, project, csrf, live, source }: Props) {
  const [items, setItems] = useState<Pending[]>([]);
  const [selected, select] = useState<Pending>();
  const [fresh, verify] = useState(false);
  const [message, report] = useState("");
  const [busy, wait] = useState(false);
  const retired = useRef(new Set<string>());
  const region = useRef<HTMLElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    verify(false);
    if (!live || busy) return;
    const controller = new AbortController();
    let timer: number;
    async function refresh() {
      try {
        const next = await list(
          run,
          project,
          source,
          AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]),
        );
        if (controller.signal.aborted) return;
        setItems(
          next.filter((i) => !expired(i) && !retired.current.has(i.requestId)),
        );
        verify(true);
      } catch {
        if (!controller.signal.aborted) verify(false);
      }
      if (!controller.signal.aborted) timer = window.setTimeout(refresh, 1500);
    }
    refresh();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [run, project, source, live, busy]);
  useEffect(() => {
    const times = items.flatMap((i) =>
      i.deadline ? [Date.parse(i.deadline)] : [],
    );
    if (!times.length) return;
    const timer = setTimeout(
      () => setItems((old) => old.filter((i) => !expired(i))),
      Math.min(2147483647, Math.max(0, Math.min(...times) - Date.now())),
    );
    return () => clearTimeout(timer);
  }, [items]);
  const current = items.find((i) => i.requestId === selected?.requestId);
  const ready = live && fresh && !busy && !!csrf;
  useEffect(() => {
    if (selected && !current && !busy) {
      report("Request expired or resolved elsewhere.");
      select(undefined);
    }
  }, [selected, current, busy]);
  async function submit(value: string) {
    if (!ready || !current || expired(current)) return;
    wait(true);
    verify(false);
    report("");
    try {
      const status = await respond(run, current, value, csrf);
      const accepted =
        status ===
        (current.kind === "approval" || current.kind === "recovery"
          ? 202
          : 204);
      if (accepted || status === 409 || status === 410) {
        retired.current.add(current.requestId);
        setItems((old) => old.filter((i) => i.requestId !== current.requestId));
        select(undefined);
        report(
          accepted
            ? "Response recorded."
            : "Request expired or resolved elsewhere.",
        );
      } else report("Response rejected. Check your answer.");
    } catch {
      report("Response unconfirmed. Check the request before answering again.");
    } finally {
      wait(false);
    }
  }
  return (
    <section
      ref={region}
      tabIndex={-1}
      aria-label="Pending requests"
      className={s.requests}
    >
      {items.map((i) => (
        <button
          key={i.requestId}
          type="button"
          disabled={busy}
          onClick={(e) => {
            trigger.current = e.currentTarget;
            report("");
            select(i);
          }}
        >
          {title(i)} · {i.nodeId}
        </button>
      ))}
      {!selected && (
        <output>
          {message || (!fresh && !busy ? "Checking pending requests…" : "")}
        </output>
      )}
      {selected && (
        <Dialog
          key={JSON.stringify(current ?? selected)}
          item={current ?? selected}
          project={project}
          run={run}
          enabled={ready && !!current}
          submit={submit}
          close={() => select(undefined)}
          restore={() =>
            (trigger.current?.isConnected && !trigger.current.disabled
              ? trigger.current
              : region.current
            )?.focus()
          }
          message={
            busy
              ? "Sending…"
              : !ready
                ? "Waiting for a verified connection…"
                : message
          }
        />
      )}
    </section>
  );
}
type DialogProps = Pick<Props, "project" | "run"> & {
  item: Pending;
  enabled: boolean;
  submit: (value: string) => void;
  close: () => void;
  restore: () => void;
  message: string;
};
function Dialog({
  item,
  project,
  run,
  enabled,
  submit,
  close,
  restore,
  message,
}: DialogProps) {
  const ref = useRef<HTMLDialogElement>(null);
  const focus = useRef(restore);
  const [value, setValue] = useState("");
  const [confirmed, confirm] = useState(false);
  const [log, setLog] = useState("Loading…");
  useEffect(() => {
    if (item.kind !== "recovery") return;
    const controller = new AbortController();
    attemptLog(
      run,
      item.requestId,
      AbortSignal.any([controller.signal, AbortSignal.timeout(15000)]),
    )
      .catch(() => "")
      .then((text) => {
        if (!controller.signal.aborted) setLog(text || "Unavailable");
      });
    return () => controller.abort();
  }, [run, item.kind, item.requestId]);
  const canRetry = item.kind === "recovery" && !item.retryBlocked;
  useEffect(() => {
    if (!enabled || !canRetry) confirm(false);
  }, [enabled, canRetry]);
  useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    const back = focus.current;
    dialog.showModal();
    return () => {
      dialog.close();
      back();
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className={s.dialog}
      aria-label={title(item)}
      onCancel={(e) => {
        e.preventDefault();
        close();
      }}
    >
      <header>
        <h2>{title(item)}</h2>
        <button type="button" onClick={close}>
          Close
        </button>
      </header>
      <small>
        Project {project} · Run {run} · Node {item.nodeId}
      </small>
      {"threadId" in item && (
        <small>
          Thread {item.threadId} · Turn {item.turnId || "Unknown"}
        </small>
      )}
      {item.deadline && (
        <small>Expires {new Date(item.deadline).toLocaleString()}</small>
      )}
      <pre>{item.prompt}</pre>
      {item.kind === "recovery" && (
        <>
          <h3>Log</h3>
          <pre>{log}</pre>
          <h3>Workspace diff</h3>
          <pre>{item.diff || "No changes reported"}</pre>
          <h3>Thread history</h3>
          <pre>{item.history || "Unavailable"}</pre>
        </>
      )}
      <fieldset disabled={!enabled}>
        {item.kind === "approval" ? (
          item.choices.map((c) => (
            <button key={c} type="button" onClick={() => submit(c)}>
              {c}
            </button>
          ))
        ) : item.kind === "recovery" ? (
          <>
            {canRetry ? (
              <label>
                <input
                  type="checkbox"
                  checked={confirmed}
                  onChange={(e) => confirm(e.target.checked)}
                />{" "}
                I have reviewed the previous turn and its possible side effects.
              </label>
            ) : (
              <p>{item.retryBlocked}</p>
            )}
            <button
              type="button"
              disabled={!canRetry || !confirmed}
              onClick={() => submit("retry")}
            >
              Retry
            </button>
            <button type="button" onClick={() => submit("fail")}>
              Fail
            </button>
            <button type="button" onClick={() => submit("cancel")}>
              Cancel
            </button>
          </>
        ) : (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              submit(value);
            }}
          >
            {item.input ? (
              <label>
                Answer (required, up to {item.input.maxLength} characters)
                <textarea
                  required
                  rows={3}
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                />
                <small>
                  {Array.from(value).length} / {item.input.maxLength} · Include
                  a non-whitespace character.
                </small>
              </label>
            ) : (
              <label>
                Decision{" "}
                <select
                  required
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                >
                  <option value="">Choose an answer</option>
                  <option value="true">Approve</option>
                  <option value="false">Reject</option>
                </select>
              </label>
            )}
            <button
              type="submit"
              disabled={item.input && !validText(value, item.input.maxLength)}
            >
              Submit
            </button>
          </form>
        )}
      </fieldset>
      <output>{message}</output>
    </dialog>
  );
}
