import { useEffect, useState } from "react";
import { Bell, Search } from "lucide-react";
import { Input } from "../../components/Controls";
import { getNavigation, recentProjects, type NavigationTarget } from "../../generated/client";
import { getNavigation200Response, recentProjects200Response } from "../../generated/schemas";
import { Modal } from "../workbench/Commands";
import s from "./Navigation.module.css";

export type Destination = NavigationTarget & { instance: string };
type Mode = "Global search" | "Notifications";

export function Navigation({ show, close, open }: {
  show?: Mode; close: () => void; open: (target: Destination) => void;
}) {
  const [instances, setInstances] = useState<string[]>();
  const [instance, select] = useState("");
  const [error, fail] = useState(false);
  useEffect(() => {
    if (!show) { setInstances(undefined); return; }
    const controller = new AbortController();
    const { signal } = controller;
    fail(false);
    setInstances(undefined);
    recentProjects({ signal }).then(response => {
      if (signal.aborted) return;
      const ids = recentProjects200Response.parse(response.data).map(profile => profile.instanceId);
      select(previous => ids.includes(previous) ? previous : ids[0] ?? "");
      setInstances(ids);
    }).catch(() => { if (!signal.aborted) fail(true); });
    return () => controller.abort();
  }, [show]);

  if (!show) return null;
  return <Modal title={show} close={close}>
    {error ? <p role="alert">Cannot load instances</p> :
      !instances ? <p>Loading…</p> : !instances.length ? <p>No instances</p> :
      <section className={s.content} data-notifications={show === "Notifications"}>
        <select aria-label="Instance" value={instance} onChange={event => select(event.target.value)}>
          {instances.map(id => <option key={id}>{id}</option>)}
        </select>
        <Results key={instance} instance={instance} mode={show} open={open} />
      </section>}
  </Modal>;
}

function Results({ instance, mode, open }: {
  instance: string; mode: Mode; open: (target: Destination) => void;
}) {
  const [query, search] = useState("");
  const notifications = mode === "Notifications";
  return <>
    {!notifications && <Input label="Search workflows, graphs, runs and artifacts"
      value={query} onChange={event => search(event.target.value)} />}
    <Matches key={query} instance={instance} query={notifications ? undefined : query} open={open} />
  </>;
}

function targetKey(target: NavigationTarget) {
  return JSON.stringify([target.kind, target.id, target.approvalId]);
}

function Matches({ instance, query, open }: {
  instance: string; query?: string; open: (target: Destination) => void;
}) {
  const { items, error } = useTargets(instance, query);
  if (error) return <p role="alert">Cannot load results</p>;
  if (!items) return <p>Loading…</p>;
  if (!items.length) return <p>{query === undefined ? "No notifications" : "No matches"}</p>;
  return <div className={s.list}>
    {items.map(target => <button type="button" key={targetKey(target)}
      onClick={() => open({ ...target, instance })}>
      {target.notice ? <Bell /> : <Search />}
      <span>{target.notice} {target.kind} · {target.name}
        <small>{target.id} {target.approvalId}</small>
      </span>
    </button>)}
  </div>;
}

export function RunNotice({ target }: { target: Destination }) {
  const { items, error } = useTargets(target.instance);
  if (error) return <p role="alert">Cannot load notifications</p>;
  const current = items?.find(item => item.id === target.id && item.approvalId === target.approvalId);
  return current ? <p>{current.notice} {current.approvalId}</p> : null;
}

function useTargets(instance: string, query?: string) {
  const [items, setItems] = useState<NavigationTarget[]>();
  const [error, fail] = useState(false);
  useEffect(() => {
    let request: AbortController;
    let timer: number;
    async function refresh() {
      window.clearTimeout(timer);
      request?.abort();
      request = new AbortController();
      const { signal } = request;
      try {
        const response = await getNavigation(instance, { q: query }, { signal });
        if (signal.aborted) return;
        const targets = getNavigation200Response.parse(response.data);
        const unique = new Map(targets.map(t => [targetKey(t), t]));
        setItems([...unique.values()]);
        fail(false);
      } catch {
        if (!signal.aborted) fail(true);
      } finally {
        if (!signal.aborted && query === undefined) timer = window.setTimeout(refresh, 5000);
      }
    }
    window.addEventListener("online", refresh);
    void refresh();
    return () => {
      window.removeEventListener("online", refresh);
      request.abort();
      window.clearTimeout(timer);
    };
  }, [instance, query]);

  return { items, error };
}
