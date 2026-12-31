import { Navigation, RunNotice } from "../navigation/Navigation";
import { useEffect, useState, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router";
import { useStore } from "zustand";
import { Bell, Boxes, FilePlus2, Keyboard, PanelBottom, PanelLeft, PanelRight, Search, Settings, X } from "lucide-react";
import { Button } from "../../components/Controls";
import { Commands, Modal, type Command } from "./Commands";
import { usePanels } from "./Panels";
import { createEditor, type DocumentTab } from "./store";
import s from "./Workbench.module.css";
import { Projects } from "../project/Projects";
import type { Profile } from "../project/api";
import { FolderOpen, SlidersHorizontal } from "lucide-react";

function Editor({ tab, edit }: {
  tab: DocumentTab; edit: (id: string, patch: Partial<Omit<DocumentTab, "id" | "title">>) => void;
}) {
  const { id, x, y, zoom } = tab;
  return <>
    <div className={s.toolbar}>
      <select aria-label="Selection" value={tab.selection}
        onChange={e => edit(id, { selection: e.target.value })}>
        <option>Workflow</option><option>Inputs</option><option>Outputs</option>
      </select>
      <button type="button" aria-label="Zoom out" disabled={zoom <= 50} onClick={() => edit(id, { zoom: zoom - 10 })}>−</button>
      <button type="button" aria-label="Reset view" onClick={() => edit(id, { zoom: 100, x: 0, y: 0 })}>{zoom}%</button>
      <button type="button" aria-label="Zoom in" disabled={zoom >= 200} onClick={() => edit(id, { zoom: zoom + 10 })}>+</button>
    </div>
    {/* biome-ignore lint/a11y/noNoninteractiveTabindex: Arrow keys pan the focused viewport. */}
    <section className={s.canvas} aria-label="Viewport" tabIndex={0}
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
      <div className={s.document} style={{ transform: "translate(" + x + "px," + y + "px) scale(" + zoom / 100 + ")" }}>
        {tab.title}
        {tab.target && <small>{tab.target.id} · {tab.target.instance}</small>}
        {tab.target?.kind === "Run" || tab.target?.kind === "Artifact" ?
          (tab.target.notice && <RunNotice target={tab.target} />) :
          <textarea aria-label="Draft" placeholder="Add a workflow description…" value={tab.draft}
          onChange={e => edit(id, { draft: e.target.value })} />}
      </div>
    </section>
  </>;
}

export function Workbench({ status: daemon, grid, settings, project }: {
  status: string; grid: boolean; settings: ReactNode;
  project?: { profile?: Profile; select: (p: Profile) => void; connection: string; panel: ReactNode };
}) {
  const [store] = useState(createEditor);
  const { tabs, create, visit, edit, remove } = useStore(store);
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const active = tabs.find(tab => pathname === "/" + tab.id);
  const [special, setSpecial] = useState<string[]>([]);
  const [modal, setModal] = useState<"commands" | "Global search" | "Notifications" | DocumentTab>();
  const { pane, toggle, visible, dismiss } = usePanels();
  useEffect(() => {
    if (pathname === "/Local") setSpecial(items => items.includes("Local") ? items : [...items, "Local"]);
  }, [pathname]);
  const open = (id: string) => {
    dismiss();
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
      if (modal || document.querySelector("dialog[open]") || e.isComposing || !(e.metaKey || e.ctrlKey)) return;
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
  const dirty = tabs.some(tab => tab.draft);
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
  const status = [daemon, project?.connection, project?.profile?.path].filter(Boolean).join(" · ");
  return <div className={s.shell}>
    <header>
      <Boxes /><strong>Amida</strong>
      <button type="button" aria-label="General settings" title="General settings" onClick={() => openTool("Settings")}><Settings /><span className={s.sr}>General settings</span></button>
      <button type="button" className={s.search} onClick={() => setModal("commands")}><Search /> Commands <kbd>Ctrl K</kbd></button>
      <button type="button" aria-label="Global search" onClick={() => setModal("Global search")}><Search /></button>
      <button type="button" aria-label="Notifications" onClick={() => setModal("Notifications")}><Bell /></button>
      <button type="button" aria-label="Toggle panel" aria-expanded={visible("Panel")} onClick={() => toggle("Panel")}><PanelBottom /></button>
      <button type="button" aria-label="Toggle inspector" aria-expanded={visible("Inspector")} onClick={() => toggle("Inspector")}><PanelRight /></button>
    </header>
    <div className={s.body}>
      <div className={s.rail}>
      <nav>
        <button type="button" aria-label="Toggle sidebar" aria-expanded={visible("Sidebar")} onClick={() => toggle("Sidebar")}><PanelLeft /></button>
        <button type="button" aria-label="New workflow" onClick={() => open(create())}><FilePlus2 /></button>
        <button type="button" aria-label="Keyboard shortcuts" onClick={() => openTool("Shortcuts")}><Keyboard /></button>
      </nav>
      {project && <div className={s.projectTools}>
        <button type="button" aria-label="Projects" title={project.profile?.path ?? "Projects"} onClick={() => open("")}><FolderOpen /></button>
        <button type="button" aria-label="Local settings" title="Local settings" onClick={() => openTool("Local")}><SlidersHorizontal /></button>
      </div>}
      </div>
      {pane("Sidebar", <>
        <h2>Workflows</h2>
        <div className={s.documents}>
          {tabs.map(tab => <button type="button" key={tab.id} onClick={() => open(tab.id)}>{tab.title}</button>)}
        </div>
        {!tabs.length && <p>No workflows</p>}
      </>)}
      <div className={s.center}>
        <div className={s.tabs} role="tablist" aria-label="Open documents">
          {items.map(item => {
            const tab = tabs.find(t => t.id === item.id);
            return <div key={item.id} className={s.row}>
              <button type="button" role="tab" aria-selected={pathname === "/" + item.id}
                ref={node => {
                  if (pathname === "/" + item.id) node?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
                }}
                onClick={() => open(item.id)}>
                {item.title}{tab?.draft && <span role="img" aria-label="Unsaved">●</span>}
              </button>
              <button type="button" aria-label={"Close " + item.title} onClick={() => tab?.draft ? setModal(tab) : close(item.id)}><X /></button>
            </div>;
          })}
        </div>
        <main className={grid ? s.grid : ""}>
          {active ? <Editor key={active.id} tab={active} edit={edit} /> :
            pathname === "/Settings" ? settings :
            pathname === "/Shortcuts" ? <div><h1>Keyboard shortcuts</h1><Commands commands={commands} execute={execute} /></div> :
            pathname === "/Local" ? project?.panel :
            project ? <Projects current={project.profile} settings={() => openTool("Local")}
              create={() => open(create())} select={next => {
                if (next.instanceId !== project.profile?.instanceId && store.getState().tabs.some(t => t.draft)
                  && !window.confirm("Discard unsaved drafts and switch projects?")) return;
                project.select(next);
                if (next.instanceId === project.profile?.instanceId) openTool("Local");
              }} /> :
            <div className={s.welcome}><Boxes /><h1>Welcome to Amida</h1><p>No projects yet</p>
              <Button primary onClick={() => open(create())}>Create workflow</Button></div>}
        </main>
        {pane("Panel", <>
          <div className={s.row}>{["Logs", "Output", "Problems"].map(name =>
            <button type="button" key={name} aria-pressed={name === channel} onClick={() => setChannel(name)}>{name}</button>)}</div>
          <p>{channel === "Logs" ? "Connection · " + status : "No " + channel.toLowerCase()}</p>
        </>)}
      </div>
      {pane("Inspector", <><h2>Inspector</h2><p>{active?.selection ?? "Nothing selected"}</p>
        {active && <p>{active.title} · {active.draft.length} characters</p>}</>)}
    </div>
    <footer><span>{status}</span>{active && <span>{active.x}, {active.y} · {active.zoom}%</span>}</footer>
    <Navigation show={modal === "Global search" || modal === "Notifications" ? modal : undefined}
      close={() => setModal(undefined)} open={target => { setModal(undefined); open(visit(target)); }} />
    {modal === "commands" ? <Modal title="Command palette" close={() => setModal(undefined)}>
      <Commands commands={commands} execute={execute} />
    </Modal> : typeof modal === "object" && <Modal title={"Discard changes to " + modal.title + "?"} close={() => setModal(undefined)}>
      <p>Your unsaved draft will be lost.</p>
      <div className={s.row}><Button onClick={() => setModal(undefined)}>Cancel</Button>
        <Button primary onClick={() => close(modal.id)}>Discard</Button></div>
    </Modal>}
  </div>;
}
