import type { Destination } from "../navigation/Navigation";
import { createStore } from "zustand";
import { persist, createJSONStorage } from "zustand/middleware";
import { blank, inspect, type Draft, type Snapshot, type Location } from "../workflows/definition";

export type DocumentTab = {
  id: string;
  title: string;
  file: string;
  location: Location;
  target?: Destination;
  draft?: boolean;
  selection: string;
  zoom: number;
  x: number;
  y: number;
};

export const dirty = (draft: Draft) => draft.content !== undefined || Object.keys(draft.edits).length > 0 || (!draft.base.version && !!draft.path);

type Editor = {
  tabs: DocumentTab[];
  files: Record<string, Draft>;
  next: number;
  create: () => string;
  openFile: (path: string, base: Snapshot) => string;
  openTab: (file: string, title: string, location: Location) => string;
  edit: (id: string, patch: Partial<Pick<DocumentTab, "selection" | "x" | "y" | "zoom">>) => void;
  update: (file: string, draft: Draft) => void;
  visit: (target: Destination) => string;
  remove: (id: string) => void;
};

export function createEditor(instance = "") {
  return createStore<Editor>()(persist((set, get) => ({
    tabs: [], files: {}, next: 1,
    create() {
      const file = String(get().next);
      const title = "Untitled " + file;
      get().update(file, blank(title));
      return get().openTab(file, title, []);
    },
    openFile(path, base) {
      const existing = Object.entries(get().files).find(([, draft]) => draft.path === path);
      const file = existing?.[0] ?? String(get().next);
      const draft = existing?.[1] ?? { path, base, edits: {} };
      const view = inspect(draft, []);
      get().update(file, draft);
      return get().openTab(file, view.name.value || path, []);
    },
    openTab(file, title, location) {
      const existing = get().tabs.find(t => t.file === file && JSON.stringify(t.location) === JSON.stringify(location));
      if (existing) return existing.id;
      const next = get().next;
      const id = String(next);
      const tab = { id, title, file, location, selection: "Workflow", zoom: 100, x: 0, y: 0 };
      set(state => ({ tabs: [...state.tabs, tab], next: next + 1 }));
      return id;
    },
    update(file, draft) {
      set(state => ({ files: { ...state.files, [file]: draft },
        tabs: state.tabs.map(t => t.file === file ? { ...t, draft: dirty(draft) } : t),
      }));
    },
    visit(target) {
      const { instance, kind, id: key, name } = target;
      const id = encodeURIComponent(JSON.stringify([instance, kind, key]));
      const previous = get().tabs.find(tab => tab.id === id);
      if (previous) {
        set(state => ({ tabs: state.tabs.map(t => t.id === id ? { ...t, target } : t) }));
      } else {
        const tab = { id, target, title: kind + " · " + name, file: id, location: [], selection: "Workflow",
          zoom: 100, x: 0, y: 0 };
        set(state => ({ tabs: [...state.tabs, tab], files: { ...state.files, [id]: blank(name) } }));
      }
      return id;
    },
    edit(id, patch) {
      set(state => ({ tabs: state.tabs.map(tab => tab.id === id ? { ...tab, ...patch } : tab) }));
    },
    remove(id) {
      set(state => {
        const tabs = state.tabs.filter(tab => tab.id !== id);
        const files = { ...state.files };
        const file = state.tabs.find(tab => tab.id === id)?.file;
        if (file && !tabs.some(tab => tab.file === file)) delete files[file];
        return { tabs, files };
      });
    },
  }), {
    name: "amida:workflows:" + instance,
    storage: createJSONStorage(() => sessionStorage),
    // Repeated YAML snapshots can exhaust sessionStorage after only a few edits.
    partialize: ({ tabs, next, files }) => ({
      tabs, next,
      files: Object.fromEntries(Object.entries(files).map(([id, draft]) => {
        const { past: _past, future: _future, ...current } = draft;
        // Without undo frames only the current document and disk version are needed on reload.
        if (current.content !== undefined) current.base = { version: draft.base.version, content: "" };
        return [id, current];
      })),
    }),
  }));
}
