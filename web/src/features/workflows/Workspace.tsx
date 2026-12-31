import { fields as editorFields, selected } from "../editors/fields";
import { analyze } from "../editors/validate";
import { QueryClient, useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { runNotifications } from "../../api/events";
import { useStore } from "zustand";
import { createEditor, dirty, type DocumentTab } from "../workbench/store";
import { change, inspect, serialize, type Draft } from "./definition";
import { Conflict, list, read, recent, save } from "./files";
import s from "./Workspace.module.css";

type Store = ReturnType<typeof createEditor>;
const key = (instance: string, path: string) => ["file", instance, path];

export function useWorkspace(selectedInstance?: string) {
  const [cache] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }));
  const [ready, setReady] = useState(false);
  useEffect(() => {
    cache.mount();
    setReady(true);
    return () => cache.unmount();
  }, [cache]);
  const [localInstance, select] = useState(() => sessionStorage.getItem("amida:instance") ?? "");
  const instance = selectedInstance ?? localInstance;
  const [stores] = useState(() => new Map<string, Store>());
  function editor(id: string) {
    let store = stores.get(id);
    if (!store) {
      store = createEditor(id);
      stores.set(id, store);
    }
    return store;
  }
  const store = editor(instance);
  const [lastRun, setLastRun] = useState("");
  useEffect(() => {
    function notify(event: Event) {
      const { runId, type } = (event as CustomEvent).detail;
      setLastRun(runId + " · " + type);
    }
    runNotifications.addEventListener("run", notify);
    return () => runNotifications.removeEventListener("run", notify);
  }, []);
  const projects = useQuery({ queryKey: ["projects"], queryFn: recent, enabled: ready }, cache);
  const files = useQuery({ queryKey: ["files", instance], queryFn: () => list(instance), enabled: ready && !!instance }, cache);
  function choose(id: string) {
    if (!instance && id) {
      const target = editor(id);
      const { tabs, files, remove } = store.getState();
      const active = sessionStorage.getItem("amida:active:");
      const migrated = new Map<string, string>();
      for (const tab of tabs) {
        if (tab.target) continue;
        const draft = files[tab.file];
        let file = migrated.get(tab.file);
        if (!file) {
          file = target.getState().create();
          target.getState().update(file, draft);
          migrated.set(tab.file, file);
        }
        const next = target.getState().openTab(file, tab.title, tab.location);
        const { zoom, selection, x, y } = tab;
        target.getState().edit(next, { zoom, selection, x, y });
        if (tab.id === active) sessionStorage.setItem("amida:active:" + id, next);
        remove(tab.id);
      }
    }
    sessionStorage.setItem("amida:instance", id);
    select(id);
  }
  return { cache, selectedInstance, lastRun, store, instance, projects, files, choose };
}

type Workspace = ReturnType<typeof useWorkspace>;
type Props = { workspace: Workspace; store: Store; open: (id: string) => void };

function useOpenFile(store: Store, open: Props["open"]) {
  const [error, setError] = useState("");
  function show(path: string, base: Draft["base"]) {
    try {
      open(store.getState().openFile(path, base));
      setError("");
    } catch { setError("Invalid workflow or graph."); }
  }
  return { show, error, setError };
}

export function Explorer({ workspace, store, open }: Props) {
  const { projects, files, instance, choose, cache } = workspace;
  const { show, error } = useOpenFile(store, open);
  const load = useMutation({
    mutationFn: (path: string) => cache.fetchQuery({
      queryKey: key(instance, path), queryFn: ({ signal }) => read(instance, path, signal),
    }),
  }, cache);
  return <div className={s.fields}>
    {!workspace.selectedInstance && !!projects.data?.length && <select aria-label="Project" value={instance}
      onChange={e => choose(e.target.value)}>
      <option value="">Select project</option>
      {projects.data.map(p => <option key={p.instanceId} value={p.instanceId}>Files · {p.path}</option>)}
    </select>}
    {instance && <button type="button" onClick={() => files.refetch()}>Refresh files</button>}
    {files.data?.map(({ path }) => <button type="button" key={path} onClick={() => load.mutate(path, { onSuccess: base => show(path, base) })}>{path}</button>)}
    {error && <p role="alert">{error}</p>}
    {(files.error || load.error) && <p role="alert">Could not open project files.</p>}
  </div>;
}

function preview(draft: Draft) {
  try { return serialize(draft); } catch { return JSON.stringify(draft.edits, null, 2); }
}

