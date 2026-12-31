import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { X } from "lucide-react";
import { Input } from "../../components/Controls";
import s from "./Workbench.module.css";

export type Command = { name: string; key: string; run: () => void };

export function Modal({ title, close, children }: {
  title: string; close: () => void; children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    dialog.querySelector("input")?.focus();
    return () => dialog.close();
  }, []);
  return (
    <dialog ref={ref} aria-label={title} onCancel={close}>
      <div className={s.row}>
        <h2>{title}</h2>
        <button type="button" aria-label="Close dialog" onClick={close}><X /></button>
      </div>
      {children}
    </dialog>
  );
}

export function Commands({ commands, execute }: {
  commands: Command[]; execute: (command: Command) => void;
}) {
  const [query, search] = useState("");
  const [index, select] = useState(0);
  const matches = commands.filter(({ name, key }) =>
    (name + " " + key).toLowerCase().includes(query.trim().toLowerCase()));
  return (
    <section className={s.commands}>
      <Input label="Search commands" value={query}
        onChange={event => { search(event.target.value); select(0); }}
        onKeyDown={event => {
          if (!matches.length || event.nativeEvent.isComposing) return;
          if (event.key === "Enter") execute(matches[index]);
          if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            event.preventDefault();
            select((index + (event.key === "ArrowDown" ? 1 : -1) + matches.length) % matches.length);
          }
        }} />
      {!matches.length && <p>No commands found</p>}
      {matches.map((command, i) => (
        <button type="button" key={command.name} data-current={i === index}
          onClick={() => execute(command)}>
          {command.name}<kbd>{command.key}</kbd>
        </button>
      ))}
    </section>
  );
}
