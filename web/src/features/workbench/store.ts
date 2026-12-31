import { createStore } from "zustand";

export type DocumentTab = {
  id: string;
  title: string;
  draft: string;
  selection: string;
  zoom: number;
  x: number;
  y: number;
};

type Editor = {
  tabs: DocumentTab[];
  next: number;
  create: () => string;
  edit: (id: string, patch: Partial<Omit<DocumentTab, "id" | "title">>) => void;
  remove: (id: string) => void;
};

export function createEditor() {
  return createStore<Editor>((set, get) => ({
    tabs: [],
    next: 1,
    create() {
      const next = get().next;
      const id = String(next);
      const tab = {
        id, title: "Untitled " + id, draft: "", selection: "Workflow",
        zoom: 100, x: 0, y: 0,
      };
      set(state => ({ tabs: [...state.tabs, tab], next: next + 1 }));
      return id;
    },
    edit(id, patch) {
      set(state => ({
        tabs: state.tabs.map(tab => tab.id === id ? { ...tab, ...patch } : tab),
      }));
    },
    remove(id) {
      set(state => ({ tabs: state.tabs.filter(tab => tab.id !== id) }));
    },
  }));
}