export function Inspector({ workspace, store, open, tab }: Props & { tab: DocumentTab }) {
  const { instance, cache } = workspace;
  const { file, location } = tab;
  const { files, update, openTab } = useStore(store);
  const draft = files[file];
  const { path, base } = draft;
  const items = editorFields(draft);
  const currentField = selected(items, location);
  const { problems, links } = analyze(items, path, workspace.files.data);
  const { workflow, children, graph, name, deadline } = inspect(draft, currentField ? [] : location);
  const queryKey = key(instance, path);
  const disk = useQuery({
    queryKey, queryFn: ({ signal }) => read(instance, path, signal),
    enabled: !!instance && !!base.version,
  }, cache);
  const write = useMutation({
    mutationFn: async (submitted: Draft) => {
      await cache.cancelQueries({ queryKey });
      return save(instance, submitted);
    },
    onSuccess: async (saved, submitted) => {
      await cache.cancelQueries({ queryKey });
      cache.setQueryData(queryKey, saved);
      const current = store.getState().files[file];
      if (!current || current.base !== submitted.base || current.path !== submitted.path) return;
      const edits = { ...current.edits };
      for (const [field, value] of Object.entries(submitted.edits)) {
        if (edits[field] === value) delete edits[field];
        else if (!(field in edits)) {
          const original = editorFields(submitted).find(item => item.key === field);
          if (original) {
            edits[field] = original.original;
            continue;
          }
          const location = JSON.parse(field);
          const name = location.pop();
          const view = inspect(submitted, location);
          edits[field] = (name === "name" ? view.name : name === "description" ? view.description : view.deadline).original;
        }
      }
      update(file, { path, base: saved, edits });
      void cache.invalidateQueries({ queryKey: ["files", instance] });
    },
    onError: error => {
      if (error instanceof Conflict) void disk.refetch();
      else void workspace.files.refetch();
    },
  }, cache);
  const { show, error, setError } = useOpenFile(store, open);
  const shared = useMutation({
    mutationFn: (target: string) => cache.fetchQuery({
      queryKey: key(instance, target), queryFn: ({ signal }) => read(instance, target, signal),
    }),
  }, cache);
  const conflict = disk.data && disk.data.version !== base.version;
  function input(field: typeof name) {
    return { value: field.value, onChange: (e: React.ChangeEvent<HTMLInputElement>) =>
      update(file, change(draft, field, e.target.value)) };
  }
  return <div className={s.fields}>
    {currentField ? <h2>{currentField.label}</h2> : <>
    <h2>{workflow ? "Workflow" : "Graph"} settings</h2>
    {workflow && <label>Name<input {...input(name)} /></label>}
    <label>Timeout (ms)<input inputMode="numeric" placeholder="No timeout" {...input(deadline)} /></label>
    </>}
    {!base.version ? <label>Workflow file<input placeholder="workflows/example.yaml" value={path} disabled={write.isPending}
      onChange={e => update(file, { ...draft, path: e.target.value })} /></label> : <code>{path}</code>}
    <div>
      <button type="button" className={s.save} disabled={!!problems.length || !instance || !dirty(draft) || write.isPending || !!conflict}
        onClick={() => write.mutate(draft)}>Save</button>
      {base.version && <button type="button" onClick={() => disk.refetch()}>Check disk</button>}
    </div>
    {!!problems.length && <strong>{problems.length} {problems.length === 1 ? "problem" : "problems"} · Open Problems to fix</strong>}
    {!instance && <p>Select a project in the sidebar to save.</p>}
    {write.error && <p role="alert">{write.error.message} Draft retained.</p>}
    {(disk.error || shared.error) && <p role="alert">Could not read file. Draft retained.</p>}
    {conflict && <section>
      <strong>File changed on disk</strong>
      <label>Local draft<textarea readOnly value={preview(draft)} /></label>
      <label>Disk version<textarea readOnly value={disk.data.content} /></label>
      <button type="button" onClick={() => {
        if (!window.confirm("Discard local edits and reopen the disk version?")) return;
        try { inspect({ ...draft, base: disk.data, edits: {} }, []); } catch { setError("Invalid disk version."); return; }
        const state = store.getState();
        const id = state.openTab(file, tab.title, []);
        for (const t of state.tabs) if (t.file === file && t.id !== id) state.remove(t.id);
        update(file, { path, base: disk.data, edits: {} });
        open(id);
        write.reset();
      }}>Use disk version</button>
    </section>}
    {error && <p role="alert">{error}</p>}
    {!currentField && items.filter(item => JSON.stringify(item.graph) === JSON.stringify(graph)).map(item =>
      <button key={item.key} type="button" onClick={() => open(openTab(file, item.label, item.location))}>
        {item.label}
      </button>)}
    {links.filter(link => link.field === currentField).map(({ path }) =>
      <button key={path} type="button" onClick={() => shared.mutate(path, { onSuccess: (base, path) => show(path, base) })}>
        Open {path}
      </button>)}
    {!currentField && children.map(({ id, action: { inline, shared: reference } }, index) => inline ?
      <button type="button" key={id} onClick={() => {
        const child = [...graph, "nodes", index, "action", "inline"];
        try { inspect(draft, child); } catch { setError("Invalid child graph."); return; }
        open(openTab(file, id, child));
      }}>Child · {id}</button> :
      reference && <button type="button" key={id} onClick={() => shared.mutate(reference.path, { onSuccess: (base, path) => show(path, base) })}>Shared · {id}</button>)}
  </div>;
}
