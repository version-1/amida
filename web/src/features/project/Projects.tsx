import { useEffect, useRef, useState } from "react";
import { FolderOpen, FolderPlus } from "lucide-react";
import { Button, Input } from "../../components/Controls";
import { Modal } from "../workbench/Commands";
import { openProject, recent, RequestError, update, type Profile } from "./api";
import s from "./Project.module.css";

export function Projects({ current, select, settings, create }: {
  current?: Profile; select: (p: Profile) => void; settings: () => void; create: () => void;
}) {
  const [list, setList] = useState<Profile[]>([]);
  const [failed, setFailed] = useState(false);
  const [retry, refresh] = useState(0);
  const [action, choose] = useState<"Create" | "Open">();
  const [error, report] = useState("");
  const [busy, wait] = useState(false);
  const mounted = useRef(false);
  // biome-ignore lint/correctness/useExhaustiveDependencies: Retry explicitly starts a fresh registry request.
  useEffect(() => {
    mounted.current = true;
    const controller = new AbortController();
    const { signal } = controller;
    recent(signal).then(items => {
      if (!signal.aborted) setList(items);
    }, () => { if (!signal.aborted) setFailed(true); });
    return () => { controller.abort(); mounted.current = false; };
  }, [retry]);

  async function run(load: () => Promise<Profile>) {
    wait(true);
    report("");
    try {
      const next = await load();
      if (!mounted.current) return;
      choose(undefined);
      select(next);
    } catch (e) {
      report(e instanceof RequestError && [400, 404, 409].includes(e.status)
        ? "Check the directory and project identity." : "Could not open project. Check the daemon and try again.");
    } finally { wait(false); }
  }
  function close() {
    if (!busy) { choose(undefined); report(""); }
  }
  return <section className={s.page}>
    <h1>{current ? "Projects" : "Welcome to Amida"}</h1>
    {current && <div className={s.card}>
      <strong>{current.path}</strong>
      <p>{current.trusted ? "Trusted" : "Untrusted · Execution disabled"}</p>
      <Button onClick={settings}>Project settings</Button>
    </div>}
    <div className={s.actions}>
      <Button primary disabled={busy} onClick={() => { report(""); choose("Create"); }}><FolderPlus />Create project</Button>
      <Button disabled={busy} onClick={() => { report(""); choose("Open"); }}><FolderOpen />Open project</Button>
      <Button onClick={create}>Create workflow</Button>
    </div>
    <h2>Recent projects</h2>
    {failed ? <div>Recent projects unavailable. <Button onClick={() => { setFailed(false); refresh(retry + 1); }}>Retry</Button></div>
      : !list.length && <p>No projects yet</p>}
    {list.map(p => <button type="button" className={s.path} disabled={busy} key={p.instanceId}
      onClick={() => run(() => update(p, "reopen"))}>{p.path}</button>)}
    {!action && error && <p role="alert">{error}</p>}
    {action && <Modal title={action + " project"} close={close}>
      <form className={s.form} onSubmit={event => {
        event.preventDefault();
        const path = String(new FormData(event.currentTarget).get("path") ?? "");
        if (!path.trim()) return report("Enter a directory.");
        if (!busy) void run(() => openProject(action === "Create", path));
      }}>
        <p>{action === "Create" ? "Create .amida/project.yaml in this directory." : "Open a directory containing .amida/project.yaml."}</p>
        <Input name="path" label="Local directory" required disabled={busy} error={error} />
        <div className={s.actions}><Button disabled={busy} onClick={close}>Cancel</Button>
          <Button type="submit" primary loading={busy}>{action}</Button></div>
      </form>
    </Modal>}
  </section>;
}
