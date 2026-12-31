import { useEffect, useState, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router";
import { useStore } from "zustand";
import { Boxes, FilePlus2, Keyboard, PanelBottom, PanelLeft, PanelRight, Search, Settings, X } from "lucide-react";
import { Button } from "../../components/Controls";
import { Commands, Modal, type Command } from "./Commands";
import { usePanels } from "./Panels";
import { dirty as isDirty, type DocumentTab } from "./store";
import { change, inspect, type Draft } from "../workflows/definition";
import { Explorer, Inspector, useWorkspace } from "../workflows/Workspace";
import s from "./Workbench.module.css";

function Editor({ tab, edit, draft, update }: {
  draft: Draft; update: (file: string, draft: Draft) => void;
  tab: DocumentTab; edit: (id: string, patch: Partial<Omit<DocumentTab, "id" | "title">>) => void;
}) {
  const view = inspect(draft, tab.location);
  const { id, x, y, zoom } = tab;
  return <>
    <div className={s.toolbar}>
      <select aria-label="Selection" value={tab.selection}
        onChange={e => edit(id, { selection: e.target.value })}>
        <option>Workflow</option><option>Inputs</option><option>Outputs</option>
      </select>
      <button aria-label="Zoom out" disabled={zoom <= 50} onClick={() => edit(id, { zoom: zoom - 10 })}>−</button>
      <button aria-label="Reset view" onClick={() => edit(id, { zoom: 100, x: 0, y: 0 })}>{zoom}%</button>
      <button aria-label="Zoom in" disabled={zoom >= 200} onClick={() => edit(id, { zoom: zoom + 10 })}>+</button>
    </div>
    <div className={s.canvas} aria-label="Viewport" role="region" tabIndex={0}
      onPointerDown={e => {
        if (e.target === e.currentTarget) e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={e => {
        if (e.buttons && e.currentTarget.hasPointerCapture(e.pointerId)) edit(id, { x: x + e.movementX, y: y + e.movementY });
      }}
      onKeyDown={e => {
        if (e.target !== e.currentTarget) return;
        if (e.key === "ArrowLeft" || e.key === "ArrowRight") edit(id, { x: x + (e.key === "ArrowLeft" ? -10 : 10) });
        if (e.key === "ArrowUp" || e.key === "ArrowDown") edit(id, { y: y + (e.key === "ArrowUp" ? -10 : 10) });
      }}>
      <label style={{ transform: "translate(" + x + "px," + y + "px) scale(" + zoom / 100 + ")" }}>
        {view.workflow ? view.name.value : tab.title}
        <textarea hidden={!view.workflow} disabled={!view.workflow} aria-label="Draft" placeholder="Add a workflow description…" value={view.description.value}
          onChange={e => update(tab.file, change(draft, view.description, e.target.value))} />
      </label>
    </div>
  </>;
}

export function Workbench({ status, grid, settings }: {
  status: string; grid: boolean; settings: ReactNode;
}) {
  const workspace = useWorkspace();
  return <Session key={workspace.instance} {...{ workspace, status, grid, settings }} />;
}

function Session({ workspace, status, grid, settings }: {
  workspace: ReturnType<typeof useWorkspace>; status: string; grid: boolean; settings: ReactNode;
}) {
  const { store } = workspace;
  const { tabs: documents, files, update, create, edit, remove } = useStore(store);
  const tabs = documents.map(tab => ({ ...tab, draft: isDirty(files[tab.file]) }));
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const position = "amida:active:" + workspace.instance;
  useEffect(() => {
    navigate("/" + (sessionStorage.getItem(position) ?? ""), { replace: true });
  }, []);
  const active = tabs.find(tab => pathname === "/" + tab.id);
  const [special, setSpecial] = useState<string[]>([]);
  const [modal, showModal] = useState<"commands" | DocumentTab>();
  function setModal(next?: "commands" | DocumentTab) {
    if (next && next !== "commands" && tabs.some(t => t.file === next.file && t.id !== next.id)) {
      close(next.id);
      return;
    }
    showModal(next);
  }
  const { pane, toggle, visible, dismiss } = usePanels();
  const open = (id: string) => {
    dismiss();
    if (/^\d+$/.test(id)) sessionStorage.setItem(position, id);
    navigate("/" + id);
  };
  function openTool(name: string) {
    if (!special.includes(name)) setSpecial([...special, name]);
    open(name);
  }
  const commands: Command[] = [
    { name: "New workflow", key: "Ctrl+Alt+N", run: () => open(create()) },
    { name: "Keyboard shortcuts", key: "Ctrl+Alt+K", run: () => openTool("Shortcuts") },
    { name: "General settings", key: "Ctrl+,", run: () => openTool("Settings") },
    { name: "Toggle sidebar", key: "Ctrl+B", run: () => toggle("Sidebar") },
    { name: "Toggle inspector", key: "Ctrl+Alt+I", run: () => toggle("Inspector") },
    { name: "Toggle panel", key: "Ctrl+J", run: () => toggle("Panel") },
  ];
  function execute(command: Command) {
    setModal(undefined);
    command.run();
  }
  useEffect(() => {
    function shortcut(e: KeyboardEvent) {
      if (modal || e.isComposing || !(e.metaKey || e.ctrlKey)) return;
      const key = "Ctrl+" + (e.altKey ? "Alt+" : "") + (e.shiftKey ? "Shift+" : "") + e.key.toUpperCase();
      const command = commands.find(c => c.key === key);
      if (!command && key !== "Ctrl+Shift+P" && key !== "Ctrl+K") return;
      e.preventDefault();
      if (command) execute(command);
      else setModal("commands");
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  });
  const dirty = Object.values(files).some(isDirty);
  useEffect(() => {
    if (!dirty) return;
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = true; };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  const items = [...tabs, ...special.map(id => ({ id, title: id }))];
  function close(id: string) {
    const index = items.findIndex(item => item.id === id);
    if (pathname === "/" + id) open((items[index + 1] ?? items[index - 1])?.id ?? "");
    if (special.includes(id)) setSpecial(special.filter(name => name !== id));
    else remove(id);
    setModal(undefined);
  }
  const [channel, setChannel] = useState("Logs");
  return <div className={s.shell}>
    <header>
      <Boxes /><strong>Amida</strong>
      <button aria-label="General settings" title="General settings" onClick={() => openTool("Settings")}><Settings /><span className={s.sr}>General settings</span></button>
      <button className={s.search} onClick={() => setModal("commands")}><Search /> Commands <kbd>Ctrl K</kbd></button>
      <button aria-label="Toggle panel" aria-expanded={visible("Panel")} onClick={() => toggle("Panel")}><PanelBottom /></button>
      <button aria-label="Toggle inspector" aria-expanded={visible("Inspector")} onClick={() => toggle("Inspector")}><PanelRight /></button>
    </header>
    <div className={s.body}>
      <nav>
        <button aria-label="Toggle sidebar" aria-expanded={visible("Sidebar")} onClick={() => toggle("Sidebar")}><PanelLeft /></button>
        <button aria-label="New workflow" onClick={() => open(create())}><FilePlus2 /></button>
        <button aria-label="Keyboard shortcuts" onClick={() => openTool("Shortcuts")}><Keyboard /></button>
      </nav>
      {pane("Sidebar", <>
        <h2>Workflows</h2>
        <Explorer {...{ workspace, store, open }} />
        <div className={s.documents}>
          {tabs.map(tab => <button key={tab.id} onClick={() => open(tab.id)}>{tab.title}</button>)}
        </div>
        {!tabs.length && !workspace.files.data?.length && <p>No workflows</p>}
      </>)}
      <div className={s.center}>
        <div className={s.tabs} role="tablist" aria-label="Open documents">
          {items.map(item => {
            const tab = tabs.find(t => t.id === item.id);
            return <div key={item.id} className={s.row}>
              <button role="tab" aria-selected={pathname === "/" + item.id}
                ref={node => {
                  if (pathname === "/" + item.id) node?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
                }}
                onClick={() => open(item.id)}>
                {item.title}{tab?.draft && <span aria-label="Unsaved">●</span>}
              </button>
              <button aria-label={"Close " + item.title} onClick={() => tab?.draft ? setModal(tab) : close(item.id)}><X /></button>
            </div>;
          })}
        </div>
        <main className={grid ? s.grid : ""}>
          {active ? <Editor key={active.id} tab={active} edit={edit} draft={files[active.file]} update={update} /> :
            pathname === "/Settings" ? settings :
            pathname === "/Shortcuts" ? <div><h1>Keyboard shortcuts</h1><Commands commands={commands} execute={execute} /></div> :
            <div className={s.welcome}><Boxes /><h1>Welcome to Amida</h1>{!workspace.projects.data?.length && <p>No projects yet</p>}
              <Button primary onClick={() => open(create())}>Create workflow</Button></div>}
        </main>
        {pane("Panel", <>
          <div className={s.row}>{["Logs", "Output", "Problems"].map(name =>
            <button key={name} aria-pressed={name === channel} onClick={() => setChannel(name)}>{name}</button>)}</div>
          <p>{channel === "Logs" ? "Connection · " + status : "No " + channel.toLowerCase()}</p>
          {channel === "Logs" && workspace.lastRun && <p>{workspace.lastRun}</p>}
        </>)}
      </div>
      {pane("Inspector", <><h2>Inspector</h2><p>{active?.selection ?? "Nothing selected"}</p>
        {active && <Inspector key={active.id} tab={active} {...{ workspace, store, open }} />}</>)}
    </div>
    <footer><span>{status}</span>{active && <span>{active.x}, {active.y} · {active.zoom}%</span>}</footer>
    {modal === "commands" ? <Modal title="Command palette" close={() => setModal(undefined)}>
      <Commands commands={commands} execute={execute} />
    </Modal> : modal && <Modal title={"Discard changes to " + modal.title + "?"} close={() => setModal(undefined)}>
      <p>Your unsaved draft will be lost.</p>
      <div className={s.row}><Button onClick={() => setModal(undefined)}>Cancel</Button>
        <Button primary onClick={() => close(modal.id)}>Discard</Button></div>
    </Modal>}
  </div>;
}
